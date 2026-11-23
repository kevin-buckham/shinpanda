package session

import (
	"slices"
	"testing"

	"github.com/kevin-buckham/shinpanda/internal/core"
)

func TestOpeningPoolPlayoffSurvivesRestartAndSuppliesBothLadders(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	}()
	v, err := s.Create("open", "Club practice")
	if err != nil {
		t.Fatal(err)
	}
	id := v.ID
	_, err = s.Prepare(id, "register", "roster", "", PreparationCommand{Group: "Adults", Names: []string{"Ash", "Birch", "Cedar", "Dove", "Elm"}})
	if err != nil {
		t.Fatal(err)
	}
	v, err = s.Prepare(id, "prepare", "draw", "", PreparationCommand{Group: "Adults", Format: "opening-split"})
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range v.Queue {
		if !q.Ready {
			continue
		}
		winner := "red"
		if q.Stage == "Opening pool" {
			winner = "draw"
		}
		v, err = s.ScheduledPaper(id, "paper/"+string(q.ID), string(q.ID), string(q.RedID), string(q.WhiteID), winner, "AB", core.ResultPayload{Source: "paper", Score: &core.BoutScore{}})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(v.Playoffs) != 1 {
		t.Fatalf("expected tied opening pool: %+v", v.Playoffs)
	}
	choice := v.Playoffs[0].PracticePoolPlacement
	slices.Reverse(choice.Order)
	v, err = s.RankPool(id, "ranked", "CD", choice)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	v, err = s.RankPool(id, "ranked", "CD", choice)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Playoffs) != 1 || v.Playoffs[0].Initials != "CD" || !slices.Equal(v.Playoffs[0].Order, choice.Order) {
		t.Fatal("missing signed playoff order after restart")
	}
	for i, who := range choice.Order {
		fed := false
		for _, q := range v.Queue {
			if q.Stage == "Opening pool" || q.Done {
				continue
			}
			if q.RedID == who || q.WhiteID == who {
				if (q.Stage == "Consolation") == (i > 0) {
					fed = true
				}
			}
		}
		if !fed {
			t.Fatalf("playoff place %d did not reach its ladder", i+1)
		}
	}
}
