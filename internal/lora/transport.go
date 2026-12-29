package lora

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"slices"
	"sync"
	"time"

	"github.com/kevin-buckham/shinpanda/internal/core"
)

const (
	// MaxUncompressedEnvelopeBytes protects against gzip bombs over radio.
	MaxUncompressedEnvelopeBytes = 64 * 1024
	// MaxBatchGzipBytes leaves generous headroom inside MaxReassembledBytes (2048 B).
	MaxBatchGzipBytes = 1750
	// HalfDuplexTurnaround gives a Waveshare SX1262 peer time to switch TX -> RX.
	HalfDuplexTurnaround = 50 * time.Millisecond
)

// ErrEventTooLargeForLoRa is returned when a single event cannot fit in a
// bounded 2048-byte compressed LoRa batch and requires LAN or USB .ktpack sync.
var ErrEventTooLargeForLoRa = errors.New("event exceeds 915 MHz LoRa packet cap — sync this batch via LAN or USB .ktpack")

// TransportStatus snapshots live LoRa radio health for SyncOverview and diagnostics.
type TransportStatus struct {
	Running        bool                    `json:"running"`
	Mode           string                  `json:"mode"` // "hub" | "court"
	Port           string                  `json:"port"`
	Firmware       string                  `json:"firmware,omitempty"`
	FreqMHz        float64                 `json:"freqMHz,omitempty"`
	Channel        int                     `json:"channel,omitempty"`
	PowerDBm       int                     `json:"powerDBm,omitempty"`
	SF             int                     `json:"sf,omitempty"`
	BWKHz          int                     `json:"bwKHz,omitempty"`
	RescueMode     bool                    `json:"rescueMode"`
	ConnectedPeers []core.DeviceID         `json:"connectedPeers,omitempty"`
	PeerLastSeen   map[core.DeviceID]int64 `json:"peerLastSeen,omitempty"`
	LastSyncedAt   int64                   `json:"lastSyncedAt,omitempty"`
	TxMessages     int                     `json:"txMessages"`
	RxMessages     int                     `json:"rxMessages"`
	Retries        int                     `json:"retries"`
	LastError      string                  `json:"lastError,omitempty"`
}

// SyncCallbacks connects the LoRa transport to a session's verified SQLite store
// without introducing a package cycle into internal/store or internal/session.
type SyncCallbacks struct {
	LoadLocal func() (LocalSyncSnapshot, error)
	// LookupPeer checks whether peer is an active, non-revoked, non-display,
	// non-forked station and returns its verified Ed25519 public key.
	LookupPeer func(peer core.DeviceID) (ed25519.PublicKey, bool)
	// ImportEvents persists verified events through Store.ImportVerified and
	// triggers post-import hooks (transfer reconciliation, summary refresh).
	ImportEvents func(events []core.Event) (inserted int, err error)
	// ReportFork persists an equal-sequence prefix digest fork detected during sync.
	ReportFork func(dev core.DeviceID, seq uint64, reason string) error
}

// LocalSyncSnapshot is a point-in-time read of local sync identity and log state.
type LocalSyncSnapshot struct {
	TournamentID    core.EntityID
	Self            core.DeviceID
	SelfAllowed     bool
	SelfBlockReason string
	PrivKey         ed25519.PrivateKey
	MainID          core.DeviceID
	MainPub         ed25519.PublicKey
	Vector          core.VersionVector
	Digests         map[core.DeviceID][8]byte // 8-byte prefix of each device's chained SyncState digest
	MissingFor      func(remote core.VersionVector) []core.Event
	Forked          map[core.DeviceID]bool
}

type syncEnvelope struct {
	Kind    string                    `json:"k"` // "push" | "pull" | "delta"
	Have    core.VersionVector        `json:"h,omitempty"`
	Digests map[core.DeviceID][8]byte `json:"g,omitempty"`
	Events  []core.Event              `json:"e,omitempty"`
	More    bool                      `json:"m,omitempty"`
}

type syncAckBody struct {
	Digest  [8]byte                   `json:"d"`
	Have    core.VersionVector        `json:"h,omitempty"`
	Digests map[core.DeviceID][8]byte `json:"g,omitempty"`
	HasMore bool                      `json:"m,omitempty"`
}

// ShortDigests derives compact 8-byte (64-bit) fork-detection prefix digests
// from a Log's hex-encoded SyncState digests.
func ShortDigests(log *core.Log) map[core.DeviceID][8]byte {
	ss := log.SyncState()
	out := make(map[core.DeviceID][8]byte, len(ss.Digests))
	for dev, full := range ss.Digests {
		var short [8]byte
		if len(full) >= 16 {
			if raw, err := hex.DecodeString(full[:16]); err == nil && len(raw) == 8 {
				copy(short[:], raw)
				out[dev] = short
				continue
			}
		}
		sum := sha256.Sum256([]byte(full))
		copy(short[:], sum[:8])
		out[dev] = short
	}
	return out
}

func encodeGzipEnvelope(env syncEnvelope) ([]byte, error) {
	raw, err := json.Marshal(env)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	gz, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := gz.Write(raw); err != nil {
		_ = gz.Close()
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func decodeGzipEnvelope(compressed []byte) (syncEnvelope, error) {
	gz, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return syncEnvelope{}, err
	}
	defer func() { _ = gz.Close() }()
	raw, err := io.ReadAll(io.LimitReader(gz, MaxUncompressedEnvelopeBytes+1))
	if err != nil {
		return syncEnvelope{}, err
	}
	if len(raw) > MaxUncompressedEnvelopeBytes {
		return syncEnvelope{}, errors.New("decompressed LoRa sync envelope exceeded safety cap")
	}
	var env syncEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return syncEnvelope{}, err
	}
	return env, nil
}

func eventPriority(t core.EventType) Priority {
	switch t {
	case core.MainChanged, core.BackupMainDesignated, core.CourtDeviceChanged,
		core.DeviceEnrolled, core.DeviceInviteClaimed,
		core.OwnershipTransferRequested, core.OwnershipTransferAcked, core.OwnershipForced:
		return PriorityAuthority
	case core.MatchEnded, core.HanteiDecided, core.Fusen, core.Kiken,
		core.ResultCorrected, core.ResultVoided, core.ResultAdopted, core.PaperVerified:
		return PriorityResult
	case core.PointAwarded, core.HansokuGiven, core.EnchoStarted, core.ScorecardCorrected:
		return PriorityLiveMarks
	default:
		return PriorityStructure
	}
}

// PackDeltaBatch selects a priority-ordered, per-device-contiguous batch of
// events fitting within MaxBatchGzipBytes. In rescueMode, trailing pure live-mark
// streams without a following confirmed result/authority event are deferred.
// Returns ErrEventTooLargeForLoRa if a required contiguous event exceeds the
// 2048-byte compressed LoRa cap (never silently skips past a sequence gap).
func PackDeltaBatch(kind string, have core.VersionVector, digests map[core.DeviceID][8]byte, missing []core.Event, forked map[core.DeviceID]bool, rescueMode bool) (packed []byte, count int, more bool, err error) {
	byDev := map[core.DeviceID][]core.Event{}
	for _, ev := range missing {
		if forked[ev.ID.Device] {
			continue
		}
		byDev[ev.ID.Device] = append(byDev[ev.ID.Device], ev)
	}
	for dev := range byDev {
		slices.SortFunc(byDev[dev], func(a, b core.Event) int {
			if a.ID.Seq < b.ID.Seq {
				return -1
			}
			if a.ID.Seq > b.ID.Seq {
				return 1
			}
			return 0
		})
	}

	devBestPrio := func(evs []core.Event) Priority {
		best := PriorityHeartbeat
		for _, e := range evs {
			if p := eventPriority(e.Type); p < best {
				best = p
			}
		}
		return best
	}

	var chosen []core.Event
	var lastEncoded []byte
	for {
		var pickDev core.DeviceID
		bestPrio := PriorityHeartbeat + 1
		for dev, evs := range byDev {
			if len(evs) == 0 {
				continue
			}
			p := devBestPrio(evs)
			if rescueMode && p >= PriorityLiveMarks {
				continue
			}
			if p < bestPrio || (p == bestPrio && dev < pickDev) {
				bestPrio = p
				pickDev = dev
			}
		}
		if pickDev == "" {
			break
		}
		cand := byDev[pickDev][0]
		tryChosen := append(chosen, cand)
		enc, eerr := encodeGzipEnvelope(syncEnvelope{Kind: kind, Have: have, Digests: digests, Events: tryChosen})
		if eerr != nil {
			return nil, 0, false, eerr
		}
		if len(enc) > MaxBatchGzipBytes {
			if len(chosen) == 0 {
				if len(enc) <= MaxReassembledBytes {
					chosen = tryChosen
					lastEncoded = enc
					byDev[pickDev] = byDev[pickDev][1:]
				} else {
					// Never skip past a sequence gap — fail loudly so organizer uses LAN/USB.
					return nil, 0, false, fmt.Errorf("%w (%s #%d, %d B gzipped)", ErrEventTooLargeForLoRa, cand.ID.Device, cand.ID.Seq, len(enc))
				}
			}
			break
		}
		chosen = tryChosen
		lastEncoded = enc
		byDev[pickDev] = byDev[pickDev][1:]
	}

	for _, evs := range byDev {
		if len(evs) == 0 {
			continue
		}
		if rescueMode && devBestPrio(evs) >= PriorityLiveMarks {
			continue
		}
		more = true
		break
	}

	if lastEncoded == nil {
		enc, eerr := encodeGzipEnvelope(syncEnvelope{Kind: kind, Have: have, Digests: digests, More: more})
		if eerr != nil {
			return nil, 0, false, eerr
		}
		return enc, 0, more, nil
	}
	if more {
		if enc, eerr := encodeGzipEnvelope(syncEnvelope{Kind: kind, Have: have, Digests: digests, Events: chosen, More: true}); eerr == nil && len(enc) <= MaxReassembledBytes {
			lastEncoded = enc
		}
	}
	return lastEncoded, len(chosen), more, nil
}

// RadioTransport manages an active LoRa radio hub (Head Table) or court link.
type RadioTransport struct {
	mu             sync.Mutex
	running        bool
	mode           string
	portPath       string
	sp             SerialPort
	closePortOnce  sync.Once
	dongle         DongleStatus
	cb             SyncCallbacks
	cancel         context.CancelFunc
	done           chan struct{}
	poke           chan struct{}
	rescueMode     bool
	connectedPeers map[core.DeviceID]int64
	lastSyncedAt   int64
	txMessages     int
	rxMessages     int
	retries        int
	lastError      string
}

// StartHub runs the reactive Head Table LoRa sync hub over sp.
func StartHub(portPath string, sp SerialPort, dongle DongleStatus, cb SyncCallbacks) *RadioTransport {
	ctx, cancel := context.WithCancel(context.Background())
	rt := &RadioTransport{
		running:        true,
		mode:           "hub",
		portPath:       portPath,
		sp:             sp,
		dongle:         dongle,
		cb:             cb,
		cancel:         cancel,
		done:           make(chan struct{}),
		poke:           make(chan struct{}, 1),
		connectedPeers: map[core.DeviceID]int64{},
	}
	go rt.runHub(ctx)
	return rt
}

// StartCourtLink runs the active Court LoRa sync client against Head Table over sp.
func StartCourtLink(portPath string, sp SerialPort, dongle DongleStatus, cb SyncCallbacks) *RadioTransport {
	ctx, cancel := context.WithCancel(context.Background())
	rt := &RadioTransport{
		running:        true,
		mode:           "court",
		portPath:       portPath,
		sp:             sp,
		dongle:         dongle,
		cb:             cb,
		cancel:         cancel,
		done:           make(chan struct{}),
		poke:           make(chan struct{}, 1),
		connectedPeers: map[core.DeviceID]int64{},
	}
	go rt.runCourt(ctx)
	return rt
}

// TriggerSync nudges the court client to sync immediately after a local write.
func (rt *RadioTransport) TriggerSync() {
	if rt == nil {
		return
	}
	select {
	case rt.poke <- struct{}{}:
	default:
	}
}

// Stop cancels the radio loop, closes the serial port immediately to unblock any
// stalled I/O, and waits for the worker goroutine to exit cleanly.
func (rt *RadioTransport) Stop() error {
	if rt == nil {
		return nil
	}
	rt.cancel()
	var closeErr error
	rt.closePortOnce.Do(func() {
		closeErr = rt.sp.Close()
	})
	<-rt.done
	return closeErr
}

// Status returns a thread-safe snapshot of live LoRa radio health.
func (rt *RadioTransport) Status() TransportStatus {
	if rt == nil {
		return TransportStatus{}
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	peers := make([]core.DeviceID, 0, len(rt.connectedPeers))
	peerSeen := make(map[core.DeviceID]int64, len(rt.connectedPeers))
	for id, ts := range rt.connectedPeers {
		peers = append(peers, id)
		peerSeen[id] = ts
	}
	slices.Sort(peers)
	return TransportStatus{
		Running:        rt.running,
		Mode:           rt.mode,
		Port:           rt.portPath,
		Firmware:       rt.dongle.Firmware,
		FreqMHz:        rt.dongle.FreqMHz,
		Channel:        rt.dongle.TXCh,
		PowerDBm:       rt.dongle.PowerDBm,
		SF:             rt.dongle.SF,
		BWKHz:          rt.dongle.BWKHz,
		RescueMode:     rt.rescueMode,
		ConnectedPeers: peers,
		PeerLastSeen:   peerSeen,
		LastSyncedAt:   rt.lastSyncedAt,
		TxMessages:     rt.txMessages,
		RxMessages:     rt.rxMessages,
		Retries:        rt.retries,
		LastError:      rt.lastError,
	}
}

type hubPeer struct {
	devID     core.DeviceID
	sess      *LinkSession
	reasm     *Reassembler
	lastAck   map[uint32][]byte
	lastOrder []uint32
	pullSeq   uint32
}

func (p *hubPeer) rememberAck(msgID uint32, ackPayload []byte) {
	if p.lastAck == nil {
		p.lastAck = map[uint32][]byte{}
	}
	if _, ok := p.lastAck[msgID]; !ok {
		if len(p.lastOrder) >= 16 {
			delete(p.lastAck, p.lastOrder[0])
			p.lastOrder = p.lastOrder[1:]
		}
		p.lastOrder = append(p.lastOrder, msgID)
	}
	p.lastAck[msgID] = append([]byte(nil), ackPayload...)
}

func (rt *RadioTransport) checkEqualSeqForks(localVec core.VersionVector, localDig map[core.DeviceID][8]byte, remoteVec core.VersionVector, remoteDig map[core.DeviceID][8]byte, peer core.DeviceID) (map[core.DeviceID]bool, error) {
	var found map[core.DeviceID]bool
	for dev, rSeq := range remoteVec {
		if rSeq == 0 || localVec[dev] != rSeq {
			continue
		}
		ld, okL := localDig[dev]
		rd, okR := remoteDig[dev]
		if okL && okR && ld != rd {
			if found == nil {
				found = map[core.DeviceID]bool{}
			}
			found[dev] = true
			if rt.cb.ReportFork != nil {
				if err := rt.cb.ReportFork(dev, rSeq, "equal-sequence prefix digest mismatch over LoRa sync with "+string(peer)); err != nil {
					return found, fmt.Errorf("persist fork isolation for %s: %w", dev, err)
				}
			}
		}
	}
	return found, nil
}

func (rt *RadioTransport) runHub(ctx context.Context) {
	defer func() {
		rt.mu.Lock()
		rt.running = false
		rt.mu.Unlock()
		close(rt.done)
	}()
	wr := NewWireReader(rt.sp)
	peersBySID := map[[4]byte]*hubPeer{}
	peersByDev := map[core.DeviceID]*hubPeer{}
	// Pending handshakes NEVER evict an active authenticated session or refresh
	// PeerLastSeen until the peer proves key possession with a valid AEAD frame!
	pendingBySID := map[[4]byte]*hubPeer{}
	var pendingOrder [][4]byte

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		pkt, err := wr.ReadPacket(350 * time.Millisecond)
		if err != nil {
			if isTimeoutErr(err) {
				continue
			}
			rt.setError(fmt.Sprintf("LoRa radio disconnected: %v", err))
			return
		}
		if len(pkt) == 0 {
			continue
		}

		switch pkt[0] {
		case WireTagHello:
			cHello, err := UnmarshalHello(pkt)
			if err != nil {
				continue
			}
			snap, err := rt.cb.LoadLocal()
			if err != nil || !snap.SelfAllowed || snap.MainID != snap.Self {
				continue
			}
			if cHello.TournamentID != snap.TournamentID || cHello.Recipient != snap.Self {
				continue
			}
			peerPub, allowed := rt.cb.LookupPeer(cHello.Sender)
			if !allowed || len(peerPub) != ed25519.PublicKeySize {
				continue
			}
			mEph, mHello, err := NewHandshake(snap.TournamentID, snap.Self, cHello.Sender, snap.PrivKey)
			if err != nil {
				continue
			}
			sess, err := EstablishSession(snap.TournamentID, snap.Self, cHello.Sender, true, mEph, mHello, cHello, peerPub)
			if err != nil {
				continue
			}
			if len(pendingOrder) >= 16 {
				delete(pendingBySID, pendingOrder[0])
				pendingOrder = pendingOrder[1:]
			}
			sid := sess.SessionID()
			pendingBySID[sid] = &hubPeer{
				devID: cHello.Sender,
				sess:  sess,
				reasm: NewReassembler(),
			}
			pendingOrder = append(pendingOrder, sid)

			wireHello, err := MarshalHello(mHello)
			if err != nil {
				continue
			}
			time.Sleep(HalfDuplexTurnaround)
			if err := WriteWirePacket(rt.sp, wireHello); err != nil {
				rt.setError(fmt.Sprintf("LoRa write failed: %v", err))
				return
			}

		case WireTagSealed:
			sf, err := UnmarshalSealedFrame(pkt)
			if err != nil {
				continue
			}
			hp := peersBySID[sf.SessionID]
			fromPending := false
			if hp == nil {
				hp = pendingBySID[sf.SessionID]
				fromPending = hp != nil
			}
			if hp == nil {
				continue
			}
			// Re-verify hub authority and peer authorization on EVERY frame!
			preSnap, err := rt.cb.LoadLocal()
			if err != nil || !preSnap.SelfAllowed || preSnap.MainID != preSnap.Self {
				rt.setError("Head Table authority changed — stop or restart LoRa radio")
				continue
			}
			if _, allowed := rt.cb.LookupPeer(hp.devID); !allowed {
				delete(peersBySID, sf.SessionID)
				delete(pendingBySID, sf.SessionID)
				if peersByDev[hp.devID] == hp {
					delete(peersByDev, hp.devID)
				}
				rt.mu.Lock()
				delete(rt.connectedPeers, hp.devID)
				rt.mu.Unlock()
				continue
			}
			plain, outcome, err := hp.sess.Open(sf)
			if err != nil {
				continue
			}
			// Promote pending handshake to active ONLY after valid AEAD proof of key possession!
			if fromPending {
				delete(pendingBySID, sf.SessionID)
				if old := peersByDev[hp.devID]; old != nil {
					delete(peersBySID, old.sess.SessionID())
				}
				peersBySID[sf.SessionID] = hp
				peersByDev[hp.devID] = hp
			}

			if outcome == ReplayDuplicate {
				time.Sleep(HalfDuplexTurnaround)
				if cached, ok := hp.lastAck[sf.MsgID]; ok {
					rt.writeAck(hp.sess, FrameDurableACK, sf.MsgID, cached)
				} else {
					rt.writeAck(hp.sess, FrameTransportACK, sf.MsgID, u32Bytes(uint32(sf.FragIdx)))
				}
				continue
			}
			if outcome != ReplayAccept {
				continue
			}

			full, done, err := hp.reasm.Add(sf.MsgID, sf.FragIdx, sf.FragCount, plain)
			if err != nil {
				continue
			}
			if !done {
				time.Sleep(25 * time.Millisecond)
				rt.writeAck(hp.sess, FrameTransportACK, sf.MsgID, u32Bytes(uint32(sf.FragIdx)))
				continue
			}

			env, err := decodeGzipEnvelope(full)
			if err != nil {
				continue
			}
			// Detect equal-sequence forks via 64-bit prefix digests before importing.
			forkedNow, forkErr := rt.checkEqualSeqForks(preSnap.Vector, preSnap.Digests, env.Have, env.Digests, hp.devID)
			if forkErr != nil {
				rt.setError(forkErr.Error())
				continue
			}
			if len(forkedNow) > 0 {
				rt.mu.Lock()
				for fdev := range forkedNow {
					delete(rt.connectedPeers, fdev)
				}
				rt.mu.Unlock()
			}
			if len(env.Events) > 0 {
				filtered := env.Events
				if len(forkedNow) > 0 {
					filtered = make([]core.Event, 0, len(env.Events))
					for _, e := range env.Events {
						if !forkedNow[e.ID.Device] {
							filtered = append(filtered, e)
						}
					}
				}
				if len(filtered) > 0 {
					if _, err := rt.cb.ImportEvents(filtered); err != nil {
						rt.setError(fmt.Sprintf("LoRa import failed: %v", err))
						continue
					}
				}
			}

			// Reload canonical snapshot and RE-VERIFY hub authority + peer authorization
			// BEFORE sending any ACK or private tournament delta (a fork or revocation
			// introduced by this very exchange must immediately cut off the peer!).
			snap, err := rt.cb.LoadLocal()
			if err != nil {
				continue
			}
			if !snap.SelfAllowed || snap.MainID != snap.Self {
				rt.setError("Head Table authority changed — stop or restart LoRa radio")
				continue
			}
			if forkedNow[hp.devID] || snap.Forked[hp.devID] {
				delete(peersBySID, sf.SessionID)
				if peersByDev[hp.devID] == hp {
					delete(peersByDev, hp.devID)
				}
				rt.mu.Lock()
				delete(rt.connectedPeers, hp.devID)
				rt.mu.Unlock()
				continue
			}
			if _, stillAllowed := rt.cb.LookupPeer(hp.devID); !stillAllowed {
				delete(peersBySID, sf.SessionID)
				if peersByDev[hp.devID] == hp {
					delete(peersByDev, hp.devID)
				}
				rt.mu.Lock()
				delete(rt.connectedPeers, hp.devID)
				rt.mu.Unlock()
				continue
			}

			rt.mu.Lock()
			rt.rxMessages++
			nowMs := time.Now().UnixMilli()
			rt.lastSyncedAt = nowMs
			rt.connectedPeers[hp.devID] = nowMs
			rt.lastError = ""
			rt.mu.Unlock()

			switch env.Kind {
			case "push":
				missing := snap.MissingFor(env.Have)
				hasMore := hasEligibleMissing(missing, snap.Forked)
				var ack syncAckBody
				sum := sha256.Sum256(full)
				copy(ack.Digest[:], sum[:8])
				ack.Have = snap.Vector
				ack.Digests = snap.Digests
				ack.HasMore = hasMore
				ackBytes, err := encodeAckBody(ack)
				if err != nil {
					continue
				}
				hp.rememberAck(sf.MsgID, ackBytes)
				time.Sleep(HalfDuplexTurnaround)
				rt.writeAck(hp.sess, FrameDurableACK, sf.MsgID, ackBytes)

			case "pull":
				missing := snap.MissingFor(env.Have)
				deltaBytes, _, _, err := PackDeltaBatch("delta", snap.Vector, snap.Digests, missing, snap.Forked, false)
				if err != nil {
					rt.setError(err.Error())
					continue
				}
				hp.pullSeq++
				time.Sleep(HalfDuplexTurnaround)
				if err := rt.sendReliableMessage(ctx, wr, hp.sess, hp.pullSeq, deltaBytes, nil); err == nil {
					rt.mu.Lock()
					rt.txMessages++
					rt.mu.Unlock()
				}
			}
		}
	}
}

func (rt *RadioTransport) runCourt(ctx context.Context) {
	defer func() {
		rt.mu.Lock()
		rt.running = false
		rt.mu.Unlock()
		close(rt.done)
	}()
	wr := NewWireReader(rt.sp)

	var sess *LinkSession
	var sessMainID core.DeviceID
	var sessMainPub ed25519.PublicKey
	var lastMainVec core.VersionVector
	var nextMsgID uint32
	consecutiveFails := 0

	ticker := time.NewTicker(4 * time.Second)
	defer ticker.Stop()

	doSyncRound := func() {
		snap, err := rt.cb.LoadLocal()
		if err != nil {
			rt.setError(err.Error())
			return
		}
		// Ongoing local authorization check: stop syncing immediately if revoked,
		// downgraded to display, forked, or promoted to Main!
		if !snap.SelfAllowed {
			sess = nil
			sessMainID = ""
			sessMainPub = nil
			lastMainVec = nil
			rt.mu.Lock()
			clear(rt.connectedPeers)
			rt.lastError = snap.SelfBlockReason
			if rt.lastError == "" {
				rt.lastError = "station is not authorized for private LoRa sync"
			}
			rt.mu.Unlock()
			return
		}
		if !snap.TournamentID.Valid() || snap.MainID == "" || len(snap.MainPub) != ed25519.PublicKeySize || snap.MainID == snap.Self {
			sess = nil
			return
		}
		if snap.Forked[snap.MainID] {
			sess = nil
			rt.setError("Head Table fork detected — verify paper before syncing")
			return
		}

		// If Head Table authority moved (e.g., Standby promoted to Main), IMMEDIATELY
		// drop the old session so we never send private data to the former Main!
		if sess != nil && (snap.MainID != sessMainID || !bytes.Equal(snap.MainPub, sessMainPub)) {
			sess = nil
			sessMainID = ""
			sessMainPub = nil
			lastMainVec = nil
			rt.mu.Lock()
			clear(rt.connectedPeers)
			rt.mu.Unlock()
		}

		// 1. Handshake with the current authoritative Main if needed.
		if sess == nil {
			s, herr := rt.courtHandshake(ctx, wr, snap)
			if herr != nil {
				rt.setError(herr.Error())
				return
			}
			sess = s
			sessMainID = snap.MainID
			sessMainPub = append([]byte(nil), snap.MainPub...)
			lastMainVec = nil
			consecutiveFails = 0
		}

		// 2. Push prioritized local delta (or tiny heartbeat if caught up).
		rt.mu.Lock()
		rescue := rt.rescueMode
		rt.mu.Unlock()

		var missing []core.Event
		if lastMainVec != nil {
			missing = snap.MissingFor(lastMainVec)
		}
		pushBytes, _, moreLocal, err := PackDeltaBatch("push", snap.Vector, snap.Digests, missing, snap.Forked, rescue)
		if err != nil {
			rt.setError(err.Error())
			return
		}

		nextMsgID++
		var ack syncAckBody
		if err := rt.sendReliableMessage(ctx, wr, sess, nextMsgID, pushBytes, &ack); err != nil {
			consecutiveFails++
			rt.mu.Lock()
			rt.retries++
			if consecutiveFails >= 3 {
				rt.rescueMode = true
			}
			rt.lastError = err.Error()
			rt.mu.Unlock()
			if consecutiveFails >= 6 {
				sess = nil
				sessMainID = ""
				sessMainPub = nil
				consecutiveFails = 0
			}
			return
		}

		// Verify equal-sequence digests returned by Head Table.
		forkedNow, forkErr := rt.checkEqualSeqForks(snap.Vector, snap.Digests, ack.Have, ack.Digests, sessMainID)
		if forkErr != nil {
			sess = nil
			rt.setError(forkErr.Error())
			return
		}
		if len(forkedNow) > 0 && forkedNow[sessMainID] {
			sess = nil
			rt.setError("Log fork detected with Head Table — stop syncing and check paper")
			return
		}

		consecutiveFails = 0
		lastMainVec = ack.Have
		rt.mu.Lock()
		rt.txMessages++
		rt.rescueMode = false
		rt.lastSyncedAt = time.Now().UnixMilli()
		rt.connectedPeers = map[core.DeviceID]int64{sessMainID: rt.lastSyncedAt}
		rt.lastError = ""
		rt.mu.Unlock()

		// 3. If Main has events Court is missing, pull up to 4 batches per round.
		for pulls := 0; ack.HasMore && pulls < 4; pulls++ {
			select {
			case <-ctx.Done():
				return
			default:
			}
			curSnap, err := rt.cb.LoadLocal()
			if err != nil || !curSnap.SelfAllowed || curSnap.MainID != sessMainID {
				break
			}
			pullReq, err := encodeGzipEnvelope(syncEnvelope{Kind: "pull", Have: curSnap.Vector, Digests: curSnap.Digests})
			if err != nil {
				break
			}
			nextMsgID++
			deltaEnv, err := rt.courtPullOnce(ctx, wr, sess, nextMsgID, pullReq)
			if err != nil {
				rt.mu.Lock()
				rt.retries++
				rt.lastError = err.Error()
				rt.mu.Unlock()
				break
			}
			forkedNow, forkErr := rt.checkEqualSeqForks(curSnap.Vector, curSnap.Digests, deltaEnv.Have, deltaEnv.Digests, sessMainID)
			if forkErr != nil {
				rt.setError(forkErr.Error())
				break
			}
			if len(deltaEnv.Events) > 0 {
				filtered := deltaEnv.Events
				if len(forkedNow) > 0 {
					filtered = make([]core.Event, 0, len(deltaEnv.Events))
					for _, e := range deltaEnv.Events {
						if !forkedNow[e.ID.Device] {
							filtered = append(filtered, e)
						}
					}
				}
				if len(filtered) > 0 {
					if _, err := rt.cb.ImportEvents(filtered); err != nil {
						rt.setError(fmt.Sprintf("LoRa import failed: %v", err))
						break
					}
				}
			}
			if len(deltaEnv.Have) > 0 {
				lastMainVec = deltaEnv.Have
			}
			rt.mu.Lock()
			rt.rxMessages++
			rt.lastSyncedAt = time.Now().UnixMilli()
			rt.mu.Unlock()
			ack.HasMore = deltaEnv.More
		}

		if moreLocal || (lastMainVec != nil && hasEligibleMissing(snap.MissingFor(lastMainVec), snap.Forked)) {
			rt.TriggerSync()
		}
	}

	doSyncRound()

	for {
		select {
		case <-ctx.Done():
			return
		case <-rt.poke:
			doSyncRound()
		case <-ticker.C:
			jitter := time.Duration(rand.IntN(600)) * time.Millisecond
			select {
			case <-ctx.Done():
				return
			case <-time.After(jitter):
			}
			doSyncRound()
		}
	}
}

func (rt *RadioTransport) courtHandshake(ctx context.Context, wr *WireReader, snap LocalSyncSnapshot) (*LinkSession, error) {
	cEph, cHello, err := NewHandshake(snap.TournamentID, snap.Self, snap.MainID, snap.PrivKey)
	if err != nil {
		return nil, err
	}
	wireHello, err := MarshalHello(cHello)
	if err != nil {
		return nil, err
	}
	for attempt := 1; attempt <= 3; attempt++ {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}
		if err := WriteWirePacket(rt.sp, wireHello); err != nil {
			return nil, fmt.Errorf("LoRa radio write failed: %w", err)
		}
		pkt, err := wr.ReadPacket(1600 * time.Millisecond)
		if err != nil || len(pkt) == 0 || pkt[0] != WireTagHello {
			continue
		}
		mHello, err := UnmarshalHello(pkt)
		if err != nil {
			continue
		}
		sess, err := EstablishSession(snap.TournamentID, snap.Self, snap.MainID, false, cEph, cHello, mHello, snap.MainPub)
		if err != nil {
			continue
		}
		return sess, nil
	}
	return nil, errors.New("waiting for Head Table 915 MHz LoRa hub")
}

func (rt *RadioTransport) sendReliableMessage(ctx context.Context, wr *WireReader, sess *LinkSession, msgID uint32, payload []byte, outAck *syncAckBody) error {
	chunks, err := SplitFragments(payload)
	if err != nil {
		return err
	}
	wantDigest := sha256.Sum256(payload)
	for idx, chunk := range chunks {
		frame, err := sess.Seal(FrameData, msgID, uint8(idx), uint8(len(chunks)), chunk)
		if err != nil {
			return err
		}
		wire := MarshalSealedFrame(frame)
		lastFrag := idx == len(chunks)-1
		acked := false

		for attempt := 1; attempt <= 4; attempt++ {
			select {
			case <-ctx.Done():
				return ctx.Err()
			default:
			}
			if attempt > 1 {
				rt.mu.Lock()
				rt.retries++
				rt.mu.Unlock()
				time.Sleep(time.Duration(100+rand.IntN(250)) * time.Millisecond)
			}
			if err := WriteWirePacket(rt.sp, wire); err != nil {
				return fmt.Errorf("LoRa radio write failed: %w", err)
			}
			pkt, err := wr.ReadPacket(1400 * time.Millisecond)
			if err != nil || len(pkt) == 0 || pkt[0] != WireTagSealed {
				continue
			}
			rf, err := UnmarshalSealedFrame(pkt)
			if err != nil {
				continue
			}
			plain, outcome, err := sess.Open(rf)
			if err != nil || outcome != ReplayAccept || rf.MsgID != msgID {
				continue
			}
			if lastFrag && rf.Type == FrameDurableACK {
				if outAck != nil {
					ack, aerr := decodeAckBody(plain)
					if aerr != nil || !bytes.Equal(ack.Digest[:], wantDigest[:8]) {
						continue
					}
					*outAck = ack
				} else if len(plain) >= 8 && !bytes.Equal(plain[:8], wantDigest[:8]) {
					continue
				}
				acked = true
				break
			}
			if !lastFrag && rf.Type == FrameTransportACK {
				acked = true
				break
			}
		}
		if !acked {
			return fmt.Errorf("LoRa message %d timed out at fragment %d/%d", msgID, idx+1, len(chunks))
		}
	}
	return nil
}

// courtPullOnce sends a (potentially multi-fragment!) pull request so large
// multi-court VersionVectors (>128 B compressed) never fail fragment caps, then
// receives Head Table's encrypted delta batch.
func (rt *RadioTransport) courtPullOnce(ctx context.Context, wr *WireReader, sess *LinkSession, pullMsgID uint32, pullPayload []byte) (syncEnvelope, error) {
	chunks, err := SplitFragments(pullPayload)
	if err != nil {
		return syncEnvelope{}, err
	}
	time.Sleep(HalfDuplexTurnaround)
	// Deliver intermediate pull fragments (when multi-court VersionVector > 128 B compressed)
	// using standard FrameTransportACK stop-and-wait.
	for idx := 0; idx < len(chunks)-1; idx++ {
		frame, err := sess.Seal(FrameData, pullMsgID, uint8(idx), uint8(len(chunks)), chunks[idx])
		if err != nil {
			return syncEnvelope{}, err
		}
		wire := MarshalSealedFrame(frame)
		acked := false
		for attempt := 1; attempt <= 4; attempt++ {
			if attempt > 1 {
				rt.mu.Lock()
				rt.retries++
				rt.mu.Unlock()
			}
			if err := WriteWirePacket(rt.sp, wire); err != nil {
				return syncEnvelope{}, err
			}
			pkt, err := wr.ReadPacket(1400 * time.Millisecond)
			if err != nil || len(pkt) == 0 || pkt[0] != WireTagSealed {
				continue
			}
			rf, err := UnmarshalSealedFrame(pkt)
			if err != nil {
				continue
			}
			_, outcome, err := sess.Open(rf)
			if err != nil || outcome != ReplayAccept {
				continue
			}
			if rf.MsgID == pullMsgID && rf.Type == FrameTransportACK {
				acked = true
				break
			}
		}
		if !acked {
			return syncEnvelope{}, fmt.Errorf("LoRa pull fragment %d/%d timed out", idx+1, len(chunks))
		}
	}

	// Send final pull fragment (retrying with fresh Seq if Head Table misses it
	// during half-duplex turnaround) and collect Head Table's delta fragments.
	lastIdx := len(chunks) - 1
	reasm := NewReassembler()
	gotFirstFrag := false
	for pullAttempt := 1; pullAttempt <= 3 && !gotFirstFrag; pullAttempt++ {
		if pullAttempt > 1 {
			rt.mu.Lock()
			rt.retries++
			rt.mu.Unlock()
		}
		frame, err := sess.Seal(FrameData, pullMsgID, uint8(lastIdx), uint8(len(chunks)), chunks[lastIdx])
		if err != nil {
			return syncEnvelope{}, err
		}
		if err := WriteWirePacket(rt.sp, MarshalSealedFrame(frame)); err != nil {
			return syncEnvelope{}, err
		}
		deadline := time.Now().Add(12 * time.Second)
		for time.Now().Before(deadline) {
			select {
			case <-ctx.Done():
				return syncEnvelope{}, ctx.Err()
			default:
			}
			wait := 1600 * time.Millisecond
			if !gotFirstFrag {
				wait = 1400 * time.Millisecond
			}
			pkt, err := wr.ReadPacket(wait)
			if err != nil {
				if isTimeoutErr(err) {
					if !gotFirstFrag {
						break
					}
					return syncEnvelope{}, errors.New("LoRa pull timed out mid-delta")
				}
				return syncEnvelope{}, err
			}
			if len(pkt) == 0 || pkt[0] != WireTagSealed {
				continue
			}
			rf, err := UnmarshalSealedFrame(pkt)
			if err != nil || rf.Type != FrameData {
				continue
			}
			plain, outcome, err := sess.Open(rf)
			if err != nil {
				continue
			}
			gotFirstFrag = true
			if outcome == ReplayDuplicate {
				time.Sleep(HalfDuplexTurnaround)
				rt.writeAck(sess, FrameTransportACK, rf.MsgID, u32Bytes(uint32(rf.FragIdx)))
				continue
			}
			if outcome != ReplayAccept {
				continue
			}
			full, done, err := reasm.Add(rf.MsgID, rf.FragIdx, rf.FragCount, plain)
			if err != nil {
				return syncEnvelope{}, err
			}
			time.Sleep(HalfDuplexTurnaround)
			if !done {
				rt.writeAck(sess, FrameTransportACK, rf.MsgID, u32Bytes(uint32(rf.FragIdx)))
				continue
			}
			sum := sha256.Sum256(full)
			rt.writeAck(sess, FrameDurableACK, rf.MsgID, sum[:8])
			return decodeGzipEnvelope(full)
		}
	}
	return syncEnvelope{}, errors.New("LoRa pull timed out waiting for Head Table delta")
}

func (rt *RadioTransport) writeAck(sess *LinkSession, ft FrameType, msgID uint32, body []byte) {
	f, err := sess.Seal(ft, msgID, 0, 1, body)
	if err != nil {
		return
	}
	_ = WriteWirePacket(rt.sp, MarshalSealedFrame(f))
}

func (rt *RadioTransport) setError(msg string) {
	rt.mu.Lock()
	rt.lastError = msg
	rt.mu.Unlock()
}

func encodeAckBody(a syncAckBody) ([]byte, error) {
	raw, err := json.Marshal(a)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	gz, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := gz.Write(raw); err != nil {
		_ = gz.Close()
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func decodeAckBody(compressed []byte) (syncAckBody, error) {
	gz, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return syncAckBody{}, err
	}
	defer func() { _ = gz.Close() }()
	raw, err := io.ReadAll(io.LimitReader(gz, 16*1024))
	if err != nil {
		return syncAckBody{}, err
	}
	var a syncAckBody
	if err := json.Unmarshal(raw, &a); err != nil {
		return syncAckBody{}, err
	}
	return a, nil
}

func hasEligibleMissing(missing []core.Event, forked map[core.DeviceID]bool) bool {
	for _, ev := range missing {
		if !forked[ev.ID.Device] {
			return true
		}
	}
	return false
}

func u32Bytes(v uint32) []byte {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], v)
	return b[:]
}
