package store

import (
	"github.com/kevin-buckham/shinpanda/internal/core"
	"testing"
)

func TestSignedBatchLastDraftFailureRollsBackWholeCommand(t *testing.T) {
	s := openTestStore(t)
	pub, key := keyFor(8)
	if err := s.Bootstrap("desk", pub); err != nil {
		t.Fatal(err)
	}
	if err := s.ActivateWriter("desk", pub); err != nil {
		t.Fatal(err)
	}
	first := WriteRequest{ID: "create", Draft: tournamentDraft()}
	second := WriteRequest{ID: "duplicate", Draft: tournamentDraft()}
	if _, err := s.WriteBatch("desk", key, []WriteRequest{first, second}, 99); err == nil {
		t.Fatal("accepted duplicate tournament")
	}
	events, err := s.Events()
	if err != nil || len(events) != 0 {
		t.Fatalf("partial batch %v, %v", events, err)
	}
	second.Draft = EventDraft{Type: core.CourtDefined, Payload: core.Court{ID: "00000000-0000-4000-8000-000000000002", Name: "A", DeviceID: "desk"}}
	for range 2 {
		events, err = s.WriteBatch("desk", key, []WriteRequest{first, second}, 100)
		if err != nil || len(events) != 2 || events[1].ID.Seq != 2 {
			t.Fatalf("retry %+v, %v", events, err)
		}
	}
}
