package session_test

import (
	"io"
	"sync"
	"testing"
	"time"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/lora"
	"github.com/kevin-buckham/shinpanda/internal/session"
)

type sessPipeSerial struct {
	r   *io.PipeReader
	w   *io.PipeWriter
	mu  sync.Mutex
	dl  time.Time
	buf chan []byte
	eof chan struct{}
}

func newSessionPipePair() (lora.SerialPort, lora.SerialPort) {
	r1, w1 := io.Pipe()
	r2, w2 := io.Pipe()
	return startSessPipe(r1, w2), startSessPipe(r2, w1)
}

func startSessPipe(r *io.PipeReader, w *io.PipeWriter) *sessPipeSerial {
	ps := &sessPipeSerial{r: r, w: w, buf: make(chan []byte, 64), eof: make(chan struct{})}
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

type sessPipeTimeout struct{}

func (sessPipeTimeout) Error() string { return "pipe timeout" }
func (sessPipeTimeout) Timeout() bool { return true }

func (p *sessPipeSerial) SetReadDeadline(t time.Time) error {
	p.mu.Lock()
	p.dl = t
	p.mu.Unlock()
	return nil
}

func (p *sessPipeSerial) Read(dst []byte) (int, error) {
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
		return 0, sessPipeTimeout{}
	}
	timer := time.NewTimer(rem)
	defer timer.Stop()
	select {
	case chunk := <-p.buf:
		return copy(dst, chunk), nil
	case <-p.eof:
		return 0, io.EOF
	case <-timer.C:
		return 0, sessPipeTimeout{}
	}
}

func (p *sessPipeSerial) Write(src []byte) (int, error) { return p.w.Write(src) }
func (p *sessPipeSerial) Close() error {
	_ = p.w.Close()
	return p.r.Close()
}

func TestSessionServiceEndToEndLoRaSyncAndTransfer(t *testing.T) {
	mainSvc, err := session.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open main: %v", err)
	}
	defer func() { _ = mainSvc.Close() }()

	courtBSvc, err := session.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open courtB: %v", err)
	}
	defer func() { _ = courtBSvc.Close() }()

	v, err := mainSvc.CreateWithOptions("req-create", session.CreateOptions{Name: "LoRa Taikai", Mode: "club"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	sid := v.ID
	_, err = mainSvc.Prepare(sid, "register", "r1", "", session.PreparationCommand{
		Group: "Adults",
		People: []session.RegistrationPerson{
			{Name: "Kenji Sato"},
			{Name: "Hana Mori"},
			{Name: "Sora Takahashi"},
		},
	})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	v, err = mainSvc.Prepare(sid, "prepare", "p1", "", session.PreparationCommand{Group: "Adults", Format: "round-robin"})
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	ov, err := mainSvc.AddCourt(sid, "req-add-b", "Court B", "HT")
	if err != nil {
		t.Fatalf("add court B: %v", err)
	}
	var courtAID, courtBID core.EntityID
	for _, c := range ov.Courts {
		if c.Name == "Court A" {
			courtAID = c.CourtID
		} else if c.Name == "Court B" {
			courtBID = c.CourtID
		}
	}

	// Enroll Court B via single-trip USB .shinpanda-enroll (NO LAN hub!)
	enrollBytes, _, _, err := mainSvc.CreateEnrollBundle(sid, "Court B", core.RoleCourt, courtBID, "HT", "req-enr-b")
	if err != nil {
		t.Fatalf("create enroll: %v", err)
	}
	if _, _, err := courtBSvc.AcceptEnrollBundle(enrollBytes, "Court B", "CB"); err != nil {
		t.Fatalf("accept enroll: %v", err)
	}
	dongle := lora.DongleStatus{Firmware: "Ver1.2", FreqMHz: 915, TXCh: 65, RXCh: 65, SF: 7, BWKHz: 500, PowerDBm: 10, LBT: true, Mode: 1}

	// Return Court B's initial DeviceInviteClaimed via 1-time USB pack (so Main trusts Court B's key),
	// then run 100% of tournament operations purely over LoRa!
	packB, _, err := courtBSvc.ExportPack(sid)
	if err != nil {
		t.Fatalf("export pack B: %v", err)
	}
	if _, err := mainSvc.ImportPack(sid, packB); err != nil {
		t.Fatalf("import pack B on Main: %v", err)
	}

	spMain, spCourt := newSessionPipePair()
	if _, err := mainSvc.StartLoRaSyncWithSerial(sid, "pipe-main", spMain, dongle); err != nil {
		t.Fatalf("start main LoRa: %v", err)
	}
	if _, err := courtBSvc.StartLoRaSyncWithSerial(sid, "pipe-court", spCourt, dongle); err != nil {
		t.Fatalf("start courtB LoRa: %v", err)
	}

	// Move Bout 0 from Court A -> Court B on Main; Court B must receive it over LoRa!
	b0 := v.Queue[0]
	if _, err := mainSvc.RequestMatchTransfer(sid, "req-mv-0", "HT", courtAID, courtBID, []core.EntityID{b0.ID}, "Move over LoRa", ""); err != nil {
		t.Fatalf("move b0: %v", err)
	}

	waitFor := func(desc string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			if cond() {
				return
			}
			time.Sleep(80 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s (mainLoRa=%+v courtBLoRa=%+v)", desc, mainSvc.LoRaStatus(sid), courtBSvc.LoRaStatus(sid))
	}

	waitFor("Court B to receive moved bout b0 over LoRa", func() bool {
		vb, err := courtBSvc.Get(sid)
		if err != nil {
			return false
		}
		for _, q := range vb.Queue {
			if q.ID == b0.ID && q.CourtID == courtBID {
				return true
			}
		}
		return false
	})

	// Score Bout 0 on Court B (Men, Kote, Confirm Red) and verify Main receives it purely over LoRa!
	if _, err := courtBSvc.StartScheduled(sid, "cb-s0", string(b0.ID), string(b0.RedID), string(b0.WhiteID)); err != nil {
		t.Fatalf("courtB start: %v", err)
	}
	if _, err := courtBSvc.Mark(sid, "cb-m1", string(b0.ID), "red", "men", "CB"); err != nil {
		t.Fatalf("courtB mark 1: %v", err)
	}
	if _, err := courtBSvc.Mark(sid, "cb-m2", string(b0.ID), "red", "kote", "CB"); err != nil {
		t.Fatalf("courtB mark 2: %v", err)
	}
	if _, err := courtBSvc.Confirm(sid, "cb-c0", string(b0.ID), "red", "CB"); err != nil {
		t.Fatalf("courtB confirm: %v", err)
	}

	waitFor("Main to receive confirmed 2-0 result over LoRa", func() bool {
		vm, err := mainSvc.Get(sid)
		if err != nil || vm.Completed < 1 || len(vm.History) < 1 {
			return false
		}
		m := vm.History[0].Match
		r, w := m.Score.Totals()
		return m.ID == b0.ID && m.Result != nil && m.Result.Winner == b0.RedID && r == 2 && w == 0
	})

	// Verify Floor Board freshness sees Court B as online over LoRa!
	fresh := mainSvc.CourtFreshness(sid)
	if fresh[courtBID].Status != "online" {
		t.Fatalf("expected Court B freshness=online over LoRa, got %+v", fresh[courtBID])
	}
}
