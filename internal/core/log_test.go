package core

import (
	"bytes"
	"crypto/ed25519"
	"errors"
	"slices"
	"testing"
)

func logTestKey(seed byte) (ed25519.PrivateKey, ed25519.PublicKey) {
	private := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{seed}, ed25519.SeedSize))
	return private, private.Public().(ed25519.PublicKey)
}

func logTestEvent(t *testing.T, device DeviceID, key ed25519.PrivateKey) Event {
	t.Helper()
	author := NewAuthor(device, key, 0, NewClock(HLC{}))
	supersedes := EventID{Device: device, Seq: 42}
	event, err := author.New(Note, map[string]string{"note": "original"}, "AA", &supersedes, 100)
	if err != nil {
		t.Fatal(err)
	}
	return event
}

func requireLogAdd(t *testing.T, log *Log, event Event, want AddResult) {
	t.Helper()
	if result, err := log.Add(event); err != nil || result != want {
		t.Fatalf("Add(%s) = %v, %v; want %v, nil", event.ID, result, err, want)
	}
}

func TestAddThenDuplicate(t *testing.T) {
	private, public := logTestKey(1)
	log := NewLog(KeyRing{"a": public})
	event := logTestEvent(t, "a", private)
	requireLogAdd(t, log, event, Added)
	requireLogAdd(t, log, event, Duplicate)
	if log.Len() != 1 {
		t.Fatalf("Len() = %d; want 1", log.Len())
	}
}

func TestAddConflictKeepsOriginal(t *testing.T) {
	private, public := logTestKey(1)
	for _, tc := range []struct {
		name string
		keys KeyRing
		want AddResult
	}{
		{"accepted", KeyRing{"a": public}, Added},
		{"quarantined", nil, Quarantined},
	} {
		t.Run(tc.name, func(t *testing.T) {
			log := NewLog(tc.keys)
			original := logTestEvent(t, "a", private)
			requireLogAdd(t, log, original, tc.want)
			conflict := original
			conflict.Payload = []byte(`{"note":"changed"}`)
			if _, err := log.Add(Sign(conflict, private)); !errors.Is(err, ErrIDConflict) {
				t.Fatalf("Add(conflict) error = %v; want ErrIDConflict", err)
			}
			requireLogAdd(t, log, original, Duplicate)
			events := log.Ordered()
			if tc.want == Quarantined {
				events = log.Quarantined()
			}
			if len(events) != 1 || !events[0].SameContent(original) {
				t.Fatalf("stored events = %v; want original", events)
			}
		})
	}
}

func TestAddRejectsBadSignature(t *testing.T) {
	private, public := logTestKey(1)
	log := NewLog(KeyRing{"a": public})
	event := logTestEvent(t, "a", private)
	event.Payload = []byte(`{"note":"tampered"}`)
	if _, err := log.Add(event); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("Add(tampered) error = %v; want ErrBadSignature", err)
	}
	if log.Len() != 0 || len(log.Quarantined()) != 0 {
		t.Fatal("tampered event was stored")
	}
}

func TestAddQuarantinesUnknownDevice(t *testing.T) {
	private, _ := logTestKey(1)
	log := NewLog(nil)
	event := logTestEvent(t, "a", private)
	requireLogAdd(t, log, event, Quarantined)
	quarantined := log.Quarantined()
	if log.Len() != 0 || len(quarantined) != 1 || !quarantined[0].SameContent(event) {
		t.Fatalf("Len() = %d, Quarantined() = %v; want only the original in quarantine", log.Len(), quarantined)
	}
}

func TestTrustReleasesQuarantine(t *testing.T) {
	private, public := logTestKey(1)
	log := NewLog(nil)
	event := logTestEvent(t, "a", private)
	requireLogAdd(t, log, event, Quarantined)
	released, errs := log.Trust("a", public)
	if released != 1 || len(errs) != 0 || log.Len() != 1 || len(log.Quarantined()) != 0 {
		t.Fatalf("Trust() = %d, %v; Len() = %d, Quarantined() = %v", released, errs, log.Len(), log.Quarantined())
	}
}

func TestTrustWithWrongKeyKeepsBadEventsOut(t *testing.T) {
	private, public := logTestKey(1)
	_, wrong := logTestKey(2)
	log := NewLog(nil)
	event := logTestEvent(t, "a", private)
	requireLogAdd(t, log, event, Quarantined)
	released, errs := log.Trust("a", wrong)
	if released != 0 || log.Len() != 0 || len(errs) != 1 || !errors.Is(errs[0], ErrBadSignature) {
		t.Fatalf("Trust(wrong) = %d, %v; Len() = %d", released, errs, log.Len())
	}
	released, errs = log.Trust("a", public)
	if released != 1 || len(errs) != 0 {
		t.Fatalf("Trust(corrected) = %d, %v; want 1, no errors", released, errs)
	}
}

func TestAddKeepsUnknownEventType(t *testing.T) {
	private, public := logTestKey(1)
	log := NewLog(KeyRing{"a": public})
	event := logTestEvent(t, "a", private)
	event.Type = EventType("FromTheFuture")
	event = Sign(event, private)
	requireLogAdd(t, log, event, Added)
	if ordered := log.Ordered(); len(ordered) != 1 || !ordered[0].SameContent(event) {
		t.Fatalf("Ordered() = %v; want unknown event", ordered)
	}
}

func TestOrderedByHLCThenDeviceThenSeq(t *testing.T) {
	privateA, publicA := logTestKey(1)
	privateB, publicB := logTestKey(2)
	early := logTestEvent(t, "b", privateB)
	early.HLC = HLC{}
	early.WallTime = 10000
	a1 := logTestEvent(t, "a", privateA)
	a2 := a1
	a2.ID.Seq++
	b2 := a1
	b2.ID = EventID{Device: "b", Seq: 2}
	events := []Event{Sign(b2, privateB), Sign(a2, privateA), Sign(a1, privateA), Sign(early, privateB)}
	want := []EventID{early.ID, a1.ID, a2.ID, b2.ID}
	for _, tc := range []struct {
		name   string
		log    *Log
		result AddResult
		read   func(*Log) []Event
	}{
		{"accepted", NewLog(KeyRing{"a": publicA, "b": publicB}), Added, (*Log).Ordered},
		{"quarantined", NewLog(nil), Quarantined, (*Log).Quarantined},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, event := range events {
				requireLogAdd(t, tc.log, event, tc.result)
			}
			got := make([]EventID, 0, len(events))
			for _, event := range tc.read(tc.log) {
				got = append(got, event.ID)
			}
			if !slices.Equal(got, want) {
				t.Fatalf("event order = %v; want %v", got, want)
			}
		})
	}
}

func TestMergeCollectsErrorsAndContinues(t *testing.T) {
	private, public := logTestKey(1)
	log := NewLog(KeyRing{"a": public})
	first := logTestEvent(t, "a", private)
	second := first
	second.ID.Seq++
	tampered := second
	tampered.Payload = []byte(`{"note":"tampered"}`)
	added, errs := log.Merge([]Event{first, tampered, Sign(second, private), first})
	if added != 2 || len(errs) != 1 || !errors.Is(errs[0], ErrBadSignature) || log.Len() != 2 {
		t.Fatalf("Merge() = %d, %v; Len() = %d", added, errs, log.Len())
	}
}

func TestAddAndReadIsolateEventMutations(t *testing.T) {
	private, public := logTestKey(1)
	for _, tc := range []struct {
		name   string
		keys   KeyRing
		result AddResult
		read   func(*Log) []Event
	}{
		{"accepted", KeyRing{"a": public}, Added, (*Log).Ordered},
		{"quarantined", nil, Quarantined, (*Log).Quarantined},
	} {
		t.Run(tc.name, func(t *testing.T) {
			log := NewLog(tc.keys)
			event := logTestEvent(t, "a", private)
			original := logTestEvent(t, "a", private)
			requireLogAdd(t, log, event, tc.result)
			event.Payload[0] = '['
			event.Sig[0] ^= 1
			event.Supersedes.Seq++
			got := tc.read(log)
			if len(got) != 1 || !got[0].SameContent(original) {
				t.Fatal("mutating the event passed to Add changed the log")
			}
			got[0].Payload[0] = '['
			got[0].Sig[0] ^= 1
			got[0].Supersedes.Seq++
			got[0] = Event{}
			got = tc.read(log)
			if len(got) != 1 || !got[0].SameContent(original) {
				t.Fatal("mutating a returned event changed the log")
			}
		})
	}
}

func TestAddIsolatesKeyRingAndTrustKeyMutations(t *testing.T) {
	privateA, publicA := logTestKey(1)
	keys := KeyRing{"a": publicA}
	log := NewLog(keys)
	publicA[0] ^= 1
	delete(keys, "a")
	requireLogAdd(t, log, logTestEvent(t, "a", privateA), Added)

	privateB, publicB := logTestKey(2)
	if released, errs := log.Trust("b", publicB); released != 0 || len(errs) != 0 {
		t.Fatalf("Trust() = %d, %v; want 0, no errors", released, errs)
	}
	if _, exists := keys["b"]; exists {
		t.Fatal("Trust mutated the supplied key ring")
	}
	publicB[0] ^= 1
	requireLogAdd(t, log, logTestEvent(t, "b", privateB), Added)
}

func TestTrustCannotReplaceKeyWithAcceptedEvents(t *testing.T) {
	private, public := logTestKey(1)
	_, wrong := logTestKey(2)
	log := NewLog(KeyRing{"a": public})
	first := logTestEvent(t, "a", private)
	requireLogAdd(t, log, first, Added)
	if released, errs := log.Trust("a", wrong); released != 0 || len(errs) != 1 {
		t.Fatalf("Trust(replacement) = %d, %v; want 0, one error", released, errs)
	}
	second := first
	second.ID.Seq++
	requireLogAdd(t, log, Sign(second, private), Added)
}

func TestAddRejectsInvalidIdentityBeforeQuarantine(t *testing.T) {
	private, _ := logTestKey(1)
	for _, tc := range []struct {
		name   string
		change func(*Event)
	}{
		{"empty device", func(event *Event) { event.ID.Device = "" }},
		{"zero sequence", func(event *Event) { event.ID.Seq = 0 }},
		{"sequence exceeds SQLite integer", func(event *Event) { event.ID.Seq = 1 << 63 }},
		{"invalid supersedes", func(event *Event) { event.Supersedes.Seq = 0 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			log := NewLog(nil)
			event := logTestEvent(t, "a", private)
			tc.change(&event)
			if _, err := log.Add(Sign(event, private)); err == nil {
				t.Fatal("Add accepted an invalid event ID or supersedes")
			}
			if log.Len() != 0 || len(log.Quarantined()) != 0 {
				t.Fatal("invalid event was stored")
			}
		})
	}
}

func TestTrustRejectsMalformedEnrollment(t *testing.T) {
	private, public := logTestKey(1)
	for _, tc := range []struct {
		name   string
		device DeviceID
		key    ed25519.PublicKey
	}{
		{"empty device", "", public},
		{"invalid UTF-8 device", DeviceID("\xff"), public},
		{"short key", "a", public[:1]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			log := NewLog(nil)
			if released, errs := log.Trust(tc.device, tc.key); released != 0 || len(errs) != 1 {
				t.Fatalf("Trust() = %d, %v; want 0, one error", released, errs)
			}
			requireLogAdd(t, log, logTestEvent(t, "a", private), Quarantined)
		})
	}
}

func TestAddQuarantinesDeviceWithMalformedInitialKey(t *testing.T) {
	private, public := logTestKey(1)
	log := NewLog(KeyRing{"a": public[:1]})
	requireLogAdd(t, log, logTestEvent(t, "a", private), Quarantined)
	if released, errs := log.Trust("a", public); released != 1 || len(errs) != 0 {
		t.Fatalf("Trust() = %d, %v; want 1, no errors", released, errs)
	}
}

func TestMaxHLCAcceptedBeforeUnixEpoch(t *testing.T) {
	private, public := logTestKey(1)
	log := NewLog(KeyRing{"a": public})
	if got := log.MaxHLC(); got != (HLC{}) {
		t.Fatalf("empty MaxHLC() = %v; want zero", got)
	}

	later := logTestEvent(t, "a", private)
	later.HLC = HLC{Wall: -20, Logical: 9}
	requireLogAdd(t, log, Sign(later, private), Added)

	earlier := later
	earlier.ID.Seq++
	earlier.HLC.Logical--
	requireLogAdd(t, log, Sign(earlier, private), Added)

	if got := log.MaxHLC(); got != later.HLC {
		t.Fatalf("MaxHLC() = %v; want %v", got, later.HLC)
	}
}
