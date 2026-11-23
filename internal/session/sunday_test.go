package session

import (
	"fmt"
	"testing"

	"github.com/kevin-buckham/shinpanda/internal/core"
)

func TestSundayDrawAndCorrectionAfterHandoff(t *testing.T) {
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
	view, err := s.Create("new", "Sunday practice")
	if err != nil {
		t.Fatal(err)
	}
	id := view.ID
	for _, group := range []struct {
		label, format string
		size          int
	}{{"Juniors", "round-robin", 5}, {"Adults", "opening-split", 10}} {
		c := PreparationCommand{Group: group.label}
		for i := range group.size {
			c.Names = append(c.Names, fmt.Sprintf("%s %d", group.label, i+1))
		}
		if _, err = s.Prepare(id, "register", "paste-"+group.label, "", c); err != nil {
			t.Fatal(err)
		}
		view, err = s.Prepare(id, "prepare", "draw-"+group.label, "", PreparationCommand{Group: group.label, Format: group.format})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(view.Queue) != 23 || view.Total != 23 || view.Queue[0].Group != "Juniors" {
		t.Fatalf("expected 23 individual bouts, got %d", len(view.Queue))
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	view, err = s.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	first := view.Queue[0]
	var entrant core.PracticeEntry
	for _, p := range view.Roster {
		if p.ID == first.RedID {
			entrant = p
		}
	}
	setStatus := func(status string) {
		t.Helper()
		view, err = s.Prepare(id, "edit", status, entrant.Name, PreparationCommand{EntrantID: entrant.ID, Status: status, Group: entrant.Group})
		if err != nil {
			t.Fatal(err)
		}
	}
	setStatus("waiting")
	for _, q := range view.Queue {
		if q.ID == first.ID && q.Ready {
			t.Fatal("waiting entrant called")
		}
	}
	setStatus("ready")
	view, err = s.Prepare(id, "register", "late-signup", "", PreparationCommand{Group: "Juniors", Names: []string{"Late arrival"}})
	if err != nil {
		t.Fatal(err)
	}
	var late core.EntityID
	for _, p := range view.Roster {
		if p.Name == "Late arrival" {
			late = p.ID
		}
	}
	var opt PlacementOption
	for _, o := range view.Options[string(late)] {
		if o.Kind == core.LatePool {
			opt = o
		}
	}
	view, err = s.Prepare(id, "late", "place", "", PreparationCommand{Group: "Juniors", EntrantID: late, Option: opt})
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Queue) != 28 {
		t.Fatalf("late entrant: %d bouts", len(view.Queue))
	}
	team := PreparationCommand{Group: "Team 1", Format: "team"}
	for _, p := range view.Roster {
		if len(team.RedLine) < 5 {
			team.RedLine = append(team.RedLine, p.ID)
		} else if len(team.WhiteLine) < 5 {
			team.WhiteLine = append(team.WhiteLine, p.ID)
		}
	}
	view, err = s.Prepare(id, "prepare", "team", "", team)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Queue) != 33 {
		t.Fatal("five team positions missing")
	}
	var opening []QueueRow
	for _, q := range view.Queue {
		if q.Group == "Adults" && q.Ready {
			opening = append(opening, q)
		}
	}
	if len(opening) != 5 {
		t.Fatalf("got %d ready opening pairs", len(opening))
	}
	play := func(q QueueRow, key string) {
		t.Helper()
		view, err = s.StartScheduled(id, key, string(q.ID), string(q.RedID), string(q.WhiteID))
		if err != nil {
			t.Fatal(err)
		}
	}
	var firstResult core.EventID
	for i, q := range opening {
		play(q, fmt.Sprintf("call-%d", i))
		_, err = s.Mark(id, fmt.Sprintf("mark-%d", i), string(q.ID), "red", "kote", "AB")
		if err != nil {
			t.Fatal(err)
		}
		view, err = s.Confirm(id, fmt.Sprintf("end-%d", i), string(q.ID), "red", "AB")
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			firstResult = view.History[len(view.History)-1].Match.ResultEvent
		}
	}
	opener := opening[0]
	marks := []core.ScoreMark{{CompetitorID: opener.RedID, Kind: core.PointAwarded, Target: "men"}}
	view, err = s.Correct(id, "marks", string(opener.ID), "red", "CD", nil, &marks, firstResult)
	if err != nil {
		t.Fatal(err)
	}
	var target QueueRow
	var corrected core.EventID
	for _, b := range view.History {
		if b.ID == string(opener.ID) {
			corrected = b.Match.ResultEvent
		}
	}
	// A five-player lower ladder has byes. Choose an opener whose loser plays immediately.
	for _, q := range view.Queue {
		if q.Group == "Adults" && q.Ready && (q.RedID == opener.WhiteID || q.WhiteID == opener.WhiteID) {
			target = q
		}
	}
	if target.ID == "" {
		for _, q := range view.Queue {
			if q.Group != "Adults" || !q.Ready {
				continue
			}
			for _, o := range opening {
				if o.WhiteID == q.RedID {
					target = q
					opener = o
				}
			}
		}
		for _, b := range view.History {
			if b.ID == string(opener.ID) {
				corrected = b.Match.ResultEvent
			}
		}
	}
	if target.ID == "" {
		t.Fatal("no consolation pairing after opening round")
	}
	play(target, "lower")
	view, err = s.Correct(id, "change-winner", string(opener.ID), "white", "EF", nil, nil, corrected)
	if err != nil {
		t.Fatal(err)
	}
	if view.Active == nil || view.Active.Match.RedID != target.RedID || view.Active.Match.WhiteID != target.WhiteID {
		t.Fatal("correction changed the actual competitors")
	}
	for _, q := range view.Queue {
		if q.ID == target.ID && q.Conflict {
			return
		}
	}
	t.Fatal("court did not flag changed feeder")
}

func TestWithdrawAndReviseRemainingAssignments(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	view, err := s.Create("create", "Training")
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"round-robin", "opening-split", "team"} {
		group := format
		names := []string{"One", "Two", "Three", "Four"}
		if format == "team" {
			names = append(names, "Five", "Six", "Seven", "Eight", "Nine", "Ten")
		}
		cmd := PreparationCommand{Group: group, Names: names}
		v, err := s.Prepare(view.ID, "register", "add"+group, "", cmd)
		if err != nil {
			t.Fatal(err)
		}
		var roster []core.PracticeEntry
		for _, p := range v.Roster {
			if p.Group == group {
				roster = append(roster, p)
			}
		}
		cmd.Format = format
		if format == "team" {
			for i, p := range roster {
				if i < 5 {
					cmd.RedLine = append(cmd.RedLine, p.ID)
				} else {
					cmd.WhiteLine = append(cmd.WhiteLine, p.ID)
				}
			}
		}
		v, err = s.Prepare(view.ID, "prepare", "draw"+group, "", cmd)
		if err != nil {
			t.Fatal(err)
		}
		p := roster[0]
		v, err = s.Prepare(view.ID, "edit", "withdraw"+group, p.Name, PreparationCommand{EntrantID: p.ID, Group: group, Status: "withdrawn"})
		if err != nil {
			t.Fatal(err)
		}
		var ids []core.EntityID
		for _, absence := range v.Absences {
			if absence.Group == group {
				ids = absence.IDs
			}
		}
		if len(ids) == 0 {
			t.Fatalf("%s: no remaining assignments offered", format)
		}
		v, err = s.Prepare(view.ID, "absence", "resolve"+group, "", PreparationCommand{Group: group, EntrantID: p.ID, IDs: ids})
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range v.Queue {
			if q.Group == group && (q.RedID == p.ID || q.WhiteID == p.ID) {
				t.Fatalf("%s: withdrawn entrant remains in reporting order", format)
			}
		}
		if v.Completed != 0 {
			t.Fatal("withdrawing an entrant awarded a win")
		}
	}
}

func TestCorrectOpeningBeforeConsolationAndFinishAwards(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	v, err := s.Create("new", "Sunday")
	if err != nil {
		t.Fatal(err)
	}
	id := v.ID
	v, err = s.Prepare(id, "register", "add", "", PreparationCommand{Group: "Adults", Names: []string{"Birch", "Cedar", "Elm", "Fern", "Pine", "Willow", "Alder", "Maple", "Spruce", "Oak"}})
	if err != nil {
		t.Fatal(err)
	}
	v, err = s.Prepare(id, "prepare", "draw", "", PreparationCommand{Group: "Adults", Format: "opening-split"})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 13 {
		var q QueueRow
		for _, r := range v.Queue {
			if r.Ready {
				q = r
				break
			}
		}
		if q.ID == "" {
			t.Fatalf("bout %d missing", i)
		}
		if _, err = s.StartScheduled(id, fmt.Sprint("start", i), string(q.ID), string(q.RedID), string(q.WhiteID)); err != nil {
			t.Fatal(err)
		}
		v, err = s.Paper(id, fmt.Sprint("paper", i), string(q.ID), "red", "AB", nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			v, err = s.Correct(id, "correct", string(q.ID), "white", "CD", nil, nil, v.History[0].Match.ResultEvent)
			if err != nil {
				t.Fatal(err)
			}
			fed := false
			for _, r := range v.Queue {
				if r.Stage == "Consolation" && (r.RedID == q.RedID || r.WhiteID == q.RedID) {
					fed = true
				}
			}
			if !fed {
				t.Fatal("corrected loser did not enter pending consolation")
			}
		}
	}
	placements := map[string]int{}
	for _, p := range v.Placements {
		if p.Pending != "" || p.Name == "" {
			t.Fatalf("unfinished placing: %+v", p)
		}
		placements[p.Label]++
	}
	if placements["Champion"] != 1 || placements["Runner-up"] != 1 || placements["Shared third"] != 2 || placements["Consolation winner"] != 1 {
		t.Fatalf("placings: %v", placements)
	}
}
