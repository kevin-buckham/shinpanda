package lora_test

import (
	"bytes"
	"crypto/ed25519"
	"io"
	"strings"
	"testing"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/lora"
)

func testEdKey(seed byte) (ed25519.PrivateKey, ed25519.PublicKey) {
	priv := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{seed}, ed25519.SeedSize))
	return priv, priv.Public().(ed25519.PublicKey)
}

type fakeRadioSerial struct {
	replyEU bool
	buf     bytes.Buffer
}

func (f *fakeRadioSerial) Write(p []byte) (int, error) {
	cmd := strings.TrimSpace(string(p))
	switch {
	case cmd == "+++":
		f.buf.WriteString("OK\r\n")
	case cmd == "AT+CFG?":
		if f.replyEU {
			f.buf.WriteString("FREQ=868.125,CH=18,SF=7,BW=125,PWR=22\r\n")
		} else {
			f.buf.WriteString("FREQ=917.000,CH=10,SF=7,BW=250,CR=1,PWR=14,RSSI=0\r\n")
		}
	default:
		f.buf.WriteString("OK\r\n")
	}
	return len(p), nil
}

func (f *fakeRadioSerial) Read(p []byte) (int, error) {
	if f.buf.Len() == 0 {
		return 0, io.EOF
	}
	return f.buf.Read(p)
}

func TestRadioProfileRefusesEU868AndVerifiesCanadianReadback(t *testing.T) {
	// EU 868 MHz default MUST be refused before touching serial!
	eu := lora.RadioProfile{Region: "EU868", Channel: 18, FreqMHz: 868.125, SF: 7, BWKHz: 125, CR: 1, PowerDBm: 14}
	if err := eu.Validate(); err == nil {
		t.Fatal("expected EU868 profile to be refused")
	}

	ca := lora.CanadianIndoorProfile()
	if err := ca.Validate(); err != nil {
		t.Fatalf("CanadianIndoorProfile invalid: %v", err)
	}

	// Radio that still reports 868 MHz on readback MUST be refused!
	if err := lora.ConfigureAndVerify(&fakeRadioSerial{replyEU: true}, ca); err == nil {
		t.Fatal("expected EU 868 readback to fail verification")
	}
	// Compliant Canadian 915 MHz readback passes!
	if err := lora.ConfigureAndVerify(&fakeRadioSerial{replyEU: false}, ca); err != nil {
		t.Fatalf("expected compliant readback to pass: %v", err)
	}
}

func TestLoRaCOBSAndFragmentReassemblyWithDropAndReorder(t *testing.T) {
	payload := bytes.Repeat([]byte{0x00, 0x11, 0x22, 0x00, 0xFF, 0x42}, 70) // 420 bytes -> 4 fragments
	chunks, err := lora.SplitFragments(payload)
	if err != nil {
		t.Fatalf("SplitFragments: %v", err)
	}
	if len(chunks) != 4 {
		t.Fatalf("got %d fragments, want 4", len(chunks))
	}

	r := lora.NewReassembler()
	// Deliver out of order: 0, 2, 3, (middle #1 dropped and resent later!), plus duplicate #2!
	order := []int{0, 2, 2, 3, 1}
	var assembled []byte
	var done bool
	for _, idx := range order {
		wire := lora.EncodeCOBS(lora.AppendCRC16(chunks[idx]))
		dec, err := lora.DecodeCOBS(wire)
		if err != nil {
			t.Fatalf("DecodeCOBS: %v", err)
		}
		body, err := lora.StripAndVerifyCRC16(dec)
		if err != nil {
			t.Fatalf("CRC16: %v", err)
		}
		assembled, done, err = r.Add(77, uint8(idx), uint8(len(chunks)), body)
		if err != nil {
			t.Fatalf("Reassembler.Add(%d): %v", idx, err)
		}
	}
	if !done || !bytes.Equal(assembled, payload) {
		t.Fatalf("reassembled mismatch: done=%v len=%d want %d", done, len(assembled), len(payload))
	}
}

func TestLoRaSessionAuthReorderDuplicateAndRestartRekey(t *testing.T) {
	tourneyID := core.EntityID("11111111-1111-4111-8111-111111111111")
	mainPriv, mainPub := testEdKey(1)
	courtPriv, courtPub := testEdKey(2)
	mainID := core.DerivedDeviceID(mainPub)
	courtID := core.DerivedDeviceID(courtPub)

	newPair := func() (*lora.LinkSession, *lora.LinkSession) {
		cEph, cHello, err := lora.NewHandshake(tourneyID, courtID, mainID, courtPriv)
		if err != nil {
			t.Fatal(err)
		}
		mEph, mHello, err := lora.NewHandshake(tourneyID, mainID, courtID, mainPriv)
		if err != nil {
			t.Fatal(err)
		}
		cSess, err := lora.EstablishSession(tourneyID, courtID, mainID, false, cEph, cHello, mHello, mainPub)
		if err != nil {
			t.Fatal(err)
		}
		mSess, err := lora.EstablishSession(tourneyID, mainID, courtID, true, mEph, mHello, cHello, courtPub)
		if err != nil {
			t.Fatal(err)
		}
		return cSess, mSess
	}

	cSess1, mSess1 := newPair()
	// Seal 3 simultaneous results (seq 1, 2, 3) and deliver out of order: 1, 3, 2, duplicate 3!
	f1, _ := cSess1.Seal(lora.FrameData, 10, 0, 1, []byte("result-1"))
	f2, _ := cSess1.Seal(lora.FrameData, 11, 0, 1, []byte("result-2"))
	f3, _ := cSess1.Seal(lora.FrameData, 12, 0, 1, []byte("result-3"))

	// Tampered frame MUST fail authentication BEFORE advancing replay window!
	tampered := f3
	tampered.Ciphertext = append([]byte(nil), f3.Ciphertext...)
	tampered.Ciphertext[0] ^= 0x01
	if _, _, err := mSess1.Open(tampered); err == nil {
		t.Fatal("expected tampered ciphertext to fail AEAD auth")
	}

	// Out-of-order valid delivery: f1, f3, f2 -> ALL accepted once!
	for _, tc := range []struct {
		f    lora.SealedFrame
		want string
	}{{f1, "result-1"}, {f3, "result-3"}, {f2, "result-2"}} {
		plain, outcome, err := mSess1.Open(tc.f)
		if err != nil || outcome != lora.ReplayAccept || string(plain) != tc.want {
			t.Fatalf("Open(seq %d) = %q, %v, %v; want %q, Accept, nil", tc.f.Seq, plain, outcome, err, tc.want)
		}
	}
	// Duplicate f3 (lost ACK retransmission) -> authenticated ReplayDuplicate so receiver re-ACKs without reapplying!
	if _, outcome, err := mSess1.Open(f3); err != nil || outcome != lora.ReplayDuplicate {
		t.Fatalf("duplicate f3 = %v, %v; want ReplayDuplicate, nil", outcome, err)
	}

	// Simulate court restart -> MUST establish a brand-new X25519 session with distinct SessionID!
	cSess2, mSess2 := newPair()
	if cSess2.SessionID() == cSess1.SessionID() {
		t.Fatal("restarted session reused previous SessionID!")
	}
	// Old frame from previous session MUST be rejected by new session!
	if _, _, err := mSess2.Open(f1); err == nil {
		t.Fatal("old-session frame must be rejected after restart rekey")
	}
	fNew, _ := cSess2.Seal(lora.FrameData, 1, 0, 1, []byte("post-restart"))
	if plain, outcome, err := mSess2.Open(fNew); err != nil || outcome != lora.ReplayAccept || string(plain) != "post-restart" {
		t.Fatalf("post-restart frame failed: %q, %v, %v", plain, outcome, err)
	}
}

func TestPriorityQueueRadioRescueModeAndSeparateACKs(t *testing.T) {
	q := lora.NewPriorityQueue(3)
	q.Enqueue(&lora.QueuedMessage{ID: 1, Priority: lora.PriorityLiveMarks, Payload: []byte("mark")})
	q.Enqueue(&lora.QueuedMessage{ID: 2, Priority: lora.PriorityResult, Payload: []byte("result")})
	q.Enqueue(&lora.QueuedMessage{ID: 3, Priority: lora.PriorityAuthority, Payload: []byte("handoff")})

	// P0 Authority beats P1 Result beats P3 LiveMarks.
	if next := q.Next(); next == nil || next.ID != 3 {
		t.Fatalf("expected P0 authority first, got %+v", next)
	}
	// Transport ACK does NOT remove message until Durable ACK arrives!
	q.MarkTransportAck(3)
	if q.Pending() != 3 {
		t.Fatalf("transport ACK must not clear pending queue before durable ACK; pending=%d", q.Pending())
	}
	q.MarkDurableAck(3)
	q.MarkDurableAck(2)

	// Trigger Radio Rescue Mode -> P3 live marks are suspended!
	q.RecordRetry()
	q.RecordRetry()
	q.RecordRetry()
	if !q.RescueMode() {
		t.Fatal("expected Radio Rescue Mode after 3 consecutive retries")
	}
	if next := q.Next(); next != nil {
		t.Fatalf("expected P3 live marks suspended in Rescue Mode, got %+v", next)
	}
	// New P1 confirmed result STILL gets through immediately in Rescue Mode!
	q.Enqueue(&lora.QueuedMessage{ID: 4, Priority: lora.PriorityResult, Payload: []byte("urgent-result")})
	if next := q.Next(); next == nil || next.ID != 4 {
		t.Fatalf("expected P1 result to bypass Rescue Mode, got %+v", next)
	}
	q.RecordSuccess()
	if q.RescueMode() {
		t.Fatal("expected Rescue Mode to clear on RF recovery")
	}
}
