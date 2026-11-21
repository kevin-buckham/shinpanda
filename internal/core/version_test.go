package core

import (
	"slices"
	"testing"
)

func TestVersionVectorContiguous(t *testing.T) {
	private, public := logTestKey(1)
	log := NewLog(KeyRing{"a": public})
	event := logTestEvent(t, "a", private)
	for _, seq := range []uint64{4, 1, 2} {
		event.ID.Seq = seq
		requireLogAdd(t, log, Sign(event, private), Added)
	}
	if got := log.VersionVector()["a"]; got != 2 {
		t.Fatalf("VersionVector()[a] = %d; want 2", got)
	}
	event.ID.Seq = 3
	requireLogAdd(t, log, Sign(event, private), Added)
	if got := log.VersionVector()["a"]; got != 4 {
		t.Fatalf("VersionVector()[a] after filling the gap = %d; want 4", got)
	}
}

func TestVersionVectorOmitsDeviceWithoutFirst(t *testing.T) {
	privateA, publicA := logTestKey(1)
	privateB, _ := logTestKey(2)
	log := NewLog(KeyRing{"a": publicA})
	event := logTestEvent(t, "a", privateA)
	event.ID.Seq = 3
	requireLogAdd(t, log, Sign(event, privateA), Added)
	requireLogAdd(t, log, logTestEvent(t, "b", privateB), Quarantined)
	if vector := log.VersionVector(); len(vector) != 0 {
		t.Fatalf("VersionVector() = %v; want empty vector", vector)
	}
}

func TestMissing(t *testing.T) {
	privateA, publicA := logTestKey(1)
	privateB, publicB := logTestKey(2)
	log := NewLog(KeyRing{"a": publicA, "b": publicB})
	a := logTestEvent(t, "a", privateA)
	b := logTestEvent(t, "b", privateB)
	requireLogAdd(t, log, b, Added)
	for _, seq := range []uint64{4, 2, 1} {
		a.ID.Seq = seq
		requireLogAdd(t, log, Sign(a, privateA), Added)
	}
	requireLogAdd(t, log, logTestEvent(t, "c", privateA), Quarantined)
	want := []EventID{{Device: "a", Seq: 2}, {Device: "a", Seq: 4}, b.ID}
	missing := log.Missing(VersionVector{"a": 1})
	got := make([]EventID, 0, len(missing))
	for _, event := range missing {
		got = append(got, event.ID)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("Missing() = %v; want %v", got, want)
	}
	if !slices.EqualFunc(log.Missing(nil), log.Ordered(), Event.SameContent) {
		t.Fatal("Missing(nil) differs from Ordered()")
	}
	missing[0].Payload[0] = '['
	if got := log.Missing(VersionVector{"a": 1}); string(got[0].Payload) != `{"note":"original"}` {
		t.Fatal("mutating Missing() result changed the log")
	}
}
