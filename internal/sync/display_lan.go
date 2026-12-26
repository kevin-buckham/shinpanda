package sync

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kevin-buckham/shinpanda/internal/core"
)

const (
	// DefaultDisplayPort is the opt-in TLS 1.3 port for LAN browser TVs.
	// Single-laptop mode keeps this server OFF by default.
	DefaultDisplayPort = 41908

	maxPendingBrowserDisplays = 32
	browserCodeTTL            = 5 * time.Minute
	browserRegisterWindow     = time.Minute
	browserRegisterMaxPerMin  = 15
)

// DisplayConfig holds Head-Table-assigned presentation settings for one TV.
type DisplayConfig struct {
	Layout     string        `json:"layout"` // "score", "call", "hall", "bracket", "results"
	CourtID    core.EntityID `json:"courtID,omitempty"`
	Style      string        `json:"style"` // "modern", "ajkf"
	Division   string        `json:"division,omitempty"`
	LeftSide   string        `json:"leftSide"`   // "red", "white"
	ScreenMode string        `json:"screenMode"` // "live", "privacy", "calibration"
}

// Normalize enforces strict allowlist values on a DisplayConfig.
func (c DisplayConfig) Normalize() DisplayConfig {
	switch c.Layout {
	case "score", "call", "hall", "bracket", "results":
	default:
		c.Layout = "score"
	}
	switch c.Style {
	case "modern", "ajkf":
	default:
		c.Style = "modern"
	}
	if c.LeftSide != "white" {
		c.LeftSide = "red"
	}
	switch c.ScreenMode {
	case "live", "privacy", "calibration":
	default:
		c.ScreenMode = "live"
	}
	c.Division = strings.TrimSpace(c.Division)
	return c
}

// DisplayAssignment binds a paired mTLS display station or TLS LAN browser TV
// to a specific session and server-enforced presentation scope.
type DisplayAssignment struct {
	DisplayID      string        `json:"displayID"`
	SessionID      string        `json:"sessionID"`
	Kind           string        `json:"kind"` // "mtls" or "browser"
	Name           string        `json:"name"`
	Config         DisplayConfig `json:"config"`
	ConfigRevision int64         `json:"configRevision"`
	TokenHash      string        `json:"tokenHash,omitempty"`
	LastSeenAt     int64         `json:"lastSeenAt,omitempty"`
	Revoked        bool          `json:"revoked,omitempty"`
}

// PublicAssignmentInfo strips internal token hashes for Head Table JSON responses.
type PublicAssignmentInfo struct {
	DisplayID      string        `json:"displayID"`
	SessionID      string        `json:"sessionID"`
	Kind           string        `json:"kind"`
	Name           string        `json:"name"`
	Config         DisplayConfig `json:"config"`
	ConfigRevision int64         `json:"configRevision"`
	LastSeenAt     int64         `json:"lastSeenAt,omitempty"`
}

// PendingDisplayCode represents an unpaired LAN browser TV displaying a 4-digit
// single-use rendezvous code.
type PendingDisplayCode struct {
	Code      string `json:"code"`
	ExpiresAt int64  `json:"expiresAt"`
	tokenHash string
	displayID string
}

// DisplayRegistry persists paired TV assignments (mode 0600) and manages
// short-lived 4-digit browser pairing codes with 256-bit bearer capabilities.
type DisplayRegistry struct {
	mu                sync.Mutex
	path              string
	assignments       map[string]*DisplayAssignment  // key: displayID
	byTokenHash       map[string]string              // tokenHash -> displayID
	revokedHashes     map[string]bool                // fail-closed in-memory token blocklist
	revokedDisplayIDs map[string]bool                // fail-closed revoked mTLS/browser display IDs
	pendingCodes      map[string]*PendingDisplayCode // code -> pending
	pendingToken      map[string]*PendingDisplayCode // tokenHash -> pending
	regWindow         []time.Time
}

// OpenDisplayRegistry loads or initializes the persisted display config file.
func OpenDisplayRegistry(dataDir string) *DisplayRegistry {
	reg := &DisplayRegistry{
		path:              filepath.Join(dataDir, "displays.json"),
		assignments:       map[string]*DisplayAssignment{},
		byTokenHash:       map[string]string{},
		revokedHashes:     map[string]bool{},
		revokedDisplayIDs: map[string]bool{},
		pendingCodes:      map[string]*PendingDisplayCode{},
		pendingToken:      map[string]*PendingDisplayCode{},
	}
	if dataDir == "" {
		return reg
	}
	raw, err := os.ReadFile(reg.path)
	if err != nil {
		return reg
	}
	var list []DisplayAssignment
	if err := json.Unmarshal(raw, &list); err != nil {
		return reg
	}
	for _, a := range list {
		if a.DisplayID == "" || a.Revoked {
			continue
		}
		a.Config = a.Config.Normalize()
		cp := a
		reg.assignments[a.DisplayID] = &cp
		if a.TokenHash != "" {
			reg.byTokenHash[a.TokenHash] = a.DisplayID
		}
	}
	return reg
}

func (r *DisplayRegistry) saveCandidateLocked(candidate map[string]*DisplayAssignment) error {
	if r.path == "" {
		return nil
	}
	list := make([]DisplayAssignment, 0, len(candidate))
	for _, a := range candidate {
		if !a.Revoked {
			list = append(list, *a)
		}
	}
	slices.SortFunc(list, func(a, b DisplayAssignment) int {
		return strings.Compare(a.DisplayID, b.DisplayID)
	})
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return WriteFileAtomic(r.path, raw, 0600)
}

func (r *DisplayRegistry) saveLocked() error {
	return r.saveCandidateLocked(r.assignments)
}

func hashCapabilityToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (r *DisplayRegistry) prunePendingLocked(now time.Time) {
	nowMs := now.UnixMilli()
	for code, p := range r.pendingCodes {
		if p.ExpiresAt <= nowMs {
			delete(r.pendingCodes, code)
			delete(r.pendingToken, p.tokenHash)
		}
	}
}

// RegisterPendingBrowser issues a single-use 4-digit rendezvous code bound to a
// 256-bit random capability token (returned only in the JSON response body).
func (r *DisplayRegistry) RegisterPendingBrowser() (code, token string, expiresAt int64, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	r.prunePendingLocked(now)

	// Rate-limit registration requests to prevent code-table exhaustion.
	cutoff := now.Add(-browserRegisterWindow)
	kept := r.regWindow[:0]
	for _, t := range r.regWindow {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	r.regWindow = kept
	if len(r.regWindow) >= browserRegisterMaxPerMin {
		return "", "", 0, errors.New("too many display registration attempts — try again shortly")
	}
	if len(r.pendingCodes) >= maxPendingBrowserDisplays {
		return "", "", 0, errors.New("pending display limit reached — pair or wait for old codes to expire")
	}
	r.regWindow = append(r.regWindow, now)

	// Generate unique 4-digit code.
	for attempts := 0; attempts < 64; attempts++ {
		n, rerr := rand.Int(rand.Reader, big.NewInt(10000))
		if rerr != nil {
			return "", "", 0, rerr
		}
		candidate := fmt.Sprintf("%04d", n.Int64())
		if _, exists := r.pendingCodes[candidate]; !exists {
			code = candidate
			break
		}
	}
	if code == "" {
		return "", "", 0, errors.New("could not allocate display code")
	}

	tokBytes := make([]byte, 32)
	if _, rerr := rand.Read(tokBytes); rerr != nil {
		return "", "", 0, rerr
	}
	token = hex.EncodeToString(tokBytes)
	tokHash := hashCapabilityToken(token)
	idBytes := make([]byte, 8)
	_, _ = rand.Read(idBytes)
	dispID := "disp-" + hex.EncodeToString(idBytes)

	exp := now.Add(browserCodeTTL).UnixMilli()
	pending := &PendingDisplayCode{
		Code:      code,
		ExpiresAt: exp,
		tokenHash: tokHash,
		displayID: dispID,
	}
	r.pendingCodes[code] = pending
	r.pendingToken[tokHash] = pending
	return code, token, exp, nil
}

// ApproveBrowserCode consumes a pending 4-digit code and binds its bearer token
// to a specific session and server-enforced display scope.
func (r *DisplayRegistry) ApproveBrowserCode(sessionID, code, name string, cfg DisplayConfig) (PublicAssignmentInfo, error) {
	code = strings.TrimSpace(code)
	name = strings.TrimSpace(name)
	if len(code) != 4 {
		return PublicAssignmentInfo{}, errors.New("enter the 4-digit code shown on the TV")
	}
	if sessionID == "" {
		return PublicAssignmentInfo{}, errors.New("missing session ID")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.prunePendingLocked(time.Now())
	pending, ok := r.pendingCodes[code]
	if !ok {
		return PublicAssignmentInfo{}, errors.New("display code not found or expired")
	}
	if name == "" {
		name = "TV " + code
	}
	a := &DisplayAssignment{
		DisplayID:      pending.displayID,
		SessionID:      sessionID,
		Kind:           "browser",
		Name:           name,
		Config:         cfg.Normalize(),
		ConfigRevision: 1,
		TokenHash:      pending.tokenHash,
		LastSeenAt:     time.Now().UnixMilli(),
	}
	// Persist candidate snapshot FIRST; publish grant in memory only after durable write succeeds!
	candidate := make(map[string]*DisplayAssignment, len(r.assignments)+1)
	for k, v := range r.assignments {
		candidate[k] = v
	}
	candidate[a.DisplayID] = a
	if err := r.saveCandidateLocked(candidate); err != nil {
		return PublicAssignmentInfo{}, err
	}
	// Single-use: consume the 4-digit rendezvous code and publish token grant atomically.
	delete(r.pendingCodes, code)
	delete(r.pendingToken, pending.tokenHash)
	r.assignments[a.DisplayID] = a
	r.byTokenHash[a.TokenHash] = a.DisplayID
	return toPublicAssignment(*a), nil
}

// SetAssignment updates (or creates for an mTLS display station) a TV's remote config.
func (r *DisplayRegistry) SetAssignment(sessionID, displayID, kind, name string, cfg DisplayConfig) (PublicAssignmentInfo, error) {
	displayID = strings.TrimSpace(displayID)
	if displayID == "" || sessionID == "" {
		return PublicAssignmentInfo{}, errors.New("missing session or display ID")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	existing, ok := r.assignments[displayID]
	var next DisplayAssignment
	if !ok || existing.Revoked {
		if kind == "" {
			kind = "mtls"
		}
		if strings.TrimSpace(name) == "" {
			name = displayID
		}
		next = DisplayAssignment{
			DisplayID:      displayID,
			SessionID:      sessionID,
			Kind:           kind,
			Name:           strings.TrimSpace(name),
			Config:         cfg.Normalize(),
			ConfigRevision: 1,
		}
	} else {
		if existing.SessionID != sessionID {
			return PublicAssignmentInfo{}, errors.New("display belongs to a different tournament")
		}
		next = *existing
		if strings.TrimSpace(name) != "" {
			next.Name = strings.TrimSpace(name)
		}
		next.Config = cfg.Normalize()
		next.ConfigRevision++
	}
	candidate := make(map[string]*DisplayAssignment, len(r.assignments)+1)
	for k, v := range r.assignments {
		candidate[k] = v
	}
	cp := next
	candidate[displayID] = &cp
	if err := r.saveCandidateLocked(candidate); err != nil {
		return PublicAssignmentInfo{}, err
	}
	delete(r.revokedDisplayIDs, sessionID+"|"+displayID)
	r.assignments[displayID] = &cp
	return toPublicAssignment(cp), nil
}

// RevokeDisplay immediately revokes a browser TV's bearer capability or removes an assignment.
// Revocation fails closed in memory even if disk persistence fails (and returns the persistence error).
func (r *DisplayRegistry) RevokeDisplay(sessionID, displayID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, ok := r.assignments[displayID]
	if !ok || a.SessionID != sessionID {
		return errors.New("display not found")
	}
	a.Revoked = true
	r.revokedDisplayIDs[sessionID+"|"+displayID] = true
	if a.TokenHash != "" {
		r.revokedHashes[a.TokenHash] = true
		delete(r.byTokenHash, a.TokenHash)
	}
	delete(r.assignments, displayID)
	return r.saveLocked()
}

// IsRevokedDisplay reports whether displayID was explicitly revoked for sessionID.
func (r *DisplayRegistry) IsRevokedDisplay(sessionID, displayID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.revokedDisplayIDs[sessionID+"|"+displayID]
}

// LookupByDisplayID returns the current assignment for a paired mTLS display station.
func (r *DisplayRegistry) LookupByDisplayID(sessionID, displayID string) (DisplayAssignment, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, ok := r.assignments[displayID]
	if !ok || a.Revoked || a.SessionID != sessionID {
		return DisplayAssignment{}, false
	}
	a.LastSeenAt = time.Now().UnixMilli()
	return *a, true
}

// PollBrowserToken reports the pairing state (and current pending 4-digit code
// bound to the caller's own bearer token so browser reload stays recoverable).
func (r *DisplayRegistry) PollBrowserToken(token string) (status, code string, assignment *PublicAssignmentInfo) {
	token = strings.TrimSpace(token)
	if token == "" {
		return "revoked", "", nil
	}
	tokHash := hashCapabilityToken(token)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.prunePendingLocked(time.Now())
	if dispID, ok := r.byTokenHash[tokHash]; ok {
		if a, exists := r.assignments[dispID]; exists && !a.Revoked {
			a.LastSeenAt = time.Now().UnixMilli()
			pub := toPublicAssignment(*a)
			return "paired", "", &pub
		}
	}
	if p, ok := r.pendingToken[tokHash]; ok {
		return "pending", p.Code, nil
	}
	return "revoked", "", nil
}

// AuthorizeBrowserToken resolves a bearer token to its server-enforced DisplayAssignment.
func (r *DisplayRegistry) AuthorizeBrowserToken(token string) (DisplayAssignment, bool) {
	token = strings.TrimSpace(token)
	if token == "" {
		return DisplayAssignment{}, false
	}
	tokHash := hashCapabilityToken(token)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.revokedHashes[tokHash] {
		return DisplayAssignment{}, false
	}
	dispID, ok := r.byTokenHash[tokHash]
	if !ok {
		return DisplayAssignment{}, false
	}
	a, exists := r.assignments[dispID]
	if !exists || a.Revoked {
		return DisplayAssignment{}, false
	}
	a.LastSeenAt = time.Now().UnixMilli()
	return *a, true
}

// ListForSession lists all paired displays for sessionID and active 4-digit codes.
func (r *DisplayRegistry) ListForSession(sessionID string) (paired []PublicAssignmentInfo, pending []PendingDisplayCode) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.prunePendingLocked(time.Now())
	for _, a := range r.assignments {
		if !a.Revoked && a.SessionID == sessionID {
			paired = append(paired, toPublicAssignment(*a))
		}
	}
	slices.SortFunc(paired, func(a, b PublicAssignmentInfo) int {
		return strings.Compare(a.Name, b.Name)
	})
	for _, p := range r.pendingCodes {
		pending = append(pending, PendingDisplayCode{
			Code:      p.Code,
			ExpiresAt: p.ExpiresAt,
		})
	}
	slices.SortFunc(pending, func(a, b PendingDisplayCode) int {
		return strings.Compare(a.Code, b.Code)
	})
	return paired, pending
}

func toPublicAssignment(a DisplayAssignment) PublicAssignmentInfo {
	return PublicAssignmentInfo{
		DisplayID:      a.DisplayID,
		SessionID:      a.SessionID,
		Kind:           a.Kind,
		Name:           a.Name,
		Config:         a.Config,
		ConfigRevision: a.ConfigRevision,
		LastSeenAt:     a.LastSeenAt,
	}
}

// BrowserDisplayProjectionFunc builds the strictly minimized public display payload
// for a verified DisplayAssignment (never trusting query-string overrides!).
type BrowserDisplayProjectionFunc func(assignment DisplayAssignment) (any, error)

// DisplayLANServer is an opt-in TLS 1.3 HTTPS server exposing ONLY static display
// assets, 4-digit pairing, and bearer-authenticated minimized display feeds.
// It is OFF by default so single-laptop mode binds 127.0.0.1 only.
type DisplayLANServer struct {
	registry   *DisplayRegistry
	assetsFS   fs.FS
	projectFn  BrowserDisplayProjectionFunc
	mu         sync.Mutex
	server     *http.Server
	listener   net.Listener
	listenAddr string
	sessionID  string
}

// NewDisplayLANServer constructs an opt-in TLS LAN browser TV server.
func NewDisplayLANServer(registry *DisplayRegistry, assetsFS fs.FS, projectFn BrowserDisplayProjectionFunc) *DisplayLANServer {
	return &DisplayLANServer{
		registry:  registry,
		assetsFS:  assetsFS,
		projectFn: projectFn,
	}
}

// newBrowserDisplayCertificate generates a self-signed ECDSA P-256 TLS
// certificate for browser/TV HTTPS connections. Mainstream browsers (Chrome,
// Safari, Edge, Firefox) reject Ed25519 server certificates with
// ERR_SSL_VERSION_OR_CIPHER_MISMATCH, whereas ECDSA P-256 works universally.
func newBrowserDisplayCertificate() (tls.Certificate, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("generate display TLS key: %w", err)
	}
	serialBytes := make([]byte, 16)
	_, _ = rand.Read(serialBytes)
	serial := new(big.Int).SetBytes(serialBytes)
	now := time.Now().UTC()

	ips := []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}
	for _, raw := range LocalLANIPs() {
		if ip := net.ParseIP(raw); ip != nil {
			ips = append(ips, ip)
		}
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   "Shinpanda Local TV Display",
			Organization: []string{"Shinpanda"},
		},
		NotBefore:             now.Add(-24 * time.Hour),
		NotAfter:              now.Add(365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{"localhost"},
		IPAddresses:           ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("create display TLS certificate: %w", err)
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

// Start opens the TLS 1.3 display server on addr (e.g. ":41908" or "127.0.0.1:0").
func (d *DisplayLANServer) Start(sessionID, addr string, device core.DeviceID, priv ed25519.PrivateKey) (string, error) {
	if strings.TrimSpace(addr) == "" {
		addr = fmt.Sprintf(":%d", DefaultDisplayPort)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.server != nil {
		d.sessionID = sessionID
		return d.listenAddr, nil
	}
	if device == "" || len(priv) != ed25519.PrivateKeySize {
		return "", errors.New("invalid station identity for display TLS server")
	}
	cert, err := newBrowserDisplayCertificate()
	if err != nil {
		return "", err
	}
	tlsCfg := &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{cert},
	}
	rawLn, err := net.Listen("tcp", addr)
	if err != nil {
		return "", fmt.Errorf("listen LAN display server on %s: %w", addr, err)
	}
	tlsLn := tls.NewListener(rawLn, tlsCfg)

	mux := http.NewServeMux()
	serveAsset := func(name, contentType string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			data, err := fs.ReadFile(d.assetsFS, name)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", contentType)
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self'; object-src 'none'; frame-ancestors 'none'")
			_, _ = w.Write(data)
		}
	}
	// Exact root match ONLY (`/{$}`) so unknown API routes like /api/sessions
	// return HTTP 404 (allowing display.jsx to cleanly detect remote LAN pairing mode).
	mux.HandleFunc("GET /{$}", serveAsset("display.html", "text/html; charset=utf-8"))
	mux.HandleFunc("GET /display", serveAsset("display.html", "text/html; charset=utf-8"))
	mux.HandleFunc("GET /display.js", serveAsset("display.js", "application/javascript; charset=utf-8"))
	mux.HandleFunc("GET /display.css", serveAsset("display.css", "text/css; charset=utf-8"))
	mux.HandleFunc("GET /referee.png", serveAsset("referee.png", "image/png"))

	mux.HandleFunc("POST /api/display-pair/register", func(w http.ResponseWriter, r *http.Request) {
		code, token, exp, err := d.registry.RegisterPendingBrowser()
		if err != nil {
			writeSyncError(w, http.StatusTooManyRequests, err.Error())
			return
		}
		writeSyncJSON(w, http.StatusOK, map[string]any{
			"code":      code,
			"token":     token,
			"expiresAt": exp,
		})
	})

	mux.HandleFunc("POST /api/display-pair/poll", func(w http.ResponseWriter, r *http.Request) {
		token := extractBearer(r)
		status, code, assignment := d.registry.PollBrowserToken(token)
		writeSyncJSON(w, http.StatusOK, map[string]any{
			"status":     status,
			"code":       code,
			"assignment": assignment,
		})
	})

	// Strictly bearer-authenticated public display projection — ignores ALL query overrides!
	mux.HandleFunc("GET /api/display-feed", func(w http.ResponseWriter, r *http.Request) {
		token := extractBearer(r)
		assignment, ok := d.registry.AuthorizeBrowserToken(token)
		if !ok {
			writeSyncError(w, http.StatusUnauthorized, "display not authorized")
			return
		}
		d.mu.Lock()
		activeSession := d.sessionID
		d.mu.Unlock()
		if activeSession != "" && assignment.SessionID != activeSession {
			writeSyncError(w, http.StatusUnauthorized, "display not authorized for active tournament")
			return
		}
		proj, err := d.projectFn(assignment)
		if err != nil {
			writeSyncError(w, http.StatusServiceUnavailable, "display feed unavailable")
			return
		}
		writeSyncJSON(w, http.StatusOK, proj)
	})

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	d.server = srv
	d.listener = tlsLn
	d.listenAddr = rawLn.Addr().String()
	d.sessionID = sessionID
	go func() { _ = srv.Serve(tlsLn) }()
	return d.listenAddr, nil
}

// Stop shuts down the opt-in TLS LAN display server cleanly.
func (d *DisplayLANServer) Stop() error {
	d.mu.Lock()
	srv := d.server
	d.server = nil
	d.listener = nil
	d.listenAddr = ""
	d.sessionID = ""
	d.mu.Unlock()
	if srv == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return srv.Shutdown(ctx)
}

// Status reports whether the opt-in TLS display server is running and its address.
func (d *DisplayLANServer) Status() (running bool, addr, sessionID string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.server != nil, d.listenAddr, d.sessionID
}

func extractBearer(r *http.Request) string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) < 8 || !strings.EqualFold(auth[:7], "Bearer ") {
		return ""
	}
	return strings.TrimSpace(auth[7:])
}
