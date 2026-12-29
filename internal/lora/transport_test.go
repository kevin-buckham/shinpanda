package lora_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/lora"
)

type pipeSerial struct {
	r   *io.PipeReader
	w   *io.PipeWriter
	mu  sync.Mutex
	dl  time.Time
	buf chan []byte
	eof chan struct{}
}

func newPipePair() (lora.SerialPort, lora.SerialPort) {
	r1, w1 := io.Pipe()
	r2, w2 := io.Pipe()
	a := startPipeSerial(r1, w2)
	b := startPipeSerial(r2, w1)
	return a, b
}

func startPipeSerial(r *io.PipeReader, w *io.PipeWriter) *pipeSerial {
	ps := &pipeSerial{r: r, w: w, buf: make(chan []byte, 64), eof: make(chan struct{})}
	go func() {
		defer close(ps.eof)
		tmp := make([]byte, 512)
		for {
			n, err := r.Read(tmp)
			if n > 0 {
				cp := append([]byte(nil), tmp[:n]...)
				ps.buf <- cp
			}
			if err != nil {
				return
			}
		}
	}()
	return ps
}

type pipeTimeout struct{}

func (pipeTimeout) Error() string { return "pipe read timeout" }
func (pipeTimeout) Timeout() bool { return true }

func (p *pipeSerial) SetReadDeadline(t time.Time) error {
	p.mu.Lock()
	p.dl = t
	p.mu.Unlock()
	return nil
}

func (p *pipeSerial) Read(dst []byte) (int, error) {
	p.mu.Lock()
	dl := p.dl
	p.mu.Unlock()
	if dl.IsZero() {
		select {
		case chunk := <-p.buf:
			return copy(dst, chunk), nil
		case <-p.eof:
			return 0, io.EOF
		}
	}
	rem := time.Until(dl)
	if rem <= 0 {
		return 0, pipeTimeout{}
	}
	timer := time.NewTimer(rem)
	defer timer.Stop()
	select {
	case chunk := <-p.buf:
		return copy(dst, chunk), nil
	case <-p.eof:
		return 0, io.EOF
	case <-timer.C:
		return 0, pipeTimeout{}
	}
}

func (p *pipeSerial) Write(src []byte) (int, error) { return p.w.Write(src) }
func (p *pipeSerial) Close() error {
	_ = p.w.Close()
	return p.r.Close()
}

func TestLoRaRadioTransportBidirectionalDeltaSync(t *testing.T) {
	tid := core.EntityID("30000000-0000-4000-8000-000000000001")
	mainPriv, mainPub := testEdKey(11)
	courtPriv, courtPub := testEdKey(22)
	mainID := core.DerivedDeviceID(mainPub)
	courtID := core.DerivedDeviceID(courtPub)
	keys := core.KeyRing{mainID: mainPub, courtID: courtPub}

	var mainMu, courtMu sync.Mutex
	mainLog := core.NewLog(keys)
	courtLog := core.NewLog(keys)

	mainAuth := core.NewAuthor(mainID, mainPriv, 0, core.NewClock(core.HLC{}))
	courtAuth := core.NewAuthor(courtID, courtPriv, 0, core.NewClock(core.HLC{}))

	// Both start with TournamentCreated; Main adds a Note, Court adds a Note!
	ev0, err := mainAuth.New(core.TournamentCreated, core.Tournament{ID: tid, Name: "LoRa Pipe Test", ProtocolVersion: 2}, "M", nil, 1700000000000)
	if err != nil {
		t.Fatal(err)
	}
	ev0 = core.Sign(ev0, mainPriv)
	evMain, err := mainAuth.New(core.Note, map[string]any{"text": "from-main"}, "M", nil, 1700000001000)
	if err != nil {
		t.Fatal(err)
	}
	evMain = core.Sign(evMain, mainPriv)
	evCourt, err := courtAuth.New(core.Note, map[string]any{"text": "from-court"}, "C", nil, 1700000002000)
	if err != nil {
		t.Fatal(err)
	}
	evCourt = core.Sign(evCourt, courtPriv)

	mainLog.Merge([]core.Event{ev0, evMain})
	courtLog.Merge([]core.Event{ev0, evCourt})

	spMain, spCourt := newPipePair()
	dongle := lora.DongleStatus{Firmware: "Ver1.2", FreqMHz: 915, TXCh: 65, RXCh: 65, SF: 7, BWKHz: 500, PowerDBm: 10, LBT: true, Mode: 1}

	hub := lora.StartHub("pipe-main", spMain, dongle, lora.SyncCallbacks{
		LoadLocal: func() (lora.LocalSyncSnapshot, error) {
			mainMu.Lock()
			defer mainMu.Unlock()
			vec := mainLog.VersionVector()
			return lora.LocalSyncSnapshot{
				TournamentID: tid,
				Self:         mainID,
				SelfAllowed:  true,
				PrivKey:      mainPriv,
				MainID:       mainID,
				MainPub:      mainPub,
				Vector:       vec,
				Digests:      lora.ShortDigests(mainLog),
				MissingFor: func(remote core.VersionVector) []core.Event {
					mainMu.Lock()
					defer mainMu.Unlock()
					return mainLog.Missing(remote)
				},
			}, nil
		},
		LookupPeer: func(peer core.DeviceID) (ed25519.PublicKey, bool) {
			if peer == courtID {
				return courtPub, true
			}
			return nil, false
		},
		ImportEvents: func(events []core.Event) (int, error) {
			mainMu.Lock()
			defer mainMu.Unlock()
			n, _ := mainLog.Merge(events)
			return n, nil
		},
	})
	defer func() { _ = hub.Stop() }()

	client := lora.StartCourtLink("pipe-court", spCourt, dongle, lora.SyncCallbacks{
		LoadLocal: func() (lora.LocalSyncSnapshot, error) {
			courtMu.Lock()
			defer courtMu.Unlock()
			vec := courtLog.VersionVector()
			return lora.LocalSyncSnapshot{
				TournamentID: tid,
				Self:         courtID,
				SelfAllowed:  true,
				PrivKey:      courtPriv,
				MainID:       mainID,
				MainPub:      mainPub,
				Vector:       vec,
				Digests:      lora.ShortDigests(courtLog),
				MissingFor: func(remote core.VersionVector) []core.Event {
					courtMu.Lock()
					defer courtMu.Unlock()
					return courtLog.Missing(remote)
				},
			}, nil
		},
		ImportEvents: func(events []core.Event) (int, error) {
			courtMu.Lock()
			defer courtMu.Unlock()
			n, _ := courtLog.Merge(events)
			return n, nil
		},
	})
	defer func() { _ = client.Stop() }()

	// Wait up to 4s for bidirectional convergence over the encrypted LoRa transport!
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		mainMu.Lock()
		mVec := mainLog.VersionVector()
		mainMu.Unlock()
		courtMu.Lock()
		cVec := courtLog.VersionVector()
		courtMu.Unlock()
		if mVec[courtID] >= 1 && cVec[mainID] >= 2 {
			// Converged!
			if len(hub.Status().ConnectedPeers) != 1 || hub.Status().ConnectedPeers[0] != courtID {
				t.Fatalf("unexpected connected peers: %+v", hub.Status().ConnectedPeers)
			}
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("LoRa transport did not converge: hub=%+v client=%+v", hub.Status(), client.Status())
}

func TestLoRaPackOversizedEventAndMultiCourtPullAndReplayProtection(t *testing.T) {
	// 1. Oversized incompressible event MUST return ErrEventTooLargeForLoRa instead of skipping seq gap.
	hugeRaw := make([]byte, 4096)
	_, _ = rand.Read(hugeRaw)
	hugeEv := core.Event{
		ID:      core.EventID{Device: "dev-a", Seq: 1},
		Type:    core.Note,
		Payload: []byte(fmt.Sprintf(`{"blob":"%x"}`, hugeRaw)),
	}
	nextEv := core.Event{
		ID:      core.EventID{Device: "dev-a", Seq: 2},
		Type:    core.Note,
		Payload: []byte(`{"ok":true}`),
	}
	if _, _, _, err := lora.PackDeltaBatch("push", core.VersionVector{"dev-a": 2}, nil, []core.Event{hugeEv, nextEv}, nil, false); !errors.Is(err, lora.ErrEventTooLargeForLoRa) {
		t.Fatalf("expected ErrEventTooLargeForLoRa, got %v", err)
	}

	// 2. Multi-court pull with 10 devices in VersionVector + Digests (>128 B compressed)
	// AND replayed HandshakeHello MUST NOT refresh PeerLastSeen without AEAD proof!
	tid := core.EntityID("30000000-0000-4000-8000-000000000002")
	mainPriv, mainPub := testEdKey(31)
	courtPriv, courtPub := testEdKey(32)
	mainID := core.DerivedDeviceID(mainPub)
	courtID := core.DerivedDeviceID(courtPub)
	keys := core.KeyRing{mainID: mainPub, courtID: courtPub}

	var mainMu, courtMu sync.Mutex
	mainLog := core.NewLog(keys)
	courtLog := core.NewLog(keys)
	mainAuth := core.NewAuthor(mainID, mainPriv, 0, core.NewClock(core.HLC{}))

	ev0, _ := mainAuth.New(core.TournamentCreated, core.Tournament{ID: tid, Name: "Multi-Court Pull", ProtocolVersion: 2}, "M", nil, 1700000000000)
	ev0 = core.Sign(ev0, mainPriv)
	ev1, _ := mainAuth.New(core.Note, map[string]any{"text": "downstream-over-multifrag-pull"}, "M", nil, 1700000001000)
	ev1 = core.Sign(ev1, mainPriv)
	mainLog.Merge([]core.Event{ev0, ev1})
	courtLog.Merge([]core.Event{ev0})

	// Populate 10 extra court devices in court's VersionVector + Digests so pull payload exceeds 128 B compressed!
	bigVec := func(base core.VersionVector) core.VersionVector {
		out := make(core.VersionVector, len(base)+10)
		for k, v := range base {
			out[k] = v
		}
		for i := 0; i < 10; i++ {
			out[core.DeviceID(fmt.Sprintf("dev-extra-court-%02d-abcdef", i))] = uint64(i + 1)
		}
		return out
	}
	bigDig := func(base map[core.DeviceID][8]byte) map[core.DeviceID][8]byte {
		out := make(map[core.DeviceID][8]byte, len(base)+10)
		for k, v := range base {
			out[k] = v
		}
		for i := 0; i < 10; i++ {
			out[core.DeviceID(fmt.Sprintf("dev-extra-court-%02d-abcdef", i))] = [8]byte{byte(i), 1, 2, 3, 4, 5, 6, 7}
		}
		return out
	}

	spMain, spCourt := newPipePair()
	dongle := lora.DongleStatus{Firmware: "Ver1.2", FreqMHz: 915, TXCh: 65, RXCh: 65, SF: 7, BWKHz: 500, PowerDBm: 10, LBT: true, Mode: 1}
	hub := lora.StartHub("pipe-m2", spMain, dongle, lora.SyncCallbacks{
		LoadLocal: func() (lora.LocalSyncSnapshot, error) {
			mainMu.Lock()
			defer mainMu.Unlock()
			return lora.LocalSyncSnapshot{
				TournamentID: tid,
				Self:         mainID,
				SelfAllowed:  true,
				PrivKey:      mainPriv,
				MainID:       mainID,
				MainPub:      mainPub,
				Vector:       mainLog.VersionVector(),
				Digests:      lora.ShortDigests(mainLog),
				MissingFor: func(remote core.VersionVector) []core.Event {
					mainMu.Lock()
					defer mainMu.Unlock()
					return mainLog.Missing(remote)
				},
			}, nil
		},
		LookupPeer: func(peer core.DeviceID) (ed25519.PublicKey, bool) {
			if peer == courtID {
				return courtPub, true
			}
			return nil, false
		},
		ImportEvents: func(events []core.Event) (int, error) {
			mainMu.Lock()
			defer mainMu.Unlock()
			n, _ := mainLog.Merge(events)
			return n, nil
		},
	})
	defer func() { _ = hub.Stop() }()

	// Inject a raw HandshakeHello BEFORE starting client: hub MUST NOT mark courtID in PeerLastSeen yet!
	_, fakeHello, _ := lora.NewHandshake(tid, courtID, mainID, courtPriv)
	rawHello, _ := lora.MarshalHello(fakeHello)
	_ = lora.WriteWirePacket(spCourt, rawHello)
	// Drain hub's WireTagHello reply to the injected Hello before starting the real client.
	_, _ = lora.NewWireReader(spCourt).ReadPacket(500 * time.Millisecond)
	if len(hub.Status().PeerLastSeen) != 0 {
		t.Fatalf("HandshakeHello alone without AEAD exchange must NOT refresh PeerLastSeen: %+v", hub.Status().PeerLastSeen)
	}

	client := lora.StartCourtLink("pipe-c2", spCourt, dongle, lora.SyncCallbacks{
		LoadLocal: func() (lora.LocalSyncSnapshot, error) {
			courtMu.Lock()
			defer courtMu.Unlock()
			return lora.LocalSyncSnapshot{
				TournamentID: tid,
				Self:         courtID,
				SelfAllowed:  true,
				PrivKey:      courtPriv,
				MainID:       mainID,
				MainPub:      mainPub,
				Vector:       bigVec(courtLog.VersionVector()),
				Digests:      bigDig(lora.ShortDigests(courtLog)),
				MissingFor: func(remote core.VersionVector) []core.Event {
					courtMu.Lock()
					defer courtMu.Unlock()
					return courtLog.Missing(remote)
				},
			}, nil
		},
		ImportEvents: func(events []core.Event) (int, error) {
			courtMu.Lock()
			defer courtMu.Unlock()
			n, _ := courtLog.Merge(events)
			return n, nil
		},
	})
	defer func() { _ = client.Stop() }()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		courtMu.Lock()
		got := courtLog.VersionVector()[mainID]
		courtMu.Unlock()
		if got >= 2 {
			return
		}
		time.Sleep(60 * time.Millisecond)
	}
	t.Fatalf("multi-fragment pull (>128 B vector) failed to deliver downstream event: hub=%+v client=%+v", hub.Status(), client.Status())
}
