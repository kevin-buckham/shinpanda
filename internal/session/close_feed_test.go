package session

import (
	"fmt"
	"github.com/kevin-buckham/shinpanda/internal/core"
	"testing"
)

func TestFinishSplitAfterClosingFusenLoserFeed(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	v, err := s.Create("create", "Sunday")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for i := range 10 {
		names = append(names, fmt.Sprintf("Player %d", i+1))
	}
	v, err = s.Prepare(v.ID, "register", "roster", "", PreparationCommand{Group: "Adults", Names: names})
	if err != nil {
		t.Fatal(err)
	}
	v, err = s.Prepare(v.ID, "prepare", "draw", "", PreparationCommand{Group: "Adults", Format: "opening-split"})
	if err != nil {
		t.Fatal(err)
	}
	opener := v.Queue[0]
	paper := func(r QueueRow, kind string) {
		t.Helper()
		v, err = s.ScheduledPaper(v.ID, string(r.ID), string(r.ID), string(r.RedID), string(r.WhiteID), kind, "AB", core.ResultPayload{Source: "paper", ScoreUnreported: true})
		if err != nil {
			t.Fatal(err)
		}
	}
	paper(opener, "red-fusen")
	if len(v.EmptyPlaces) != 1 {
		t.Fatalf("need one reviewable place, got %d", len(v.EmptyPlaces))
	}
	old := v.EmptyPlaces[0].Decision
	v, err = s.Correct(v.ID, "edit", string(opener.ID), "red", "CD", nil, nil, v.History[0].Match.ResultEvent)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.EmptyPlaces) != 0 {
		t.Fatal("eligible loser still marked as closure candidate")
	}
	if _, err = s.CloseEmptyPlace(v.ID, "stale", "CD", old); err == nil {
		t.Fatal("accepted stale forfeit")
	}
	v, err = s.Correct(v.ID, "edit2", string(opener.ID), "red-fusen", "CD", nil, nil, v.History[0].Match.ResultEvent)
	if err != nil {
		t.Fatal(err)
	}
	current := v.EmptyPlaces[0].Decision
	v, err = s.CloseEmptyPlace(v.ID, "close", "CD", current)
	if err != nil {
		t.Fatal(err)
	}
	v, err = s.CloseEmptyPlace(v.ID, "close", "CD", current)
	if err != nil {
		t.Fatal(err)
	}
	// Reopen SQLite with the closure already recorded. Correcting that same
	// opening result should restore its lower place in the pending draw.
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	v, err = s.Correct(v.ID, "after-restart", string(opener.ID), "red", "EF", nil, nil, v.History[0].Match.ResultEvent)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Queue) != 13 {
		t.Fatalf("lost restored bout: %d rows", len(v.Queue))
	}
	v, err = s.Correct(v.ID, "recheck", string(opener.ID), "red-fusen", "EF", nil, nil, v.History[0].Match.ResultEvent)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.EmptyPlaces) != 1 {
		t.Fatal("new signed outcome needs a new review")
	}
	v, err = s.CloseEmptyPlace(v.ID, "new-close", "EF", v.EmptyPlaces[0].Decision)
	if err != nil {
		t.Fatal(err)
	}
	for len(v.History) < 12 {
		var next QueueRow
		for _, r := range v.Queue {
			if r.Ready {
				next = r
				break
			}
		}
		if next.ID == "" {
			t.Fatalf("draw stalled after %d bouts", len(v.History))
		}
		paper(next, "red")
	}
	for _, p := range v.Placements {
		if p.Pending != "" {
			t.Fatalf("unsettled award %+v", p)
		}
	}
}
