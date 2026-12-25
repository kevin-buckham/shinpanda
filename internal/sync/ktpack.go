// Package sync implements authenticated multi-court synchronization over
// signed USB packs (.ktpack), one-time invite bundles (.shinpanda-enroll),
// mutual-TLS LAN hub-and-spoke sync, and mDNS local discovery.
package sync

import (
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/store"
)

// Resource caps for .ktpack parsing and decompression.
const (
	PackVersion        = 2
	MaxPackFileBytes   = 16 << 20 // 16 MiB
	MaxPackRawBytes    = 32 << 20 // 32 MiB decompressed JSON
	MaxPackEvents      = 100000
	MaxEventPayloadLen = 256 << 10
)

// PackHeader contains the signed envelope metadata of a .ktpack v2 file.
// Keys are NOT stored in an unsigned trust block—they travel exclusively as
// Main-signed enrollment events chained to BootstrapMain/BootstrapPub.
type PackHeader struct {
	Version            int            `json:"version"`
	ReducerVersion     int            `json:"reducer_version"`
	TournamentID       core.EntityID  `json:"tournament_id"`
	TournamentName     string         `json:"tournament_name"`
	BootstrapMain      core.DeviceID  `json:"bootstrap_main"`
	BootstrapPub       []byte         `json:"bootstrap_pub"`
	SenderDevice       core.DeviceID  `json:"sender_device"`
	SenderName         string         `json:"sender_name,omitempty"`
	CreatedAt          int64          `json:"created_at"`
	EventCount         int            `json:"event_count"`
	SyncState          core.SyncState `json:"sync_state"`
	CompressedSHA256   string         `json:"compressed_sha256"`
	UncompressedSHA256 string         `json:"uncompressed_sha256"`
}

// Pack is a self-contained, fully signed gossip-carrier .ktpack v2 envelope.
type Pack struct {
	Header      PackHeader `json:"header"`
	PayloadGzip []byte     `json:"payload_gzip"`
	Signature   []byte     `json:"signature"`
}

// PackImportResult summarizes what a verified .ktpack import changed locally.
type PackImportResult struct {
	Header        PackHeader         `json:"header"`
	Report        store.ImportReport `json:"report"`
	ForkedDevices []core.DeviceID    `json:"forked_devices,omitempty"`
	Summary       string             `json:"summary"`
}

func (h PackHeader) signingBytes() ([]byte, error) {
	body, err := json.Marshal(h)
	if err != nil {
		return nil, err
	}
	return append([]byte("shinpanda-ktpack-v2\n"), body...), nil
}

// ExportPack exports all verified accepted events in st as a signed .ktpack v2
// envelope (full gossip carrier). Display stations are rejected by callers.
func ExportPack(st *store.Store, senderDevice core.DeviceID, senderPriv ed25519.PrivateKey, senderName string) ([]byte, PackHeader, error) {
	if st == nil || senderDevice == "" || len(senderPriv) != ed25519.PrivateKeySize {
		return nil, PackHeader{}, errors.New("invalid pack export parameters")
	}
	bootstrap, keys, err := st.PublicTrust()
	if err != nil {
		return nil, PackHeader{}, fmt.Errorf("read trust for pack export: %w", err)
	}
	bootstrapPub := keys[bootstrap]
	if bootstrap == "" || len(bootstrapPub) != ed25519.PublicKeySize {
		return nil, PackHeader{}, errors.New("session bootstrap trust is not initialized")
	}
	senderPub := senderPriv.Public().(ed25519.PublicKey)
	if !bytes.Equal(keys[senderDevice], senderPub) {
		return nil, PackHeader{}, errors.New("sender signing key does not match enrolled trust")
	}

	log, _, err := st.RestoreLog(nil)
	if err != nil {
		return nil, PackHeader{}, fmt.Errorf("load log for pack export: %w", err)
	}
	state := core.FoldTournament(log, bootstrap)
	if !state.Tournament.ID.Valid() {
		return nil, PackHeader{}, errors.New("cannot export pack before tournament is created")
	}
	if dev, ok := state.Devices[senderDevice]; ok && dev.Role == core.RoleDisplay {
		return nil, PackHeader{}, errors.New("display stations cannot export tournament packs")
	}

	events := log.Ordered()
	if len(events) > MaxPackEvents {
		return nil, PackHeader{}, fmt.Errorf("event count %d exceeds pack limit %d", len(events), MaxPackEvents)
	}
	rawEvents, err := json.Marshal(events)
	if err != nil {
		return nil, PackHeader{}, fmt.Errorf("encode pack events: %w", err)
	}
	if len(rawEvents) > MaxPackRawBytes {
		return nil, PackHeader{}, fmt.Errorf("event payload %d bytes exceeds limit", len(rawEvents))
	}
	rawSum := sha256.Sum256(rawEvents)

	var gzBuf bytes.Buffer
	gz, err := gzip.NewWriterLevel(&gzBuf, gzip.BestSpeed)
	if err != nil {
		return nil, PackHeader{}, err
	}
	if _, err := gz.Write(rawEvents); err != nil {
		_ = gz.Close()
		return nil, PackHeader{}, err
	}
	if err := gz.Close(); err != nil {
		return nil, PackHeader{}, err
	}
	compBytes := gzBuf.Bytes()
	compSum := sha256.Sum256(compBytes)

	header := PackHeader{
		Version:            PackVersion,
		ReducerVersion:     core.ReducerVersion,
		TournamentID:       state.Tournament.ID,
		TournamentName:     state.Tournament.Name,
		BootstrapMain:      bootstrap,
		BootstrapPub:       append([]byte(nil), bootstrapPub...),
		SenderDevice:       senderDevice,
		SenderName:         senderName,
		CreatedAt:          time.Now().UnixMilli(),
		EventCount:         len(events),
		SyncState:          log.SyncState(),
		CompressedSHA256:   hex.EncodeToString(compSum[:]),
		UncompressedSHA256: hex.EncodeToString(rawSum[:]),
	}
	msg, err := header.signingBytes()
	if err != nil {
		return nil, PackHeader{}, err
	}
	pack := Pack{
		Header:      header,
		PayloadGzip: compBytes,
		Signature:   ed25519.Sign(senderPriv, msg),
	}
	out, err := json.Marshal(pack)
	if err != nil {
		return nil, PackHeader{}, fmt.Errorf("encode pack envelope: %w", err)
	}
	if len(out) > MaxPackFileBytes {
		return nil, PackHeader{}, fmt.Errorf("pack size %d exceeds maximum %d bytes", len(out), MaxPackFileBytes)
	}
	return out, header, nil
}

// DecodePack strictly validates bounds, JSON structure, hashes, and reducer
// version on a .ktpack v2 envelope, without checking trust yet.
func DecodePack(raw []byte) (Pack, []core.Event, error) {
	if len(raw) == 0 {
		return Pack{}, nil, errors.New("update pack is empty")
	}
	if len(raw) > MaxPackFileBytes {
		return Pack{}, nil, fmt.Errorf("update pack exceeds maximum size of %d MiB", MaxPackFileBytes>>20)
	}
	var pack Pack
	if err := strictJSONUnmarshal(raw, &pack); err != nil {
		return Pack{}, nil, fmt.Errorf("invalid update pack format: %w", err)
	}
	h := pack.Header
	if h.Version != PackVersion {
		return Pack{}, nil, fmt.Errorf("unsupported update pack version %d (this Shinpanda expects version %d)", h.Version, PackVersion)
	}
	if h.ReducerVersion != core.ReducerVersion {
		return Pack{}, nil, fmt.Errorf("this update pack was created by a different Shinpanda version (reducer v%d vs local v%d) — update both laptops before syncing", h.ReducerVersion, core.ReducerVersion)
	}
	if !h.TournamentID.Valid() || h.BootstrapMain == "" || len(h.BootstrapPub) != ed25519.PublicKeySize || h.SenderDevice == "" {
		return Pack{}, nil, errors.New("update pack header is missing required tournament or sender identity")
	}
	if len(pack.Signature) != ed25519.SignatureSize {
		return Pack{}, nil, errors.New("update pack signature is missing or malformed")
	}
	if h.EventCount < 0 || h.EventCount > MaxPackEvents {
		return Pack{}, nil, fmt.Errorf("update pack event count %d exceeds limit %d", h.EventCount, MaxPackEvents)
	}

	compSum := sha256.Sum256(pack.PayloadGzip)
	if hex.EncodeToString(compSum[:]) != h.CompressedSHA256 {
		return Pack{}, nil, errors.New("update pack payload checksum mismatch (file may be corrupted or tampered)")
	}

	gz, err := gzip.NewReader(bytes.NewReader(pack.PayloadGzip))
	if err != nil {
		return Pack{}, nil, fmt.Errorf("corrupted compressed update pack: %w", err)
	}
	defer func() { _ = gz.Close() }()

	// Stream decompression + SHA-256 verification + bounded event decoding in one pass
	// without buffering the entire uncompressed JSON document in memory!
	rawHash := sha256.New()
	lr := &io.LimitedReader{R: io.TeeReader(gz, rawHash), N: MaxPackRawBytes + 1}
	events, err := decodeBoundedEventStream(lr, h.EventCount)
	if err != nil {
		return Pack{}, nil, fmt.Errorf("invalid event list in update pack: %w", err)
	}
	// Drain any trailing whitespace up to cap to verify exact UncompressedSHA256 & zip-bomb cap.
	if _, err := io.Copy(io.Discard, lr); err != nil {
		return Pack{}, nil, fmt.Errorf("read update pack stream: %w", err)
	}
	if lr.N <= 0 {
		return Pack{}, nil, errors.New("decompressed update pack exceeds safety limit")
	}
	if hex.EncodeToString(rawHash.Sum(nil)) != h.UncompressedSHA256 {
		return Pack{}, nil, errors.New("update pack inner digest mismatch (file may be corrupted or tampered)")
	}
	return pack, events, nil
}

func decodeBoundedEventStream(r io.Reader, expectedCount int) ([]core.Event, error) {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '[' {
		return nil, errors.New("expected JSON array of events")
	}
	events := make([]core.Event, 0, min(expectedCount, 1024))
	for dec.More() {
		if len(events) >= MaxPackEvents || len(events) >= expectedCount {
			return nil, fmt.Errorf("event list exceeds declared or maximum count (%d)", expectedCount)
		}
		var e core.Event
		if err := dec.Decode(&e); err != nil {
			return nil, err
		}
		if len(e.Payload) > MaxEventPayloadLen {
			return nil, fmt.Errorf("event %d payload exceeds safety limit", len(events))
		}
		events = append(events, e)
	}
	if _, err := dec.Token(); err != nil { // closing ']'
		return nil, err
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return nil, errors.New("unexpected trailing data after event array")
	}
	if len(events) != expectedCount {
		return nil, fmt.Errorf("update pack header says %d events, but payload contains %d", expectedCount, len(events))
	}
	return events, nil
}

// VerifyAndImportPack verifies a .ktpack strictly against persisted trust in st,
// checks TournamentID and sender signature, detects forks, and imports atomically.
func VerifyAndImportPack(st *store.Store, raw []byte) (PackImportResult, error) {
	pack, events, err := DecodePack(raw)
	if err != nil {
		return PackImportResult{}, err
	}
	bootstrap, keys, err := st.PublicTrust()
	if err != nil {
		return PackImportResult{}, fmt.Errorf("read local trust: %w", err)
	}
	if bootstrap == "" || len(keys[bootstrap]) != ed25519.PublicKeySize {
		return PackImportResult{}, errors.New("local session has no bootstrap trust")
	}
	if pack.Header.BootstrapMain != bootstrap || !bytes.Equal(pack.Header.BootstrapPub, keys[bootstrap]) {
		return PackImportResult{}, errors.New("this update pack belongs to a different tournament or has a modified head-table key")
	}

	localLog, _, err := st.RestoreLog(nil)
	if err != nil {
		return PackImportResult{}, fmt.Errorf("load local log: %w", err)
	}
	localState := core.FoldTournament(localLog, bootstrap)
	if localState.Tournament.ID.Valid() && localState.Tournament.ID != pack.Header.TournamentID {
		return PackImportResult{}, fmt.Errorf("this update pack is for %q, not the open tournament", pack.Header.TournamentName)
	}

	// Verify pack signature strictly against a replay-authorized, active,
	// non-revoked, non-display station key chained from persisted bootstrap trust!
	senderPub, senderErr := resolveAuthorizedPackSender(bootstrap, keys, localLog.Ordered(), events, pack.Header.SenderDevice)
	if senderErr != nil {
		return PackImportResult{}, senderErr
	}
	msg, err := pack.Header.signingBytes()
	if err != nil {
		return PackImportResult{}, err
	}
	if !ed25519.Verify(senderPub, msg, pack.Signature) {
		return PackImportResult{}, errors.New("update pack signature check failed — refusing tampered file")
	}

	// Detect per-device forks against local accepted history BEFORE importing,
	// and isolate divergent branches by excluding forked devices' events from import!
	forked := core.DetectForks(localLog, pack.Header.SyncState)
	forkSet := map[core.DeviceID]bool{}
	for _, dev := range forked {
		forkSet[dev] = true
		if err := st.RecordFork(store.ForkRecord{
			Device: dev,
			Seq:    pack.Header.SyncState.Vector[dev],
			Reason: "prefix digest mismatch detected while importing update pack from " + string(pack.Header.SenderDevice),
		}); err != nil {
			return PackImportResult{}, fmt.Errorf("persist fork isolation for %s: %w", dev, err)
		}
	}
	importEvents := events
	if len(forkSet) > 0 {
		importEvents = make([]core.Event, 0, len(events))
		for _, e := range events {
			if !forkSet[e.ID.Device] {
				importEvents = append(importEvents, e)
			}
		}
	}

	report, err := st.ImportVerified(importEvents)
	if err != nil {
		return PackImportResult{}, fmt.Errorf("import pack events: %w", err)
	}

	senderLabel := pack.Header.SenderName
	if senderLabel == "" {
		senderLabel = string(pack.Header.SenderDevice)
	}
	summary := fmt.Sprintf("%s: %d new events", senderLabel, report.Inserted)
	if report.NewResults > 0 {
		summary += fmt.Sprintf(" (%d new results)", report.NewResults)
	}
	if len(forked) > 0 || len(report.Forks) > 0 {
		summary += " — WARNING: log fork detected, review immediately"
	}
	return PackImportResult{
		Header:        pack.Header,
		Report:        report,
		ForkedDevices: forked,
		Summary:       summary,
	}, nil
}

// resolveAuthorizedPackSender performs a pure in-memory fixed-point replay
// anchored ONLY in persisted bootstrap/trust state, verifying that sender is
// an active, non-revoked, non-display station authorized by canonical replay.
func resolveAuthorizedPackSender(bootstrap core.DeviceID, persisted core.KeyRing, localEvents, incoming []core.Event, sender core.DeviceID) (ed25519.PublicKey, error) {
	simKeys := make(core.KeyRing, len(persisted))
	for d, k := range persisted {
		simKeys[d] = append([]byte(nil), k...)
	}
	all := make([]core.Event, 0, len(localEvents)+len(incoming))
	all = append(all, localEvents...)
	all = append(all, incoming...)

	var finalState core.TournamentState
	var inviteCandidates core.KeyRing
	for range 16 {
		log := core.NewLog(simKeys)
		for _, e := range all {
			if e.ID.Valid() && e.HLC.ValidForImport() {
				_, _ = log.Add(e)
			}
		}
		finalState = core.FoldTournament(log, bootstrap)
		discovered := core.DiscoverEnrolledKeys(log, bootstrap)
		inviteCandidates = core.DiscoverInviteClaimCandidates(log, bootstrap, incoming)
		for dev, pub := range inviteCandidates {
			if _, exists := discovered[dev]; !exists {
				discovered[dev] = pub
			}
		}
		grew := false
		for dev, pub := range discovered {
			if _, ok := simKeys[dev]; !ok {
				simKeys[dev] = pub
				grew = true
			}
		}
		if !grew {
			break
		}
	}
	enr, ok := finalState.Devices[sender]
	if ok && (enr.Revoked || enr.Role == core.RoleDisplay) {
		return nil, fmt.Errorf("update pack sender %q is revoked or display-only", sender)
	}
	if sender == bootstrap {
		if pub := persisted[bootstrap]; len(pub) == ed25519.PublicKeySize {
			return pub, nil
		}
	}
	if finalState.Tournament.ProtocolVersion >= 2 {
		if ok && len(enr.PublicKey) == ed25519.PublicKeySize {
			return enr.PublicKey, nil
		}
		// Allow a competing USB invite claimant carrying a cryptographically valid
		// DeviceInviteClaimed proof against a Main-issued invite so BOTH competing
		// packs import deterministically in any order and surface in ReviewInbox!
		if pub, isClaimant := inviteCandidates[sender]; isClaimant && len(pub) == ed25519.PublicKeySize {
			return pub, nil
		}
		return nil, fmt.Errorf("update pack sender %q is not authorized by this tournament's head table", sender)
	}
	if pub := simKeys[sender]; len(pub) == ed25519.PublicKeySize {
		return pub, nil
	}
	return nil, fmt.Errorf("update pack sender %q is not authorized by this tournament's head table", sender)
}

func strictJSONUnmarshal(data []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return errors.New("unexpected trailing data after JSON payload")
	}
	return nil
}

// WriteFileAtomic writes data to a temporary file, calls Sync() on the file,
// renames it into place, and flushes the parent directory on POSIX so FAT32 /
// exFAT USB sticks are genuinely durable before telling the user it is safe to unplug.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".shinpanda-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(perm); err != nil && runtime.GOOS != "windows" {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	if runtime.GOOS != "windows" {
		d, err := os.Open(dir)
		if err != nil {
			return fmt.Errorf("open directory for sync: %w", err)
		}
		syncErr := d.Sync()
		closeErr := d.Close()
		if syncErr != nil {
			return fmt.Errorf("flush directory metadata: %w", syncErr)
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}
