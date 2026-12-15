package session

import (
	"fmt"
	"github.com/kevin-buckham/shinpanda/internal/core"
	"testing"
)

func TestBoardQuarterfinalRotationAndReview(t *testing.T) {
	st := core.TournamentState{
		Divisions:   map[core.EntityID]core.Division{"div": {ID: "div", Name: "Adults", PlannedFormat: "single"}},
		Competitors: map[core.EntityID]core.Competitor{},
		Stages:      map[core.EntityID]core.Stage{"stage": {ID: "stage", DivisionID: "div", Kind: core.Elimination}},
		Schedule:    map[core.EntityID]core.ScheduledMatch{},
		Matches:     map[core.EntityID]core.Match{},
	}
	for i := 1; i <= 4; i++ {
		id := core.EntityID(fmt.Sprintf("q%d", i))
		red, white := id+"r", id+"w"
		for _, p := range []core.EntityID{red, white} {
			st.Competitors[p] = core.Competitor{ID: p, Name: core.Name{Full: "Same"}, DivisionGroup: "Adults"}
		}
		st.Schedule[id] = core.ScheduledMatch{ScheduledMatchDefinition: core.ScheduledMatchDefinition{ID: id, StageID: "stage", Round: 1, Position: i, Red: core.ScheduleSlot{CompetitorID: red}, White: core.ScheduleSlot{CompetitorID: white}}, BoutParticipants: core.BoutParticipants{RedID: red, WhiteID: white}}
	}
	st.Matches["q3"] = core.Match{ID: "q3", StageID: "stage", Round: 1, RedID: "q3r", WhiteID: "q3w", Started: true, StartEvent: core.EventID{Device: "court", Seq: 23}, StartHLC: core.HLC{Wall: 1000}}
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

func TestEliminationRoundLabelsWithByes(t *testing.T) {
	for _, tc := range []struct {
		entrants int
		wantR1   string
		qfRound  int
		sfRound  int
		finRound int
	}{
		{entrants: 12, wantR1: "Round 1 · Bout", qfRound: 2, sfRound: 3, finRound: 4},
		{entrants: 20, wantR1: "Round 1 · Bout", qfRound: 3, sfRound: 4, finRound: 5},
	} {
		t.Run(fmt.Sprintf("%d-entrants", tc.entrants), func(t *testing.T) {
			s, err := Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = s.Close() })
			v, err := s.Create("c", "Bracket")
			if err != nil {
				t.Fatal(err)
			}
			names := make([]string, tc.entrants)
			for i := range names {
				names[i] = fmt.Sprintf("Player %02d", i+1)
			}
			if _, err = s.Prepare(v.ID, "register", "reg", "", PreparationCommand{Group: "Adults", Names: names}); err != nil {
				t.Fatal(err)
			}
			v, err = s.Prepare(v.ID, "prepare", "draw", "", PreparationCommand{Group: "Adults", Format: "single"})
			if err != nil {
				t.Fatal(err)
			}
			r1Count, qfCount, sfCount, finCount := 0, 0, 0, 0
			for _, row := range v.Queue {
				switch row.Round {
				case 1:
					r1Count++
					if len(row.Label) < len(tc.wantR1) || row.Label[:len(tc.wantR1)] != tc.wantR1 {
						t.Fatalf("round 1 bout mislabeled %q (expected prefix %q)", row.Label, tc.wantR1)
					}
				case tc.qfRound:
					qfCount++
					if len(row.Label) < len("Quarterfinal") || row.Label[:len("Quarterfinal")] != "Quarterfinal" {
						t.Fatalf("quarterfinal round %d mislabeled %q", row.Round, row.Label)
					}
				case tc.sfRound:
					sfCount++
					if len(row.Label) < len("Semifinal") || row.Label[:len("Semifinal")] != "Semifinal" {
						t.Fatalf("semifinal round %d mislabeled %q", row.Round, row.Label)
					}
				case tc.finRound:
					finCount++
					if row.Label != "Final" {
						t.Fatalf("final round %d mislabeled %q", row.Round, row.Label)
					}
				}
			}
			if r1Count != 4 || qfCount != 4 || sfCount != 2 || finCount != 1 {
				t.Fatalf("unexpected round counts: r1=%d qf=%d sf=%d fin=%d", r1Count, qfCount, sfCount, finCount)
			}
		})
	}
}

func TestBoardQueueRotationUsesHLCNotRawSeq(t *testing.T) {
	st := core.TournamentState{
		Divisions:   map[core.EntityID]core.Division{"div": {ID: "div", Name: "Adults", PlannedFormat: "single"}},
		Competitors: map[core.EntityID]core.Competitor{},
		Stages:      map[core.EntityID]core.Stage{"stage": {ID: "stage", DivisionID: "div", Kind: core.Elimination}},
		Schedule:    map[core.EntityID]core.ScheduledMatch{},
		Matches:     map[core.EntityID]core.Match{},
	}
	for i := 1; i <= 4; i++ {
		id := core.EntityID(fmt.Sprintf("q%d", i))
		red, white := id+"r", id+"w"
		for _, p := range []core.EntityID{red, white} {
			st.Competitors[p] = core.Competitor{ID: p, Name: core.Name{Full: string(p)}, DivisionGroup: "Adults"}
		}
		st.Schedule[id] = core.ScheduledMatch{
			ScheduledMatchDefinition: core.ScheduledMatchDefinition{
				ID: id, StageID: "stage", Round: 1, Position: i,
				Red: core.ScheduleSlot{CompetitorID: red}, White: core.ScheduleSlot{CompetitorID: white},
			},
			BoutParticipants: core.BoutParticipants{RedID: red, WhiteID: white},
		}
	}
	// q1 started earlier on dev-1 with high Seq=50; q3 started LATER on recovered dev-2 with Seq=1.
	st.Matches["q1"] = core.Match{ID: "q1", StageID: "stage", Round: 1, RedID: "q1r", WhiteID: "q1w", Started: true, StartEvent: core.EventID{Device: "dev-1", Seq: 50}, StartHLC: core.HLC{Wall: 1000}}
	st.Matches["q3"] = core.Match{ID: "q3", StageID: "stage", Round: 1, RedID: "q3r", WhiteID: "q3w", Started: true, StartEvent: core.EventID{Device: "dev-2", Seq: 1}, StartHLC: core.HLC{Wall: 2000}}
	b := boardFor(st)
	var ready []core.EntityID
	for _, r := range b.Queue {
		if r.Ready {
			ready = append(ready, r.ID)
		}
	}
	// Because q3 started most recently by HLC, rotation puts q4 next, then q2.
	if fmt.Sprint(ready) != "[q4 q2]" {
		t.Fatalf("expected HLC rotation [q4 q2], got %v", ready)
	}
}

func TestLatePlayInRoundZeroIsReadyAndLabeledPlayIn(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	v, err := s.Create("playin", "Play-in test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Prepare(v.ID, "register", "reg", "", PreparationCommand{Group: "Adults", Names: []string{"A", "B", "C", "D"}}); err != nil {
		t.Fatal(err)
	}
	v, err = s.Prepare(v.ID, "prepare", "draw", "", PreparationCommand{Group: "Adults", Format: "single"})
	if err != nil {
		t.Fatal(err)
	}
	v, err = s.Prepare(v.ID, "register", "late", "", PreparationCommand{Group: "Adults", Names: []string{"Late E"}})
	if err != nil {
		t.Fatal(err)
	}
	late := v.Roster[len(v.Roster)-1]
	var opt PlacementOption
	for _, o := range v.Options[string(late.ID)] {
		if o.Kind == core.LatePlayIn {
			opt = o
			break
		}
	}
	if opt.Kind != core.LatePlayIn {
		t.Fatalf("expected LatePlayIn option, got %+v", v.Options[string(late.ID)])
	}
	v, err = s.Prepare(v.ID, "late", "place-playin", "", PreparationCommand{EntrantID: late.ID, Option: opt})
	if err != nil {
		t.Fatal(err)
	}
	foundPlayIn := false
	for _, row := range v.Queue {
		if row.Round == 0 {
			foundPlayIn = true
			if !row.Ready {
				t.Fatalf("Round 0 play-in bout was deadlocked (Ready=false): %+v", row)
			}
			if row.Label != "Play-in" {
				t.Fatalf("expected Play-in label, got %q", row.Label)
			}
		}
	}
	if !foundPlayIn {
		t.Fatal("Round 0 play-in bout missing from queue")
	}
}
