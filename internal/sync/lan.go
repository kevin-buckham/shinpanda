package sync

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/store"
)

const (
	// DefaultSyncPort is the dedicated optional TLS sync port (never opened in single-laptop mode).
	DefaultSyncPort = 41906

	pairCodeTTL       = 15 * time.Minute
	maxGlobalFailRate = 10 // max failed pairing code attempts per minute across all IPs
	maxPendingPairs   = 32 // cap in-flight pairing state
	maxExchangeBytes  = 16 << 20
	maxExchangeEvents = 1000 // bounded batch pagination per exchange
	crockfordAlphabet = "ABCDEFGHJKMNPQRSTVWXYZ23456789"
)

// NewStationTLSConfig builds a self-signed Ed25519 X.509 certificate for a
// Shinpanda station identity (Main, Standby, Court, Helper, Spare, or Display).
func NewStationCertificate(device core.DeviceID, priv ed25519.PrivateKey) (tls.Certificate, error) {
	if device == "" || len(priv) != ed25519.PrivateKeySize {
		return tls.Certificate{}, errors.New("invalid station identity for TLS certificate")
	}
	pub := priv.Public().(ed25519.PublicKey)
	serialBytes := make([]byte, 16)
	_, _ = rand.Read(serialBytes)
	serial := new(big.Int).SetBytes(serialBytes)
	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   string(device),
			Organization: []string{"Shinpanda"},
		},
		NotBefore:             now.Add(-24 * time.Hour),
		NotAfter:              now.Add(10 * 365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("create station certificate: %w", err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  priv,
		Leaf:        leaf,
	}, nil
}

func peerEd25519Key(cs tls.ConnectionState) (ed25519.PublicKey, error) {
	if len(cs.PeerCertificates) == 0 {
		return nil, errors.New("peer presented no TLS certificate")
	}
	pub, ok := cs.PeerCertificates[0].PublicKey.(ed25519.PublicKey)
	if !ok || len(pub) != ed25519.PublicKeySize {
		return nil, errors.New("peer certificate is not an Ed25519 station key")
	}
	return pub, nil
}

// ComputePairSAS derives a 6-digit Short Authentication String (formatted
// "XXX-XXX") from the full length-prefixed commit-then-reveal pairing transcript.
func ComputePairSAS(
	tournamentID core.EntityID,
	pairID string,
	code string,
	mainPub ed25519.PublicKey,
	mainNonce []byte,
	clientPub ed25519.PublicKey,
	clientNonce []byte,
	deviceID core.DeviceID,
	stationName string,
	requestedRole core.StationRole,
) string {
	h := sha256.New()
	writeLP := func(b []byte) {
		var lenBuf [4]byte
		binary.BigEndian.PutUint32(lenBuf[:], uint32(len(b)))
		h.Write(lenBuf[:])
		h.Write(b)
	}
	writeLP([]byte("shinpanda-pair-sas-v2"))
	writeLP([]byte(tournamentID))
	writeLP([]byte(pairID))
	writeLP([]byte(strings.ToUpper(strings.TrimSpace(code))))
	writeLP(mainPub)
	writeLP(mainNonce)
	writeLP(clientPub)
	writeLP(clientNonce)
	writeLP([]byte(deviceID))
	writeLP([]byte(strings.TrimSpace(stationName)))
	writeLP([]byte(requestedRole))
	sum := h.Sum(nil)
	n := binary.BigEndian.Uint32(sum[:4]) % 1000000
	return fmt.Sprintf("%03d-%03d", n/1000, n%1000)
}

func pairCommitment(clientNonce []byte, clientPub ed25519.PublicKey, device core.DeviceID) string {
	h := sha256.New()
	h.Write([]byte("shinpanda-commit-v2\n"))
	h.Write(clientNonce)
	h.Write(clientPub)
	h.Write([]byte(device))
	return hex.EncodeToString(h.Sum(nil))
}

func pairCommitSigMsg(code string, device core.DeviceID, commitHex string) []byte {
	return []byte("shinpanda-commit-sig-v2\n" + strings.ToUpper(strings.TrimSpace(code)) + "\n" + string(device) + "\n" + commitHex)
}

func pairRevealSigMsg(pairID string, clientNonce []byte) []byte {
	return []byte("shinpanda-reveal-v2\n" + pairID + "\n" + hex.EncodeToString(clientNonce))
}

// GeneratePairCode creates a random 6-character Crockford Base32 room code.
func GeneratePairCode() (string, error) {
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	out := make([]byte, 6)
	for i, b := range buf {
		out[i] = crockfordAlphabet[int(b)%len(crockfordAlphabet)]
	}
	return string(out), nil
}

// PendingPair represents a revealed pairing request awaiting Head Table SAS confirmation.
type PendingPair struct {
	PairID        string           `json:"pair_id"`
	DeviceID      core.DeviceID    `json:"device_id"`
	ClientPub     []byte           `json:"client_pub"`
	StationName   string           `json:"station_name"`
	RequestedRole core.StationRole `json:"requested_role"`
	SAS           string           `json:"sas"`
	CreatedAt     int64            `json:"created_at"`
	Status        string           `json:"status"` // "committed", "awaiting_approval", "approved", "rejected"
	FinalRole     core.StationRole `json:"final_role,omitempty"`
	AssignCourtID core.EntityID    `json:"assign_court_id,omitempty"`

	code        string
	clientNonce []byte
	mainNonce   []byte
	commitHex   string
	approvalRes *PairStatusResponse
}

// PairCommitRequest is Step 1 of commit-then-reveal pairing.
type PairCommitRequest struct {
	Code           string           `json:"code"`
	DeviceID       core.DeviceID    `json:"device_id"`
	PublicKey      []byte           `json:"public_key"`
	StationName    string           `json:"station_name"`
	RequestedRole  core.StationRole `json:"requested_role"`
	ReducerVersion int              `json:"reducer_version"`
	CommitHex      string           `json:"commit_hex"`
	CommitSig      []byte           `json:"commit_sig"`
}

// PairCommitResponse is returned by Main after verifying Step 1.
type PairCommitResponse struct {
	PairID         string        `json:"pair_id"`
	MainNonce      []byte        `json:"main_nonce"`
	MainDevice     core.DeviceID `json:"main_device"`
	MainPub        []byte        `json:"main_pub"`
	TournamentID   core.EntityID `json:"tournament_id"`
	TournamentName string        `json:"tournament_name"`
	ReducerVersion int           `json:"reducer_version"`
}

// PairRevealRequest is Step 2 of commit-then-reveal pairing.
type PairRevealRequest struct {
	PairID      string `json:"pair_id"`
	ClientNonce []byte `json:"client_nonce"`
	RevealSig   []byte `json:"reveal_sig"`
}

// PairStatusResponse is polled by the joining station over mTLS.
type PairStatusResponse struct {
	Status         string           `json:"status"` // "awaiting_approval", "approved", "rejected"
	Role           core.StationRole `json:"role,omitempty"`
	AssignCourtID  core.EntityID    `json:"assign_court_id,omitempty"`
	TournamentID   core.EntityID    `json:"tournament_id,omitempty"`
	TournamentName string           `json:"tournament_name,omitempty"`
	BootstrapMain  core.DeviceID    `json:"bootstrap_main,omitempty"`
	BootstrapPub   []byte           `json:"bootstrap_pub,omitempty"`
	MainDevice     core.DeviceID    `json:"main_device,omitempty"`
	MainPub        []byte           `json:"main_pub,omitempty"`
	StandbyDevice  core.DeviceID    `json:"standby_device,omitempty"`
	StandbyPub     []byte           `json:"standby_pub,omitempty"`
	PackBytes      []byte           `json:"pack_bytes,omitempty"` // ALWAYS empty for RoleDisplay!
	Reason         string           `json:"reason,omitempty"`
}

// ExchangeRequest is sent by enrolled non-display stations over mTLS.
type ExchangeRequest struct {
	TournamentID   core.EntityID  `json:"tournament_id"`
	ReducerVersion int            `json:"reducer_version"`
	SyncState      core.SyncState `json:"sync_state"`
	Events         []core.Event   `json:"events,omitempty"`
}

// ExchangeResponse returns missing events, updated SyncState, and current pins.
type ExchangeResponse struct {
	TournamentID   core.EntityID   `json:"tournament_id"`
	ReducerVersion int             `json:"reducer_version"`
	Revision       int64           `json:"revision"`
	SyncState      core.SyncState  `json:"sync_state"`
	Events         []core.Event    `json:"events,omitempty"`
	AuthorityMain  core.DeviceID   `json:"authority_main"`
	MainPub        []byte          `json:"main_pub,omitempty"`
	StandbyDevice  core.DeviceID   `json:"standby_device,omitempty"`
	StandbyPub     []byte          `json:"standby_pub,omitempty"`
	ForkedDevices  []core.DeviceID `json:"forked_devices,omitempty"`
	ServerTime     int64           `json:"server_time"`
}

// StationSeen records live connectivity telemetry for an enrolled station on Main.
type StationSeen struct {
	DeviceID       core.DeviceID `json:"device_id"`
	LastSeenAt     int64         `json:"last_seen_at"`
	LastExchangeAt int64         `json:"last_exchange_at,omitempty"`
	LastRemoteSeq  uint64        `json:"last_remote_seq"`
	HandoffPending bool          `json:"handoff_pending,omitempty"`
	HandoffCourtID core.EntityID `json:"handoff_court_id,omitempty"`
	RemoteAddr     string        `json:"remote_addr,omitempty"`
}

// DisplayProjectionFunc builds the minimized public display payload for an
// authenticated viewer device and optional requested court.
type DisplayProjectionFunc func(viewerDevice core.DeviceID, courtID core.EntityID) (any, error)

// SyncHub hosts the dedicated TLS 1.3 LAN sync server for one Main (or promoted Standby) session.
type SyncHub struct {
	store       *store.Store
	device      core.DeviceID
	priv        ed25519.PrivateKey
	pub         ed25519.PublicKey
	displayFunc DisplayProjectionFunc
	onImported  func(store.ImportReport)

	mu           sync.Mutex
	server       *http.Server
	listener     net.Listener
	listenAddr   string
	pairCode     string
	pairCodeExp  time.Time
	failWindow   []time.Time
	pendingPairs map[string]*PendingPair
	stationsSeen map[core.DeviceID]*StationSeen
	waiters      map[chan struct{}]struct{}
	mdns         *MDNSAnnouncer
}

// NewSyncHub constructs a LAN TLS hub bound to st and the Main station's Ed25519 identity.
func NewSyncHub(st *store.Store, device core.DeviceID, priv ed25519.PrivateKey, displayFunc DisplayProjectionFunc, onImported func(store.ImportReport)) *SyncHub {
	return &SyncHub{
		store:        st,
		device:       device,
		priv:         priv,
		pub:          priv.Public().(ed25519.PublicKey),
		displayFunc:  displayFunc,
		onImported:   onImported,
		pendingPairs: map[string]*PendingPair{},
		stationsSeen: map[core.DeviceID]*StationSeen{},
		waiters:      map[chan struct{}]struct{}{},
	}
}

// Start opens the TLS 1.3 sync listener on addr (e.g. ":41906" or "127.0.0.1:0")
// and optionally starts mDNS discovery advertisement.
func (h *SyncHub) Start(addr string, enableMDNS bool) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.server != nil {
		return h.listenAddr, nil
	}
	cert, err := NewStationCertificate(h.device, h.priv)
	if err != nil {
		return "", err
	}
	code, err := GeneratePairCode()
	if err != nil {
		return "", err
	}
	h.pairCode = code
	h.pairCodeExp = time.Now().Add(pairCodeTTL)

	rawLn, err := net.Listen("tcp", addr)
	if err != nil {
		return "", fmt.Errorf("listen sync port %s: %w", addr, err)
	}
	tlsCfg := &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{cert},
		ClientAuth:   tls.RequestClientCert,
	}
	tlsLn := tls.NewListener(rawLn, tlsCfg)

	mux := http.NewServeMux()
	mux.HandleFunc("POST /sync/pair/commit", h.handlePairCommit)
	mux.HandleFunc("POST /sync/pair/reveal", h.handlePairReveal)
	mux.HandleFunc("GET /sync/pair/status", h.handlePairStatus)
	mux.HandleFunc("POST /sync/exchange", h.handleExchange)
	mux.HandleFunc("GET /sync/wait", h.handleWait)
	mux.HandleFunc("GET /sync/display", h.handleDisplay)
	mux.HandleFunc("GET /sync/ktpack", h.handlePackDownload)
	mux.HandleFunc("POST /sync/handoff", h.handleHandoffRequest)

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	h.server = srv
	h.listener = tlsLn
	h.listenAddr = rawLn.Addr().String()

	go func() {
		_ = srv.Serve(tlsLn)
	}()

	if enableMDNS {
		if tcpAddr, ok := rawLn.Addr().(*net.TCPAddr); ok {
			tID, tName, rev := h.tournamentMeta()
			if tID.Valid() {
				if ann, err := StartMDNSAnnouncer(MDNSService{
					TournamentID:   tID,
					TournamentName: tName,
					Port:           tcpAddr.Port,
					AuthorityRev:   rev,
				}); err == nil {
					h.mdns = ann
				}
			}
		}
	}
	return h.listenAddr, nil
}

// Stop gracefully closes the TLS listener, mDNS announcer, and wakes waiting clients.
func (h *SyncHub) Stop() error {
	h.mu.Lock()
	srv := h.server
	mdns := h.mdns
	h.server = nil
	h.listener = nil
	h.listenAddr = ""
	h.mdns = nil
	h.notifyWaitersLocked()
	h.mu.Unlock()

	if mdns != nil {
		mdns.Close()
	}
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		return srv.Shutdown(ctx)
	}
	return nil
}

// Addr returns the bound TCP address, or empty if not running.
func (h *SyncHub) Addr() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.listenAddr
}

// PairCode returns the current room code and expiry, rotating it if expired.
func (h *SyncHub) PairCode() (string, time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.pairCode == "" || time.Now().After(h.pairCodeExp) {
		if code, err := GeneratePairCode(); err == nil {
			h.pairCode = code
			h.pairCodeExp = time.Now().Add(pairCodeTTL)
		}
	}
	return h.pairCode, h.pairCodeExp
}

// RotatePairCode explicitly generates a fresh single-use room code and
// invalidates all unapproved pending pairing sessions from the prior code.
func (h *SyncHub) RotatePairCode() (string, time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if code, err := GeneratePairCode(); err == nil {
		h.pairCode = code
		h.pairCodeExp = time.Now().Add(pairCodeTTL)
	}
	for id, p := range h.pendingPairs {
		if p.Status == "committed" || p.Status == "awaiting_approval" {
			delete(h.pendingPairs, id)
		}
	}
	return h.pairCode, h.pairCodeExp
}

func (h *SyncHub) pruneExpiredPairsLocked(now time.Time) {
	cutoffMs := now.Add(-pairCodeTTL).UnixMilli()
	for id, p := range h.pendingPairs {
		if p.CreatedAt < cutoffMs {
			delete(h.pendingPairs, id)
		}
	}
}

// PendingPairings returns all revealed pairing requests waiting for Head Table approval.
func (h *SyncHub) PendingPairings() []PendingPair {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pruneExpiredPairsLocked(time.Now())
	var out []PendingPair
	for _, p := range h.pendingPairs {
		if p.Status == "awaiting_approval" {
			cp := *p
			cp.ClientPub = append([]byte(nil), p.ClientPub...)
			out = append(out, cp)
		}
	}
	return out
}

// StationsSeen returns a snapshot of connected station telemetry.
func (h *SyncHub) StationsSeen() map[core.DeviceID]StationSeen {
	h.mu.Lock()
	out := make(map[core.DeviceID]StationSeen, len(h.stationsSeen))
	for id, st := range h.stationsSeen {
		out[id] = *st
	}
	h.mu.Unlock()
	// Filter persisted fork isolation outside h.mu so a station forked by ANY
	// peer exchange or USB pack NEVER reports as fresh!
	for id, st := range out {
		if forked, err := h.store.IsDeviceForked(id); err != nil || forked {
			st.LastExchangeAt = 0
			out[id] = st
		}
	}
	return out
}

// NotifyChanged wakes all /sync/wait long-pollers immediately after a local write.
func (h *SyncHub) NotifyChanged() {
	h.mu.Lock()
	h.notifyWaitersLocked()
	h.mu.Unlock()
}

func (h *SyncHub) notifyWaitersLocked() {
	for ch := range h.waiters {
		close(ch)
		delete(h.waiters, ch)
	}
}

func (h *SyncHub) tournamentMeta() (core.EntityID, string, string) {
	bootstrap, _, err := h.store.PublicTrust()
	if err != nil || bootstrap == "" {
		return "", "", ""
	}
	log, _, err := h.store.RestoreLog(nil)
	if err != nil {
		return "", "", ""
	}
	st := core.FoldTournament(log, bootstrap)
	return st.Tournament.ID, st.Tournament.Name, st.Authority.Revision.String()
}

func (h *SyncHub) recordPairFailureLocked() bool {
	now := time.Now()
	cutoff := now.Add(-time.Minute)
	kept := h.failWindow[:0]
	for _, ts := range h.failWindow {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	h.failWindow = kept
	if len(h.failWindow) >= maxGlobalFailRate {
		return false
	}
	h.failWindow = append(h.failWindow, now)
	return true
}

func (h *SyncHub) handlePairCommit(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil {
		writeSyncError(w, http.StatusBadRequest, "could not read pairing commit")
		return
	}
	var req PairCommitRequest
	if err := strictJSONUnmarshal(body, &req); err != nil {
		writeSyncError(w, http.StatusBadRequest, "invalid pairing commit payload")
		return
	}
	if req.ReducerVersion != core.ReducerVersion {
		writeSyncError(w, http.StatusConflict, fmt.Sprintf("Shinpanda version mismatch (joining v%d vs head table v%d) — update both laptops", req.ReducerVersion, core.ReducerVersion))
		return
	}
	if len(req.PublicKey) != ed25519.PublicKeySize || req.DeviceID != core.DerivedDeviceID(req.PublicKey) ||
		!req.RequestedRole.Valid() || req.RequestedRole == core.RoleMain || strings.TrimSpace(req.StationName) == "" {
		writeSyncError(w, http.StatusBadRequest, "invalid station identity or role in pairing request")
		return
	}
	if r.TLS != nil && len(r.TLS.PeerCertificates) > 0 {
		peerPub, err := peerEd25519Key(*r.TLS)
		if err != nil || !bytes.Equal(peerPub, req.PublicKey) {
			writeSyncError(w, http.StatusForbidden, "TLS client certificate does not match claimed station public key")
			return
		}
	}
	if !ed25519.Verify(req.PublicKey, pairCommitSigMsg(req.Code, req.DeviceID, req.CommitHex), req.CommitSig) {
		writeSyncError(w, http.StatusForbidden, "invalid station key possession signature")
		return
	}

	h.mu.Lock()
	if h.pairCode == "" || time.Now().After(h.pairCodeExp) || !strings.EqualFold(strings.TrimSpace(req.Code), h.pairCode) {
		allowed := h.recordPairFailureLocked()
		h.mu.Unlock()
		if !allowed {
			writeSyncError(w, http.StatusTooManyRequests, "too many invalid pairing codes — wait a minute and check the code on Head Table")
			return
		}
		writeSyncError(w, http.StatusForbidden, "pairing code is invalid or expired")
		return
	}
	// Rate-limit check even on valid code if locked out.
	now := time.Now()
	cutoff := now.Add(-time.Minute)
	fails := 0
	for _, ts := range h.failWindow {
		if ts.After(cutoff) {
			fails++
		}
	}
	if fails >= maxGlobalFailRate {
		h.mu.Unlock()
		writeSyncError(w, http.StatusTooManyRequests, "pairing temporarily rate-limited — wait a minute")
		return
	}
	h.pruneExpiredPairsLocked(now)
	if len(h.pendingPairs) >= maxPendingPairs {
		h.mu.Unlock()
		writeSyncError(w, http.StatusTooManyRequests, "too many pending pairing sessions — approve, decline, or rotate the pairing code")
		return
	}

	pairIDBytes := make([]byte, 12)
	_, _ = rand.Read(pairIDBytes)
	pairID := hex.EncodeToString(pairIDBytes)
	mainNonce := make([]byte, 32)
	_, _ = rand.Read(mainNonce)
	code := h.pairCode

	h.pendingPairs[pairID] = &PendingPair{
		PairID:        pairID,
		DeviceID:      req.DeviceID,
		ClientPub:     append([]byte(nil), req.PublicKey...),
		StationName:   strings.TrimSpace(req.StationName),
		RequestedRole: req.RequestedRole,
		CreatedAt:     now.UnixMilli(),
		Status:        "committed",
		code:          code,
		mainNonce:     mainNonce,
		commitHex:     req.CommitHex,
	}
	h.mu.Unlock()

	tID, tName, _ := h.tournamentMeta()
	writeSyncJSON(w, http.StatusOK, PairCommitResponse{
		PairID:         pairID,
		MainNonce:      mainNonce,
		MainDevice:     h.device,
		MainPub:        h.pub,
		TournamentID:   tID,
		TournamentName: tName,
		ReducerVersion: core.ReducerVersion,
	})
}

func (h *SyncHub) handlePairReveal(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 32<<10))
	if err != nil {
		writeSyncError(w, http.StatusBadRequest, "could not read pairing reveal")
		return
	}
	var req PairRevealRequest
	if err := strictJSONUnmarshal(body, &req); err != nil {
		writeSyncError(w, http.StatusBadRequest, "invalid pairing reveal payload")
		return
	}
	if len(req.ClientNonce) != 32 {
		writeSyncError(w, http.StatusBadRequest, "invalid client nonce")
		return
	}
	// Check pairing session existence & validity under mutex BEFORE doing any DB work!
	h.mu.Lock()
	h.pruneExpiredPairsLocked(time.Now())
	p, ok := h.pendingPairs[req.PairID]
	if !ok || p.Status != "committed" {
		h.mu.Unlock()
		writeSyncError(w, http.StatusNotFound, "unknown or already revealed pairing session")
		return
	}
	clientPub := append([]byte(nil), p.ClientPub...)
	commitHex := p.commitHex
	devID := p.DeviceID
	h.mu.Unlock()

	if !ed25519.Verify(clientPub, pairRevealSigMsg(req.PairID, req.ClientNonce), req.RevealSig) {
		writeSyncError(w, http.StatusForbidden, "invalid reveal signature")
		return
	}
	if pairCommitment(req.ClientNonce, clientPub, devID) != commitHex {
		h.mu.Lock()
		delete(h.pendingPairs, req.PairID)
		h.mu.Unlock()
		writeSyncError(w, http.StatusForbidden, "commitment mismatch — pairing aborted")
		return
	}
	tID, _, _ := h.tournamentMeta()

	h.mu.Lock()
	p, ok = h.pendingPairs[req.PairID]
	if !ok || p.Status != "committed" {
		h.mu.Unlock()
		writeSyncError(w, http.StatusNotFound, "unknown or already revealed pairing session")
		return
	}
	p.clientNonce = append([]byte(nil), req.ClientNonce...)
	p.SAS = ComputePairSAS(tID, p.PairID, p.code, h.pub, p.mainNonce, p.ClientPub, p.clientNonce, p.DeviceID, p.StationName, p.RequestedRole)
	p.Status = "awaiting_approval"
	sas := p.SAS
	h.mu.Unlock()

	writeSyncJSON(w, http.StatusOK, map[string]string{
		"status": "awaiting_approval",
		"sas":    sas,
	})
}

func (h *SyncHub) handlePairStatus(w http.ResponseWriter, r *http.Request) {
	pairID := r.URL.Query().Get("pair_id")
	if r.TLS == nil {
		writeSyncError(w, http.StatusForbidden, "TLS required")
		return
	}
	peerPub, err := peerEd25519Key(*r.TLS)
	if err != nil {
		writeSyncError(w, http.StatusForbidden, "station certificate required")
		return
	}
	h.mu.Lock()
	h.pruneExpiredPairsLocked(time.Now())
	p, ok := h.pendingPairs[pairID]
	if !ok || !bytes.Equal(peerPub, p.ClientPub) {
		h.mu.Unlock()
		writeSyncError(w, http.StatusNotFound, "pairing session not found")
		return
	}
	status := p.Status
	var res *PairStatusResponse
	if p.approvalRes != nil {
		cp := *p.approvalRes
		res = &cp
		// Drop sensitive pack bytes after single delivery so approved packs are never retained indefinitely!
		delete(h.pendingPairs, pairID)
	}
	h.mu.Unlock()

	if res != nil {
		writeSyncJSON(w, http.StatusOK, res)
		return
	}
	writeSyncJSON(w, http.StatusOK, PairStatusResponse{Status: status})
}

// ApprovePairing verifies the Head Table's 6-digit SAS confirmation, writes
// DeviceEnrolled (+ optional court/standby assignment), consumes the single-use
// room code, and prepares the approval response (strictly omitting .ktpack for RoleDisplay!).
func (h *SyncHub) ApprovePairing(pairID, sasInput string, finalRole core.StationRole, assignCourtID core.EntityID, operator string) (PendingPair, error) {
	if !finalRole.Valid() || finalRole == core.RoleMain {
		return PendingPair{}, errors.New("invalid role for joining station")
	}
	h.mu.Lock()
	h.pruneExpiredPairsLocked(time.Now())
	p, ok := h.pendingPairs[pairID]
	if !ok || p.Status != "awaiting_approval" {
		h.mu.Unlock()
		return PendingPair{}, errors.New("pairing request is not awaiting approval")
	}
	cleanInput := strings.ReplaceAll(strings.TrimSpace(sasInput), "-", "")
	cleanWant := strings.ReplaceAll(p.SAS, "-", "")
	if cleanInput != cleanWant {
		h.mu.Unlock()
		return PendingPair{}, errors.New("6-digit verification code does not match — check the joining laptop screen")
	}
	// Atomically consume the single-use room code and drop competing unapproved
	// pairing sessions under mutex BEFORE releasing the lock so two concurrent
	// approvals can never both succeed on one room code!
	p.Status = "approving"
	if fresh, err := GeneratePairCode(); err == nil {
		h.pairCode = fresh
		h.pairCodeExp = time.Now().Add(pairCodeTTL)
	}
	for id, other := range h.pendingPairs {
		if id != pairID && (other.Status == "committed" || other.Status == "awaiting_approval") {
			delete(h.pendingPairs, id)
		}
	}
	clientDev := p.DeviceID
	clientPub := append([]byte(nil), p.ClientPub...)
	stationName := p.StationName
	h.mu.Unlock()

	failApproving := func(reason string) {
		h.mu.Lock()
		if cur, exists := h.pendingPairs[pairID]; exists && cur.Status == "approving" {
			cur.Status = "rejected"
			cur.approvalRes = &PairStatusResponse{Status: "rejected", Reason: reason}
		}
		h.mu.Unlock()
	}

	bootstrap, keys, err := h.store.PublicTrust()
	if err != nil {
		failApproving(err.Error())
		return PendingPair{}, err
	}
	log, _, err := h.store.RestoreLog(nil)
	if err != nil {
		failApproving(err.Error())
		return PendingPair{}, err
	}
	state := core.FoldTournament(log, bootstrap)
	if state.Authority.Main != h.device {
		failApproving("only the active Main table can approve joining stations")
		return PendingPair{}, errors.New("only the active Main table can approve joining stations")
	}

	// Enroll the station's public key into trust and write DeviceEnrolled.
	if err := h.store.Enroll(clientDev, clientPub); err != nil {
		failApproving(err.Error())
		return PendingPair{}, fmt.Errorf("enroll station public key: %w", err)
	}
	now := time.Now().UnixMilli()
	reqs := []store.WriteRequest{{
		ID: "enroll-" + pairID,
		Draft: store.EventDraft{
			Type: core.DeviceEnrolled,
			Payload: core.DeviceEnrollmentPayload{
				DeviceID:  clientDev,
				PublicKey: clientPub,
				Name:      stationName,
				Role:      finalRole,
			},
			Operator: operator,
		},
	}}
	if finalRole == core.RoleCourt && assignCourtID != "" {
		c, ok := state.Courts[assignCourtID]
		if !ok {
			failApproving("unknown court selected for assignment")
			return PendingPair{}, errors.New("unknown court selected for assignment")
		}
		if c.DeviceID != clientDev {
			// Use contiguous VersionVector prefix (not raw SQL MAX(seq))!
			var throughSeq uint64
			if c.DeviceID != "" {
				throughSeq = log.VersionVector()[c.DeviceID]
			}
			reqs = append(reqs, store.WriteRequest{
				ID: "assign-" + pairID,
				Draft: store.EventDraft{
					Type: core.CourtDeviceChanged,
					Payload: core.CourtReassignment{
						CourtID:            assignCourtID,
						Previous:           c.DeviceID,
						Device:             clientDev,
						ExpectedAssignment: c.AssignmentEvent,
						ThroughSeq:         throughSeq,
					},
					Operator: operator,
				},
			})
		}
	}
	if finalRole == core.RoleStandby {
		reqs = append(reqs, store.WriteRequest{
			ID: "standby-" + pairID,
			Draft: store.EventDraft{
				Type: core.BackupMainDesignated,
				Payload: core.BackupDesignation{
					Previous: state.Authority.Revision,
					Backup:   clientDev,
				},
				Operator: operator,
			},
		})
	}
	if _, err := h.store.WriteBatch(h.device, h.priv, reqs, now); err != nil {
		failApproving(err.Error())
		return PendingPair{}, fmt.Errorf("record station approval: %w", err)
	}

	// Reload updated state for Standby pin and optional .ktpack.
	log, _, _ = h.store.RestoreLog(nil)
	state = core.FoldTournament(log, bootstrap)
	_, keys, _ = h.store.PublicTrust()

	var packBytes []byte
	// Display confidentiality: NEVER send .ktpack to display stations!
	if finalRole != core.RoleDisplay {
		packBytes, _, err = ExportPack(h.store, h.device, h.priv, "Head Table")
		if err != nil {
			failApproving("could not build initial sync pack")
			return PendingPair{}, fmt.Errorf("build initial sync pack: %w", err)
		}
	}
	var standbyPub []byte
	if state.Authority.Backup != "" {
		standbyPub = append([]byte(nil), keys[state.Authority.Backup]...)
	}

	approvalRes := &PairStatusResponse{
		Status:         "approved",
		Role:           finalRole,
		AssignCourtID:  assignCourtID,
		TournamentID:   state.Tournament.ID,
		TournamentName: state.Tournament.Name,
		BootstrapMain:  bootstrap,
		BootstrapPub:   append([]byte(nil), keys[bootstrap]...),
		MainDevice:     h.device,
		MainPub:        append([]byte(nil), h.pub...),
		StandbyDevice:  state.Authority.Backup,
		StandbyPub:     standbyPub,
		PackBytes:      packBytes,
	}

	h.mu.Lock()
	p.Status = "approved"
	p.FinalRole = finalRole
	p.AssignCourtID = assignCourtID
	p.approvalRes = approvalRes
	// Single-use room code: immediately rotate and drop any other unapproved sessions from the spent code.
	if fresh, err := GeneratePairCode(); err == nil {
		h.pairCode = fresh
		h.pairCodeExp = time.Now().Add(pairCodeTTL)
	}
	for id, other := range h.pendingPairs {
		if id != pairID && (other.Status == "committed" || other.Status == "awaiting_approval") {
			delete(h.pendingPairs, id)
		}
	}
	cp := *p
	h.notifyWaitersLocked()
	h.mu.Unlock()
	return cp, nil
}

// RejectPairing denies a pending pairing request.
func (h *SyncHub) RejectPairing(pairID, reason string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	p, ok := h.pendingPairs[pairID]
	if !ok || p.Status != "awaiting_approval" {
		return errors.New("pairing request is not awaiting approval")
	}
	if strings.TrimSpace(reason) == "" {
		reason = "Declined by Head Table"
	}
	p.Status = "rejected"
	p.approvalRes = &PairStatusResponse{Status: "rejected", Reason: reason}
	return nil
}

func (h *SyncHub) authenticateMTLS(r *http.Request) (core.DeviceID, core.DeviceEnrollment, core.TournamentState, *core.Log, error) {
	if r.TLS == nil {
		return "", core.DeviceEnrollment{}, core.TournamentState{}, nil, errors.New("TLS connection required")
	}
	peerPub, err := peerEd25519Key(*r.TLS)
	if err != nil {
		return "", core.DeviceEnrollment{}, core.TournamentState{}, nil, err
	}
	// Cheap key lookup BEFORE restoring/folding the full event log so
	// unauthenticated LAN clients cannot force full replay!
	bootstrap, keys, err := h.store.PublicTrust()
	if err != nil {
		return "", core.DeviceEnrollment{}, core.TournamentState{}, nil, err
	}
	var matched core.DeviceID
	for dev, pub := range keys {
		if bytes.Equal(pub, peerPub) {
			matched = dev
			break
		}
	}
	if matched == "" {
		return "", core.DeviceEnrollment{}, core.TournamentState{}, nil, errors.New("station certificate is not enrolled in this tournament")
	}
	log, _, err := h.store.RestoreLog(nil)
	if err != nil {
		return "", core.DeviceEnrollment{}, core.TournamentState{}, nil, err
	}
	state := core.FoldTournament(log, bootstrap)
	enr, ok := state.Devices[matched]
	if !ok && state.Tournament.ProtocolVersion >= 2 {
		return "", core.DeviceEnrollment{}, core.TournamentState{}, nil, errors.New("station is not enrolled in tournament history")
	}
	if enr.Revoked {
		return "", core.DeviceEnrollment{}, core.TournamentState{}, nil, errors.New("this station has been revoked by Head Table")
	}
	return matched, enr, state, log, nil
}

func (h *SyncHub) handleExchange(w http.ResponseWriter, r *http.Request) {
	dev, enr, state, log, err := h.authenticateMTLS(r)
	if err != nil {
		writeSyncError(w, http.StatusForbidden, err.Error())
		return
	}
	// Display confidentiality: NEVER serve raw tournament log or accept writes from displays!
	if enr.Role == core.RoleDisplay {
		writeSyncError(w, http.StatusForbidden, "display stations cannot access private tournament event logs")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxExchangeBytes+1))
	if err != nil || len(body) > maxExchangeBytes {
		writeSyncError(w, http.StatusRequestEntityTooLarge, "sync payload exceeds size limit")
		return
	}
	var req ExchangeRequest
	if err := strictJSONUnmarshal(body, &req); err != nil {
		writeSyncError(w, http.StatusBadRequest, "invalid sync exchange payload")
		return
	}
	if req.ReducerVersion != core.ReducerVersion {
		writeSyncError(w, http.StatusConflict, fmt.Sprintf("Shinpanda version mismatch (client v%d vs server v%d) — update before syncing", req.ReducerVersion, core.ReducerVersion))
		return
	}
	if req.TournamentID != state.Tournament.ID {
		writeSyncError(w, http.StatusConflict, "tournament ID mismatch")
		return
	}

	forked := core.DetectForks(log, req.SyncState)
	forkSet := map[core.DeviceID]bool{}
	for _, fdev := range forked {
		forkSet[fdev] = true
		if err := h.store.RecordFork(store.ForkRecord{
			Device: fdev,
			Seq:    req.SyncState.Vector[fdev],
			Reason: "prefix digest mismatch during LAN sync with " + string(dev),
		}); err != nil {
			writeSyncError(w, http.StatusInternalServerError, "could not persist fork isolation: "+err.Error())
			return
		}
	}

	var report store.ImportReport
	if len(req.Events) > 0 {
		filtered := req.Events
		if len(forkSet) > 0 {
			filtered = make([]core.Event, 0, len(req.Events))
			for _, e := range req.Events {
				if !forkSet[e.ID.Device] {
					filtered = append(filtered, e)
				}
			}
		}
		if len(filtered) > 0 {
			report, err = h.store.ImportVerified(filtered)
			if err != nil {
				writeSyncError(w, http.StatusInternalServerError, "could not import events: "+err.Error())
				return
			}
		}
	}

	// Reload canonical log & state after import.
	bootstrap, keys, err := h.store.PublicTrust()
	if err != nil {
		writeSyncError(w, http.StatusInternalServerError, err.Error())
		return
	}
	updatedLog, _, err := h.store.RestoreLog(nil)
	if err != nil {
		writeSyncError(w, http.StatusInternalServerError, err.Error())
		return
	}
	updatedState := core.FoldTournament(updatedLog, bootstrap)
	rev, _ := h.store.Revision()

	h.mu.Lock()
	seen := h.stationsSeen[dev]
	if seen == nil {
		seen = &StationSeen{DeviceID: dev}
		h.stationsSeen[dev] = seen
	}
	// Clear LastExchangeAt for EVERY forked device discovered in this exchange
	// (including third-party stations whose fork was surfaced by dev's sync).
	for fdev := range forkSet {
		if other := h.stationsSeen[fdev]; other != nil {
			other.LastExchangeAt = 0
		}
	}
	for _, fr := range report.Forks {
		if other := h.stationsSeen[fr.Device]; other != nil {
			other.LastExchangeAt = 0
		}
	}
	nowSeen := time.Now().UnixMilli()
	seen.LastSeenAt = nowSeen
	devForked, ferr := h.store.IsDeviceForked(dev)
	reportHasDevFork := false
	for _, fr := range report.Forks {
		if fr.Device == dev {
			reportHasDevFork = true
			break
		}
	}
	// Fail-closed freshness: NEVER refresh LastExchangeAt for a forked station
	// (whether detected by DetectForks, ImportVerified, or persisted in forked_devices)!
	if ferr == nil && !devForked && !forkSet[dev] && !reportHasDevFork {
		seen.LastExchangeAt = nowSeen
	} else {
		seen.LastExchangeAt = 0
	}
	seen.LastRemoteSeq = req.SyncState.Vector[dev]
	seen.RemoteAddr = r.RemoteAddr
	if report.Inserted > 0 {
		h.notifyWaitersLocked()
	}
	h.mu.Unlock()

	if report.Inserted > 0 && h.onImported != nil {
		h.onImported(report)
	}

	missing := updatedLog.Missing(req.SyncState.Vector)
	if len(missing) > maxExchangeEvents {
		missing = missing[:maxExchangeEvents]
	}
	var mainPub, standbyPub []byte
	if k := keys[updatedState.Authority.Main]; len(k) == ed25519.PublicKeySize {
		mainPub = append([]byte(nil), k...)
	}
	if updatedState.Authority.Backup != "" {
		if k := keys[updatedState.Authority.Backup]; len(k) == ed25519.PublicKeySize {
			standbyPub = append([]byte(nil), k...)
		}
	}

	writeSyncJSON(w, http.StatusOK, ExchangeResponse{
		TournamentID:   updatedState.Tournament.ID,
		ReducerVersion: core.ReducerVersion,
		Revision:       rev,
		SyncState:      updatedLog.SyncState(),
		Events:         missing,
		AuthorityMain:  updatedState.Authority.Main,
		MainPub:        mainPub,
		StandbyDevice:  updatedState.Authority.Backup,
		StandbyPub:     standbyPub,
		ForkedDevices:  forked,
		ServerTime:     time.Now().UnixMilli(),
	})
}

func (h *SyncHub) handleWait(w http.ResponseWriter, r *http.Request) {
	dev, _, state, _, err := h.authenticateMTLS(r)
	if err != nil {
		writeSyncError(w, http.StatusForbidden, err.Error())
		return
	}
	var since int64
	if raw := r.URL.Query().Get("since"); raw != "" {
		_, _ = fmt.Sscanf(raw, "%d", &since)
	}
	rev, _ := h.store.Revision()
	if rev > since {
		writeSyncJSON(w, http.StatusOK, map[string]any{
			"revision":       rev,
			"authority_main": state.Authority.Main,
			"standby_device": state.Authority.Backup,
		})
		return
	}

	ch := make(chan struct{})
	h.mu.Lock()
	h.waiters[ch] = struct{}{}
	seen := h.stationsSeen[dev]
	if seen == nil {
		seen = &StationSeen{DeviceID: dev}
		h.stationsSeen[dev] = seen
	}
	seen.LastSeenAt = time.Now().UnixMilli()
	h.mu.Unlock()

	defer func() {
		h.mu.Lock()
		delete(h.waiters, ch)
		h.mu.Unlock()
	}()

	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()
	select {
	case <-ch:
	case <-timer.C:
	case <-r.Context().Done():
		return
	}
	rev, _ = h.store.Revision()
	writeSyncJSON(w, http.StatusOK, map[string]any{
		"revision":       rev,
		"authority_main": state.Authority.Main,
		"standby_device": state.Authority.Backup,
	})
}

func (h *SyncHub) handleDisplay(w http.ResponseWriter, r *http.Request) {
	dev, _, _, _, err := h.authenticateMTLS(r)
	if err != nil {
		writeSyncError(w, http.StatusForbidden, err.Error())
		return
	}
	h.mu.Lock()
	seen := h.stationsSeen[dev]
	if seen == nil {
		seen = &StationSeen{DeviceID: dev}
		h.stationsSeen[dev] = seen
	}
	seen.LastSeenAt = time.Now().UnixMilli()
	h.mu.Unlock()

	if h.displayFunc == nil {
		writeSyncError(w, http.StatusNotFound, "display projection not configured")
		return
	}
	courtID := core.EntityID(r.URL.Query().Get("court"))
	proj, err := h.displayFunc(dev, courtID)
	if err != nil {
		writeSyncError(w, http.StatusServiceUnavailable, "display feed unavailable")
		return
	}
	writeSyncJSON(w, http.StatusOK, proj)
}

func (h *SyncHub) handlePackDownload(w http.ResponseWriter, r *http.Request) {
	_, enr, _, _, err := h.authenticateMTLS(r)
	if err != nil {
		writeSyncError(w, http.StatusForbidden, err.Error())
		return
	}
	if enr.Role == core.RoleDisplay {
		writeSyncError(w, http.StatusForbidden, "display stations cannot download full tournament packs")
		return
	}
	packBytes, _, err := ExportPack(h.store, h.device, h.priv, "Head Table")
	if err != nil {
		writeSyncError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(packBytes)
}

func (h *SyncHub) handleHandoffRequest(w http.ResponseWriter, r *http.Request) {
	dev, enr, state, _, err := h.authenticateMTLS(r)
	if err != nil {
		writeSyncError(w, http.StatusForbidden, err.Error())
		return
	}
	if enr.Role == core.RoleDisplay {
		writeSyncError(w, http.StatusForbidden, "display stations cannot request court handoff")
		return
	}
	var req struct {
		CourtID core.EntityID `json:"court_id"`
		Cancel  bool          `json:"cancel,omitempty"`
	}
	body, _ := io.ReadAll(io.LimitReader(r.Body, 4096))
	if err := strictJSONUnmarshal(body, &req); err != nil {
		writeSyncError(w, http.StatusBadRequest, "invalid handoff request")
		return
	}
	if !req.Cancel {
		c, ok := state.Courts[req.CourtID]
		if !ok || c.DeviceID != dev {
			writeSyncError(w, http.StatusForbidden, "this station does not currently own that court")
			return
		}
	}
	h.mu.Lock()
	seen := h.stationsSeen[dev]
	if seen == nil {
		seen = &StationSeen{DeviceID: dev}
		h.stationsSeen[dev] = seen
	}
	seen.LastSeenAt = time.Now().UnixMilli()
	seen.HandoffPending = !req.Cancel
	if req.Cancel {
		seen.HandoffCourtID = ""
	} else {
		seen.HandoffCourtID = req.CourtID
	}
	h.mu.Unlock()
	writeSyncJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func writeSyncJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeSyncError(w http.ResponseWriter, status int, msg string) {
	writeSyncJSON(w, status, map[string]string{"error": msg})
}

// ---------------------------------------------------------------------------
// LAN Sync Client (Commit-Reveal Pairing + Pinned Mutual-TLS Exchange)
// ---------------------------------------------------------------------------

// PairClientSession holds an in-progress commit-then-reveal pairing on the joining laptop.
type PairClientSession struct {
	HostAddr       string           `json:"host_addr"`
	PairID         string           `json:"pair_id"`
	SAS            string           `json:"sas"`
	TournamentID   core.EntityID    `json:"tournament_id"`
	TournamentName string           `json:"tournament_name"`
	MainDevice     core.DeviceID    `json:"main_device"`
	MainPub        []byte           `json:"main_pub"`
	StationDevice  core.DeviceID    `json:"station_device"`
	StationSeed    []byte           `json:"-"`
	StationName    string           `json:"station_name"`
	RequestedRole  core.StationRole `json:"requested_role"`
	httpClient     *http.Client
}

// StartLANPairing executes Step 1 (commit) + Step 2 (reveal) of commit-then-reveal
// pairing against Main's TLS listener, returning a PairClientSession containing the
// 6-digit SAS that the volunteer reads aloud to Head Table for mutual confirmation.
func StartLANPairing(ctx context.Context, hostAddr, code, stationName string, role core.StationRole) (*PairClientSession, error) {
	stationName = strings.TrimSpace(stationName)
	if hostAddr == "" || strings.TrimSpace(code) == "" || stationName == "" || !role.Valid() || role == core.RoleMain {
		return nil, errors.New("host address, 6-character code, station name and role are required")
	}
	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		return nil, err
	}
	priv := ed25519.NewKeyFromSeed(seed)
	pub := priv.Public().(ed25519.PublicKey)
	dev := core.DerivedDeviceID(pub)

	cert, err := NewStationCertificate(dev, priv)
	if err != nil {
		return nil, err
	}

	var capturedServerPub ed25519.PublicKey
	var capMu sync.Mutex
	firstContactClient := &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				MinVersion:         tls.VersionTLS13,
				Certificates:       []tls.Certificate{cert},
				InsecureSkipVerify: true, // First-contact key is pinned into the commit-reveal SAS transcript!
				VerifyConnection: func(cs tls.ConnectionState) error {
					k, err := peerEd25519Key(cs)
					if err != nil {
						return err
					}
					capMu.Lock()
					defer capMu.Unlock()
					if len(capturedServerPub) == 0 {
						capturedServerPub = append([]byte(nil), k...)
					} else if !bytes.Equal(capturedServerPub, k) {
						return errors.New("server TLS key changed mid-pairing")
					}
					return nil
				},
			},
		},
	}

	clientNonce := make([]byte, 32)
	if _, err := rand.Read(clientNonce); err != nil {
		return nil, err
	}
	commitHex := pairCommitment(clientNonce, pub, dev)
	commitSig := ed25519.Sign(priv, pairCommitSigMsg(code, dev, commitHex))

	baseURL := "https://" + hostAddr
	var commitRes PairCommitResponse
	if err := postSyncJSON(ctx, firstContactClient, baseURL+"/sync/pair/commit", PairCommitRequest{
		Code:           strings.ToUpper(strings.TrimSpace(code)),
		DeviceID:       dev,
		PublicKey:      pub,
		StationName:    stationName,
		RequestedRole:  role,
		ReducerVersion: core.ReducerVersion,
		CommitHex:      commitHex,
		CommitSig:      commitSig,
	}, &commitRes); err != nil {
		return nil, err
	}

	capMu.Lock()
	serverPub := append([]byte(nil), capturedServerPub...)
	capMu.Unlock()
	if !bytes.Equal(serverPub, commitRes.MainPub) {
		return nil, errors.New("server certificate key does not match claimed head-table key")
	}

	revealSig := ed25519.Sign(priv, pairRevealSigMsg(commitRes.PairID, clientNonce))
	var revealRes map[string]string
	if err := postSyncJSON(ctx, firstContactClient, baseURL+"/sync/pair/reveal", PairRevealRequest{
		PairID:      commitRes.PairID,
		ClientNonce: clientNonce,
		RevealSig:   revealSig,
	}, &revealRes); err != nil {
		return nil, err
	}

	sas := ComputePairSAS(
		commitRes.TournamentID, commitRes.PairID, code,
		serverPub, commitRes.MainNonce,
		pub, clientNonce,
		dev, stationName, role,
	)

	// Build strictly pinned mTLS client for polling status.
	pinnedClient := NewPinnedMTLSClient(cert, func() []ed25519.PublicKey {
		return []ed25519.PublicKey{serverPub}
	}, 15*time.Second)

	return &PairClientSession{
		HostAddr:       hostAddr,
		PairID:         commitRes.PairID,
		SAS:            sas,
		TournamentID:   commitRes.TournamentID,
		TournamentName: commitRes.TournamentName,
		MainDevice:     commitRes.MainDevice,
		MainPub:        serverPub,
		StationDevice:  dev,
		StationSeed:    seed,
		StationName:    stationName,
		RequestedRole:  role,
		httpClient:     pinnedClient,
	}, nil
}

// PollApproval checks whether Head Table has confirmed the 6-digit SAS and approved this station.
func (p *PairClientSession) PollApproval(ctx context.Context) (PairStatusResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+p.HostAddr+"/sync/pair/status?pair_id="+p.PairID, nil)
	if err != nil {
		return PairStatusResponse{}, err
	}
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return PairStatusResponse{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, MaxPackFileBytes+65536))
	if resp.StatusCode != http.StatusOK {
		return PairStatusResponse{}, parseSyncHTTPError(resp.StatusCode, raw)
	}
	var out PairStatusResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return PairStatusResponse{}, err
	}
	return out, nil
}

// NewPinnedMTLSClient builds a TLS 1.3 HTTP client presenting cert and
// verifying the server's Ed25519 key against allowedPins() inside
// VerifyConnection (covering both fresh and resumed TLS sessions!).
func NewPinnedMTLSClient(cert tls.Certificate, allowedPins func() []ed25519.PublicKey, timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				MinVersion:         tls.VersionTLS13,
				Certificates:       []tls.Certificate{cert},
				InsecureSkipVerify: true, // Pin verified in VerifyConnection below.
				VerifyConnection: func(cs tls.ConnectionState) error {
					peerPub, err := peerEd25519Key(cs)
					if err != nil {
						return err
					}
					for _, pin := range allowedPins() {
						if len(pin) == ed25519.PublicKeySize && bytes.Equal(peerPub, pin) {
							return nil
						}
					}
					return errors.New("refusing sync connection: server key does not match pinned Main or Standby key")
				},
			},
		},
	}
}

// SyncClientStatus reports honest, plain-language sync telemetry for a Court / Standby / Helper laptop.
type SyncClientStatus struct {
	Connected      bool            `json:"connected"`
	HubAddr        string          `json:"hub_addr"`
	LastSyncedAt   int64           `json:"last_synced_at"`
	LastLocalSeq   uint64          `json:"last_local_seq"`
	LastAckedSeq   uint64          `json:"last_acked_seq"`
	PendingCount   uint64          `json:"pending_count"`
	AuthorityMain  core.DeviceID   `json:"authority_main,omitempty"`
	LastError      string          `json:"last_error,omitempty"`
	ForkedDevices  []core.DeviceID `json:"forked_devices,omitempty"`
	HandoffPending bool            `json:"handoff_pending,omitempty"`
}

// SyncClient synchronizes a court/standby/helper Store with Main (or promoted Standby) over mTLS.
type SyncClient struct {
	store      *store.Store
	device     core.DeviceID
	priv       ed25519.PrivateKey
	httpClient *http.Client
	onUpdated  func(store.ImportReport)

	exchangeMu    sync.Mutex
	mu            sync.Mutex
	hubAddr       string
	bootstrapPins []ed25519.PublicKey // Used ONLY before first verified tournament replay succeeds
	remoteVector  core.VersionVector
	remoteRev     int64
	status        SyncClientStatus
	cancel        context.CancelFunc
	triggerCh     chan struct{}
	urgentCh      chan struct{}
	consecFails   int
	onHubChanged  func(string)
	wg            sync.WaitGroup
}

// NewSyncClient builds a pinned mTLS sync client for an enrolled non-display station.
func NewSyncClient(st *store.Store, device core.DeviceID, priv ed25519.PrivateKey, hubAddr string, initialPins []ed25519.PublicKey, onUpdated func(store.ImportReport)) (*SyncClient, error) {
	cert, err := NewStationCertificate(device, priv)
	if err != nil {
		return nil, err
	}
	c := &SyncClient{
		store:        st,
		device:       device,
		priv:         priv,
		hubAddr:      hubAddr,
		remoteVector: core.VersionVector{},
		onUpdated:    onUpdated,
		triggerCh:    make(chan struct{}, 1),
		urgentCh:     make(chan struct{}, 1),
	}
	for _, p := range initialPins {
		if len(p) == ed25519.PublicKeySize {
			c.bootstrapPins = append(c.bootstrapPins, append([]byte(nil), p...))
		}
	}
	c.status.HubAddr = hubAddr
	c.httpClient = NewPinnedMTLSClient(cert, c.allowedPins, 20*time.Second)
	return c, nil
}

// OnHubChanged registers a callback invoked when automatic Standby failover updates hubAddr.
func (c *SyncClient) OnHubChanged(fn func(string)) {
	c.mu.Lock()
	c.onHubChanged = fn
	c.mu.Unlock()
}

// allowedPins derives allowed TLS server keys EXCLUSIVELY from verified
// replay authority (current Main + active designated Standby). Once verified
// tournament state has loaded, initial bootstrapPins are cleared permanently
// so failed replays never fall back to stale pins.
func (c *SyncClient) allowedPins() []ed25519.PublicKey {
	if bootstrap, keys, err := c.store.PublicTrust(); err == nil && bootstrap != "" {
		if log, _, err := c.store.RestoreLog(nil); err == nil {
			st := core.FoldTournament(log, bootstrap)
			if st.Tournament.ID.Valid() {
				c.mu.Lock()
				c.bootstrapPins = nil
				c.mu.Unlock()
				var out []ed25519.PublicKey
				if k := keys[st.Authority.Main]; len(k) == ed25519.PublicKeySize {
					out = append(out, k)
				}
				if st.Authority.Backup != "" {
					if dev, ok := st.Devices[st.Authority.Backup]; !ok || !dev.Revoked {
						if k := keys[st.Authority.Backup]; len(k) == ed25519.PublicKeySize {
							out = append(out, k)
						}
					}
				}
				return out
			}
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]ed25519.PublicKey, len(c.bootstrapPins))
	copy(out, c.bootstrapPins)
	return out
}

// SetHubAddr switches the target hub address (e.g., after Standby promotes to Main),
// clearing peer-specific sync vectors and idle TLS connections immediately.
func (c *SyncClient) SetHubAddr(addr string) {
	c.mu.Lock()
	c.hubAddr = addr
	c.status.HubAddr = addr
	c.remoteVector = core.VersionVector{}
	c.remoteRev = 0
	c.consecFails = 0
	c.mu.Unlock()
	c.httpClient.CloseIdleConnections()
	c.NotifyUrgent()
}

// NotifyChanged schedules a coalesced (250ms) sync push for live marks.
func (c *SyncClient) NotifyChanged() {
	select {
	case c.triggerCh <- struct{}{}:
	default:
	}
}

// NotifyUrgent schedules an immediate sync push for confirmed results or authority changes.
func (c *SyncClient) NotifyUrgent() {
	select {
	case c.urgentCh <- struct{}{}:
	default:
	}
}

// Status returns a snapshot of the client's honest sync telemetry.
func (c *SyncClient) Status() SyncClientStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	st := c.status
	if lastLocal, err := c.store.LastSeq(c.device); err == nil {
		st.LastLocalSeq = lastLocal
		if lastLocal > st.LastAckedSeq {
			st.PendingCount = lastLocal - st.LastAckedSeq
		} else {
			st.PendingCount = 0
		}
	}
	return st
}

// RequestHandoff notifies Main that this station wants to hand over a court
// WITHOUT locking local scoring until Main signs CourtDeviceChanged.
func (c *SyncClient) RequestHandoff(ctx context.Context, courtID core.EntityID, cancel bool) error {
	c.mu.Lock()
	addr := c.hubAddr
	c.mu.Unlock()
	var res map[string]bool
	if err := postSyncJSON(ctx, c.httpClient, "https://"+addr+"/sync/handoff", map[string]any{
		"court_id": courtID,
		"cancel":   cancel,
	}, &res); err != nil {
		return err
	}
	c.mu.Lock()
	c.status.HandoffPending = !cancel
	c.mu.Unlock()
	return nil
}

// ExchangeOnce performs a single serialized bidirectional authenticated sync
// exchange with the hub, validating tournament/reducer identity and freezing
// acknowledgments for any forked device.
func (c *SyncClient) ExchangeOnce(ctx context.Context) (store.ImportReport, error) {
	c.exchangeMu.Lock()
	defer c.exchangeMu.Unlock()

	bootstrap, _, err := c.store.PublicTrust()
	if err != nil {
		return store.ImportReport{}, err
	}
	localLog, _, err := c.store.RestoreLog(nil)
	if err != nil {
		return store.ImportReport{}, err
	}
	localState := core.FoldTournament(localLog, bootstrap)
	if !localState.Tournament.ID.Valid() {
		return store.ImportReport{}, errors.New("tournament not initialized locally")
	}

	c.mu.Lock()
	addr := c.hubAddr
	remoteVec := make(core.VersionVector, len(c.remoteVector))
	for k, v := range c.remoteVector {
		remoteVec[k] = v
	}
	c.mu.Unlock()

	toSend := localLog.Missing(remoteVec)
	if len(toSend) > maxExchangeEvents {
		toSend = toSend[:maxExchangeEvents]
	}
	var resp ExchangeResponse
	if err := postSyncJSON(ctx, c.httpClient, "https://"+addr+"/sync/exchange", ExchangeRequest{
		TournamentID:   localState.Tournament.ID,
		ReducerVersion: core.ReducerVersion,
		SyncState:      localLog.SyncState(),
		Events:         toSend,
	}, &resp); err != nil {
		c.mu.Lock()
		c.status.Connected = false
		c.status.LastError = err.Error()
		c.consecFails++
		shouldDiscover := c.consecFails >= 2
		c.mu.Unlock()
		if shouldDiscover {
			c.tryFailoverDiscovery(ctx, localState.Tournament.ID)
		}
		return store.ImportReport{}, err
	}
	if resp.TournamentID != localState.Tournament.ID {
		return store.ImportReport{}, errors.New("hub response tournament ID mismatch")
	}
	if resp.ReducerVersion != core.ReducerVersion {
		return store.ImportReport{}, fmt.Errorf("hub reducer version mismatch (v%d vs v%d)", resp.ReducerVersion, core.ReducerVersion)
	}

	forked := core.DetectForks(localLog, resp.SyncState)
	forked = append(forked, resp.ForkedDevices...)
	forkSet := map[core.DeviceID]bool{}
	for _, fdev := range forked {
		forkSet[fdev] = true
		if err := c.store.RecordFork(store.ForkRecord{
			Device: fdev,
			Seq:    resp.SyncState.Vector[fdev],
			Reason: "prefix digest mismatch during LAN sync with hub",
		}); err != nil {
			return store.ImportReport{}, fmt.Errorf("persist fork isolation for %s: %w", fdev, err)
		}
	}

	var report store.ImportReport
	if len(resp.Events) > 0 {
		filtered := resp.Events
		if len(forkSet) > 0 {
			filtered = make([]core.Event, 0, len(resp.Events))
			for _, e := range resp.Events {
				if !forkSet[e.ID.Device] {
					filtered = append(filtered, e)
				}
			}
		}
		if len(filtered) > 0 {
			report, err = c.store.ImportVerified(filtered)
			if err != nil {
				return store.ImportReport{}, err
			}
		}
	}

	c.mu.Lock()
	c.consecFails = 0
	authorityChanged := c.status.AuthorityMain != "" && resp.AuthorityMain != c.status.AuthorityMain
	// Replace remoteVector with this hub's current verified vector (preserving frozen entries for forked devices).
	nextVec := make(core.VersionVector, len(resp.SyncState.Vector))
	for dev, seq := range resp.SyncState.Vector {
		if forkSet[dev] {
			nextVec[dev] = c.remoteVector[dev]
		} else {
			nextVec[dev] = seq
		}
	}
	c.remoteVector = nextVec
	c.remoteRev = resp.Revision
	c.status.Connected = true
	c.status.LastSyncedAt = time.Now().UnixMilli()
	if !forkSet[c.device] {
		c.status.LastAckedSeq = resp.SyncState.Vector[c.device]
	}
	c.status.AuthorityMain = resp.AuthorityMain
	c.status.LastError = ""
	c.status.ForkedDevices = forked
	c.mu.Unlock()
	if authorityChanged {
		c.httpClient.CloseIdleConnections()
	}

	if report.Inserted > 0 && c.onUpdated != nil {
		c.onUpdated(report)
	}
	if len(resp.Events) == maxExchangeEvents || len(toSend) == maxExchangeEvents {
		c.NotifyUrgent()
	}
	return report, nil
}

func (c *SyncClient) tryFailoverDiscovery(ctx context.Context, tournamentID core.EntityID) {
	hubs := DiscoverLANHubs(ctx, 1200*time.Millisecond)
	for _, h := range hubs {
		if h.TournamentID != tournamentID || h.Host == "" || h.Port <= 0 {
			continue
		}
		candidate := fmt.Sprintf("%s:%d", h.Host, h.Port)
		c.mu.Lock()
		cur := c.hubAddr
		cb := c.onHubChanged
		c.mu.Unlock()
		if candidate == cur {
			continue
		}
		probeReq, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+candidate+"/sync/wait?since=0", nil)
		if err != nil {
			continue
		}
		resp, err := c.httpClient.Do(probeReq)
		if err != nil {
			continue
		}
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			c.mu.Lock()
			c.hubAddr = candidate
			c.status.HubAddr = candidate
			c.remoteVector = core.VersionVector{}
			c.remoteRev = 0
			c.consecFails = 0
			c.mu.Unlock()
			c.httpClient.CloseIdleConnections()
			if cb != nil {
				cb(candidate)
			}
			c.NotifyUrgent()
			return
		}
	}
}

// Start runs the background push + long-poll sync loops until Stop() is called.
func (c *SyncClient) Start() {
	c.mu.Lock()
	if c.cancel != nil {
		c.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.cancel = cancel
	c.mu.Unlock()

	// Initial exchange + push coalescer (250ms debounce for live marks, instant for urgent).
	c.wg.Add(2)
	go func() {
		defer c.wg.Done()
		_, _ = c.ExchangeOnce(ctx)
		var debounce *time.Timer
		var debounceC <-chan time.Time
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				if debounce != nil {
					debounce.Stop()
				}
				return
			case <-c.urgentCh:
				if debounce != nil {
					debounce.Stop()
					debounce = nil
					debounceC = nil
				}
				_, _ = c.ExchangeOnce(ctx)
			case <-c.triggerCh:
				if debounce == nil {
					debounce = time.NewTimer(250 * time.Millisecond)
					debounceC = debounce.C
				}
			case <-debounceC:
				debounce = nil
				debounceC = nil
				_, _ = c.ExchangeOnce(ctx)
			case <-ticker.C:
				_, _ = c.ExchangeOnce(ctx)
			}
		}
	}()

	// Long-poll /sync/wait loop for sub-200ms pull wakeups.
	go func() {
		defer c.wg.Done()
		for {
			if ctx.Err() != nil {
				return
			}
			c.mu.Lock()
			addr := c.hubAddr
			since := c.remoteRev
			c.mu.Unlock()

			req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("https://%s/sync/wait?since=%d", addr, since), nil)
			if err != nil {
				return
			}
			resp, err := c.httpClient.Do(req)
			if err != nil {
				select {
				case <-ctx.Done():
					return
				case <-time.After(2 * time.Second):
				}
				continue
			}
			if resp.StatusCode != http.StatusOK {
				_ = resp.Body.Close()
				select {
				case <-ctx.Done():
					return
				case <-time.After(3 * time.Second):
				}
				continue
			}
			var waitRes struct {
				Revision int64 `json:"revision"`
			}
			_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&waitRes)
			_ = resp.Body.Close()
			if waitRes.Revision > since {
				_, _ = c.ExchangeOnce(ctx)
			}
		}
	}()
}

// Stop terminates background sync loops and waits until all workers exit
// cleanly so database replacement/close can never race with active sync I/O.
func (c *SyncClient) Stop() {
	c.mu.Lock()
	cancel := c.cancel
	c.cancel = nil
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	c.httpClient.CloseIdleConnections()
	c.wg.Wait()
}

// FetchRemoteDisplay queries /sync/display over pinned mTLS (used by remote Display stations).
func FetchRemoteDisplay(ctx context.Context, client *http.Client, hubAddr string, courtID core.EntityID) ([]byte, error) {
	url := "https://" + hubAddr + "/sync/display"
	if courtID != "" {
		url += "?court=" + string(courtID)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, parseSyncHTTPError(resp.StatusCode, raw)
	}
	return raw, nil
}

func postSyncJSON(ctx context.Context, client *http.Client, url string, reqBody any, out any) error {
	raw, err := json.Marshal(reqBody)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	respRaw, err := io.ReadAll(io.LimitReader(resp.Body, maxExchangeBytes+65536))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return parseSyncHTTPError(resp.StatusCode, respRaw)
	}
	if out != nil {
		return json.Unmarshal(respRaw, out)
	}
	return nil
}

func parseSyncHTTPError(status int, raw []byte) error {
	var errObj struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(raw, &errObj) == nil && errObj.Error != "" {
		return fmt.Errorf("sync error (%d): %s", status, errObj.Error)
	}
	return fmt.Errorf("sync HTTP status %d", status)
}

// LocalLANIPs returns non-loopback IPv4 addresses on up interfaces so Head Table
// can display reachable LAN addresses for manual fallback when mDNS is blocked.
func LocalLANIPs() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var ips []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipNet.IP.To4()
			if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() {
				continue
			}
			ips = append(ips, ip4.String())
		}
	}
	return ips
}
