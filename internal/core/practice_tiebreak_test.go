package core

import (
	"slices"
	"testing"
)

func TestPracticePoolDecisionUsesActualTiedGroupAndResultRevisions(t *testing.T) {
	s := poolTestState("a", "b", "c")
	addPoolTestResult(s, "a", "b", "a", 1, 0)
	addPoolTestResult(s, "b", "c", "b", 1, 0)
	addPoolTestResult(s, "a", "c", "c", 0, 1)
	event := Event{ID: EventID{"main", 7}, Operator: "AB"}
	pending := s.PoolPlayoffs("pool")
	if len(pending) != 1 {
		t.Fatalf("pending playoff %+v", pending)
	}
	p := pending[0].PracticePoolPlacement
	p.Order = []EntityID{"c", "b", "a"}
	invalid := p
	invalid.Order = []EntityID{"c", "c", "a"}
	if err := s.recordPoolPlacement(event, invalid); err == nil {
		t.Fatal("duplicate selection accepted")
	}
	if err := s.recordPoolPlacement(event, p); err != nil {
		t.Fatal(err)
	}
	if err := s.recordPoolPlacement(event, p); err == nil {
		t.Fatal("stale playoff edit accepted")
	}
	if got := s.poolRank(ScheduleSlot{PoolID: "pool", Rank: 1}); got != "c" {
		t.Fatalf("qualifier %q", got)
	}
	rec := s.PoolPlayoffs("pool")[0]
	if rec.Initials != "AB" || !slices.Equal(rec.Order, p.Order) || rec.Previous != event.ID.String() {
		t.Fatalf("playoff receipt %+v", rec)
	}
	m := s.Matches["a-b"]
	m.ResultEvent = EventID{"main", 8}
	s.Matches["a-b"] = m
	if got := s.poolRank(ScheduleSlot{PoolID: "pool", Rank: 1}); got != "" {
		t.Fatalf("stale qualification %q", got)
	}
	if err := s.recordPoolPlacement(event, rec.PracticePoolPlacement); err == nil {
		t.Fatal("stale score accepted")
	}
	m.Result.ScoreUnreported = true
	s.Matches["a-b"] = m
	if len(s.PoolPlayoffs("pool")) != 0 {
		t.Fatal("offered playoff to resolve missing score")
	}
}
