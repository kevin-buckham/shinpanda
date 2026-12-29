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
	replyEU     bool
	genericOnly bool   // simulates unrelated non-Waveshare serial device echoing "OK"
	ignorePlus  bool   // simulates dongle that fails to enter AT mode on +++
	plusReply   string // custom response to +++ (e.g. "+++\r\nERROR\r\n" or "NOT OK\r\n")
	inAT        bool
	writes      []string
	txBeforeAT  bool
	wroteSetCmd bool
	buf         bytes.Buffer
}

func (f *fakeRadioSerial) Write(p []byte) (int, error) {
	cmd := strings.TrimSpace(string(p))
	f.writes = append(f.writes, cmd)
	if f.ignorePlus {
		return len(p), nil
	}
	if f.plusReply != "" && cmd == "+++" {
		f.buf.WriteString(f.plusReply)
		return len(p), nil
	}
	if !f.inAT && cmd != "+++" {
		f.txBeforeAT = true
		return len(p), nil
	}
	if strings.Contains(cmd, "=") {
		f.wroteSetCmd = true
	}
	if f.genericOnly {
		if cmd == "+++" {
			f.inAT = true
		}
		f.buf.WriteString("OK\r\n")
		return len(p), nil
	}
	switch {
	case cmd == "+++":
		f.inAT = true
		f.buf.WriteString("+++\r\n")
	case cmd == "AT+VER":
		f.buf.WriteString("AT+VER\r\nVer1.2\r\n\r\nOK\r\n")
	case cmd == "AT+ALLP?":
		if f.replyEU || !f.wroteSetCmd {
			f.buf.WriteString("AT+ALLP?\r\n\r\n+ALLP=7,0,1,10,0,0,1,18,18,0,0,1,\"8N1\",115200,0\r\n\r\nOK\r\n")
		} else {
			f.buf.WriteString("AT+ALLP?\r\n\r\n+ALLP=7,2,1,10,0,1,1,65,65,0,0,1,\"8N1\",115200,0\r\n\r\nOK\r\n")
		}
	case cmd == "AT+EXIT":
		f.inAT = false
		f.buf.WriteString("EXIT\r\n\r\nOK\r\n")
	default:
		f.buf.WriteString(cmd + "\r\n\r\nOK\r\n")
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

	// If a dongle fails to confirm +++ AT-mode entry, MUST abort immediately without sending AT+VER!
	silent := &fakeRadioSerial{ignorePlus: true}
	if err := lora.ConfigureAndVerify(silent, ca); err == nil {
		t.Fatal("expected failure when +++ gets no AT entry confirmation")
	}
	if len(silent.writes) != 1 || silent.writes[0] != "+++" {
		t.Fatalf("must NOT send any command after unconfirmed +++, got writes=%v", silent.writes)
	}

	// If a dongle returns negative/ambiguous AT-entry replies ("+++\r\nERROR", "NOT OK", "ENTRY FAILED"),
	// MUST abort immediately without sending AT+VER!
	for _, badReply := range []string{"+++\r\nERROR\r\n", "NOT OK\r\n", "ENTRY FAILED\r\n"} {
		bad := &fakeRadioSerial{plusReply: badReply}
		if err := lora.ConfigureAndVerify(bad, ca); err == nil {
			t.Fatalf("expected failure for +++ reply %q", badReply)
		}
		if len(bad.writes) != 1 || bad.writes[0] != "+++" {
			t.Fatalf("must NOT send any command after rejected +++ reply %q, got writes=%v", badReply, bad.writes)
		}
	}

	// Unrelated serial peripheral echoing generic "OK" MUST be refused BEFORE writing any AT+...= config!
	generic := &fakeRadioSerial{genericOnly: true}
	if err := lora.ConfigureAndVerify(generic, ca); err == nil {
		t.Fatal("expected unrelated generic serial device to be refused")
	}
	if generic.wroteSetCmd {
		t.Fatalf("must NOT send any AT+...= write commands to an unverified serial device: %v", generic.writes)
	}

	// Radio that still reports 868 MHz on readback MUST be refused!
	euRadio := &fakeRadioSerial{replyEU: true}
	if err := lora.ConfigureAndVerify(euRadio, ca); err == nil {
		t.Fatal("expected EU 868 readback to fail verification")
	}
	if euRadio.txBeforeAT {
		t.Fatalf("sent bytes BEFORE +++ on factory EU 868 dongle: %v", euRadio.writes)
	}

	// Compliant Canadian 915 MHz readback passes AND sends +++ as the very first command!
	okRadio := &fakeRadioSerial{replyEU: false}
	st, err := lora.ConfigureAndVerifyStatus(okRadio, ca)
	if err != nil {
		t.Fatalf("expected compliant readback to pass: %v", err)
	}
	if okRadio.txBeforeAT || len(okRadio.writes) == 0 || okRadio.writes[0] != "+++" {
		t.Fatalf("expected +++ as very first write before any AT command, got %v", okRadio.writes)
	}
	if st.Firmware != "Ver1.2" || st.FreqMHz != 915.0 || st.BWKHz != 500 || !st.LBT {
		t.Fatalf("unexpected verified status: %+v", st)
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
