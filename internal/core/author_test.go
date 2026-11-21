package core

import (
	"crypto/ed25519"
	"errors"
	"math"
	"testing"
)

func TestAuthorAssignsSequentialSeqs(t *testing.T) {
	for _, start := range []uint64{0, 41} {
		a := NewAuthor("dev-a", signingTestKey(1), start, NewClock(HLC{}))
		for seq := start + 1; seq <= start+3; seq++ {
			e, err := a.New(Note, nil, "", nil, 1000)
			if err != nil || e.ID != (EventID{"dev-a", seq}) {
				t.Fatalf("got event ID %v and error %v, want dev-a/%d", e.ID, err, seq)
			}
		}
	}
}

func TestAuthorHLCIncreases(t *testing.T) {
	a := NewAuthor("dev-a", signingTestKey(1), 0, NewClock(HLC{}))
	var last HLC
	for _, physical := range []int64{1000, 1000, 900} {
		e, err := a.New(Note, nil, "", nil, physical)
		if err != nil || e.HLC.Compare(last) <= 0 {
			t.Fatalf("after %v, got HLC %v and error %v", last, e.HLC, err)
		}
		last = e.HLC
	}
}

func TestAuthorSignsEvents(t *testing.T) {
	key := signingTestKey(1)
	a := NewAuthor("dev-a", key, 0, NewClock(HLC{}))
	supersedes := EventID{"dev-a", 1}
	e, err := a.New(PointAwarded, nil, "AB", &supersedes, 1000)
	if err != nil {
		t.Fatal(err)
	}
	supersedes.Seq++
	if e.Type != PointAwarded || e.Operator != "AB" || e.WallTime != 1000 ||
		e.Supersedes == nil || e.Supersedes.Seq != 1 {
		t.Fatalf("unexpected event fields: %+v", e)
	}
	if err := Verify(e, key.Public().(ed25519.PublicKey)); err != nil {
		t.Fatal(err)
	}
}

func TestAuthorMarshalsPayload(t *testing.T) {
	a := NewAuthor("dev-a", signingTestKey(1), 0, NewClock(HLC{}))
	e, err := a.New(Note, map[string]int{"b": 2, "a": 1}, "", nil, 1000)
	if err != nil || string(e.Payload) != `{"a":1,"b":2}` {
		t.Fatalf("got payload %s and error %v", e.Payload, err)
	}
}

func TestAuthorFailuresDoNotAdvanceSequenceOrClock(t *testing.T) {
	clock := NewClock(HLC{})
	a := NewAuthor("dev-a", signingTestKey(1), 0, clock)
	if _, err := a.New(EventType("Nope"), nil, "", nil, 2000); !errors.Is(err, ErrUnknownEventType) {
		t.Fatalf("unknown type error = %v", err)
	}
	if _, err := a.New(Note, func() {}, "", nil, 2000); err == nil {
		t.Fatal("expected payload encoding error")
	}
	if _, err := a.New(Note, nil, "\xff", nil, 2000); err == nil {
		t.Fatal("expected metadata encoding error")
	}
	if _, err := a.New(Note, nil, "", &EventID{"dev-a", 0}, 2000); err == nil {
		t.Fatal("expected invalid supersedes error")
	}
	e, err := a.New(Note, nil, "", nil, 1000)
	if err != nil || e.ID.Seq != 1 || e.HLC != (HLC{1000, 0}) {
		t.Fatalf("after rejected events, got ID %v, HLC %v, error %v", e.ID, e.HLC, err)
	}
}

func TestAuthorRejectsExhaustedState(t *testing.T) {
	key := signingTestKey(1)
	tests := []struct {
		name    string
		lastSeq uint64
		lastHLC HLC
	}{
		{"sequence exhausted", math.MaxInt64, HLC{}},
		{"clock exhausted", 0, HLC{math.MaxInt64, math.MaxUint32}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clock := NewClock(tt.lastHLC)
			a := NewAuthor("dev-a", key, tt.lastSeq, clock)
			if _, err := a.New(Note, nil, "", nil, 1000); err == nil || clock.Last() != tt.lastHLC {
				t.Fatalf("got error %v and clock %v", err, clock.Last())
			}
		})
	}
}

func TestAuthorRejectsInconsistentPrivateKey(t *testing.T) {
	key := signingTestKey(1)
	key[ed25519.SeedSize] ^= 1
	clock := NewClock(HLC{})
	a := NewAuthor("dev-a", key, 0, clock)
	if _, err := a.New(Note, nil, "", nil, 1000); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("got error %v, want ErrBadSignature", err)
	}
	if clock.Last() != (HLC{}) {
		t.Fatalf("clock advanced to %v after signing failure", clock.Last())
	}
}
