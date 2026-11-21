package core

import (
	"bytes"
	"testing"
)

func TestEventIDStringRoundTrip(t *testing.T) {
	tests := []struct {
		id   EventID
		want string
	}{
		{EventID{"dev-a", 42}, "dev-a/42"},
		{EventID{"a/b", 3}, "a/b/3"},
		{EventID{"dev-a", 1<<63 - 1}, "dev-a/9223372036854775807"},
	}
	for _, tt := range tests {
		if got := tt.id.String(); got != tt.want {
			t.Errorf("String() = %q, want %q", got, tt.want)
		}
		if got, err := ParseEventID(tt.want); err != nil || got != tt.id {
			t.Errorf("ParseEventID(%q) = %v, %v", tt.want, got, err)
		}
	}
}

func TestParseEventIDRejects(t *testing.T) {
	for _, input := range []string{"", "dev", "/5", "dev/0", "dev/x", "dev/", "dev/+1", "dev/9223372036854775808", "dev/18446744073709551616"} {
		if _, err := ParseEventID(input); err == nil {
			t.Errorf("ParseEventID(%q) succeeded", input)
		}
	}
}

func TestKnownEventTypes(t *testing.T) {
	if !PointAwarded.Known() || EventType("FromTheFuture").Known() {
		t.Fatal("Known() should recognize PointAwarded only")
	}
}

func signingTestEvent() Event {
	return Event{
		ID:         EventID{"dev-a", 2},
		HLC:        HLC{1000, 3},
		WallTime:   900,
		Operator:   "AB",
		Type:       Note,
		Payload:    []byte(`{"text": "Practice"}`),
		Supersedes: &EventID{"dev-a", 1},
	}
}

func TestSigningBytesDeterministic(t *testing.T) {
	a, b := signingTestEvent(), signingTestEvent()
	b.Payload = []byte(` { "text" : "Practice" } `)
	want := "shinpanda-event-v1\n" + `{"Device":"dev-a","Seq":2,"Wall":1000,"Logical":3,"WallTime":900,"Operator":"AB","Type":"Note","Payload":{"text":"Practice"},"Supersedes":"dev-a/1"}`
	if got := a.SigningBytes(); string(got) != want || !bytes.Equal(got, b.SigningBytes()) {
		t.Fatalf("unexpected canonical bytes: %q, %q, want %q", got, b.SigningBytes(), want)
	}
}

func TestSigningBytesIgnoresSig(t *testing.T) {
	a, b := signingTestEvent(), signingTestEvent()
	b.Sig = []byte{1}
	if !bytes.Equal(a.SigningBytes(), b.SigningBytes()) || a.SameContent(b) {
		t.Fatal("signing bytes must ignore the signature and SameContent must include it")
	}
}

func TestSigningBytesNormalizesEmptyPayload(t *testing.T) {
	a, b := signingTestEvent(), signingTestEvent()
	a.Payload, b.Payload = nil, []byte{}
	if !a.SameContent(b) {
		t.Fatal("nil and empty payloads should encode identically")
	}
}

func TestSigningBytesCoversEveryField(t *testing.T) {
	tests := []struct {
		name   string
		change func(*Event)
	}{
		{"device", func(e *Event) { e.ID.Device = "dev-b" }},
		{"seq", func(e *Event) { e.ID.Seq++ }},
		{"wall", func(e *Event) { e.HLC.Wall++ }},
		{"logical", func(e *Event) { e.HLC.Logical++ }},
		{"wall time", func(e *Event) { e.WallTime++ }},
		{"operator", func(e *Event) { e.Operator = "CD" }},
		{"type", func(e *Event) { e.Type = MatchCalled }},
		{"payload", func(e *Event) { e.Payload = []byte(`{"text":"Tournament"}`) }},
		{"supersedes", func(e *Event) { e.Supersedes = nil }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, b := signingTestEvent(), signingTestEvent()
			tt.change(&b)
			if bytes.Equal(a.SigningBytes(), b.SigningBytes()) || a.SameContent(b) {
				t.Fatal("changed field did not affect event content")
			}
		})
	}
}

func TestSameContentDistinguishesInvalidEvents(t *testing.T) {
	a, b := signingTestEvent(), signingTestEvent()
	a.Payload, b.Payload = []byte("{"), []byte("[")
	if !a.SameContent(a) || a.SameContent(b) {
		t.Fatal("malformed events must match only when their fields are identical")
	}
}

func TestSigningBytesRejectsInvalidUTF8(t *testing.T) {
	for _, change := range []func(*Event){
		func(e *Event) { e.ID.Device = "\xff" },
		func(e *Event) { e.Operator = "\xff" },
		func(e *Event) { e.Type = "\xff" },
		func(e *Event) { e.Supersedes.Device = "\xff" },
		func(e *Event) { e.Payload = []byte("\"\xff\"") },
	} {
		e := signingTestEvent()
		change(&e)
		if e.SigningBytes() != nil {
			t.Fatal("invalid UTF-8 should not yield signing bytes")
		}
	}
}
