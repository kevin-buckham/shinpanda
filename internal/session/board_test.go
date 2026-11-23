package session

import (
	"fmt"
	"github.com/kevin-buckham/shinpanda/internal/core"
	"testing"
)

func TestBoardQuarterfinalRotationAndReview(t *testing.T) {
	st := core.TournamentState{PracticeActivities: []core.PracticeActivity{{ID: "div", Group: "Adults", Format: "single"}}, Competitors: map[core.EntityID]core.Competitor{}, Stages: map[core.EntityID]core.Stage{"stage": {ID: "stage", DivisionID: "div", Kind: core.Elimination}}, Schedule: map[core.EntityID]core.ScheduledMatch{}, Matches: map[core.EntityID]core.Match{}}
	for i := 1; i <= 4; i++ {
		id := core.EntityID(fmt.Sprintf("q%d", i))
		red, white := id+"r", id+"w"
		for _, p := range []core.EntityID{red, white} {
			st.Competitors[p] = core.Competitor{ID: p, Name: core.Name{Full: "Same"}, PracticeGroup: "Adults"}
		}
		st.Schedule[id] = core.ScheduledMatch{ScheduledMatchDefinition: core.ScheduledMatchDefinition{ID: id, StageID: "stage", Round: 1, Position: i, Red: core.ScheduleSlot{CompetitorID: red}, White: core.ScheduleSlot{CompetitorID: white}}, BoutParticipants: core.BoutParticipants{RedID: red, WhiteID: white}}
	}
	st.Matches["q3"] = core.Match{ID: "q3", StageID: "stage", Round: 1, RedID: "q3r", WhiteID: "q3w", Started: true, StartEvent: core.EventID{Device: "court", Seq: 23}}
	b := boardFor(st)
	var ready []core.EntityID
	for _, r := range b.Queue {
		if r.Ready {
			ready = append(ready, r.ID)
		}
		if r.Red == r.White {
			t.Fatal("ambiguous names")
		}
	}
	if fmt.Sprint(ready) != "[q4 q1 q2]" {
		t.Fatalf("order %v", ready)
	}
}

func TestBoardPoolAndLatePlacement(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	v, err := s.Create("practice", "Friday")
	if err != nil {
		t.Fatal(err)
	}
	v, err = s.Prepare(v.ID, "register", "juniors", "", PreparationCommand{Group: "Juniors", Names: []string{"Kai", "Mira", "Tavi", "Sol", "Rain"}})
	if err != nil {
		t.Fatal(err)
	}
	v, err = s.Prepare(v.ID, "prepare", "draw", "", PreparationCommand{Group: "Juniors", Format: "round-robin"})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Queue) != 10 || len(v.Placements) != 5 {
		t.Fatalf("queue=%d placements=%v", len(v.Queue), v.Placements)
	}
	v, err = s.Prepare(v.ID, "register", "sixth", "", PreparationCommand{Group: "Juniors", Names: []string{"Ara"}})
	if err != nil {
		t.Fatal(err)
	}
	late := v.Roster[len(v.Roster)-1]
	options := v.Options[string(late.ID)]
	if late.Name != "Ara" || len(options) == 0 || options[0].Kind != core.LatePool {
		t.Fatalf("entrant %+v options %+v", late, options)
	}
	v, err = s.Prepare(v.ID, "late", "place", "", PreparationCommand{EntrantID: late.ID, Option: options[0]})
	if err != nil {
		t.Fatal(err)
	}
	if v.Activities[0].Count != 15 || len(v.Placements) != 6 {
		t.Fatalf("activity=%v placements=%v", v.Activities, v.Placements)
	}
}
