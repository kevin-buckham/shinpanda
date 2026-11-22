package core

import (
	"slices"
	"testing"
)

func TestDivisionReportingOrder(t *testing.T) {
	s := lateFixture(Elimination)
	main, division, consolation := lateID(10), lateID(12), lateID(15)
	s.Stages[consolation] = Stage{ID: consolation, Kind: Elimination, DivisionID: division, ConsolationOf: main}
	person := func(i int) ScheduleSlot { return ScheduleSlot{CompetitorID: lateID(i)} }
	add := func(id, stage EntityID, round int, red, white ScheduleSlot) {
		s.Schedule[id] = ScheduledMatch{ScheduledMatchDefinition: ScheduledMatchDefinition{ID: id, StageID: stage, CourtID: lateID(11), Round: round, Red: red, White: white}}
	}
	add("a", main, 1, person(1), person(2))
	add("b", main, 1, person(3), person(4))
	add("bye", main, 1, person(5), ScheduleSlot{Bye: true})
	add("c", main, 2, ScheduleSlot{WinnerOf: "a"}, ScheduleSlot{WinnerOf: "bye"})
	add("d", consolation, 1, ScheduleSlot{FirstLossOf: "a"}, ScheduleSlot{FirstLossOf: "b"})
	add("e", consolation, 2, ScheduleSlot{WinnerOf: "d"}, ScheduleSlot{FirstLossOf: "c"})
	s.refreshSchedule(EventID{})
	finish := func(id EntityID, winner int) {
		p := s.Schedule[id]
		s.Matches[id] = Match{ID: id, StageID: p.StageID, CourtID: p.CourtID, Round: p.Round, RedID: p.RedID, WhiteID: p.WhiteID, Result: &MatchResult{Winner: lateID(winner)}, Outcome: &RecordedOutcome{}}
		s.refreshSchedule(EventID{})
	}
	check := func(want ...EntityID) map[EntityID]ReportingBout {
		t.Helper()
		rows := s.DivisionReportingOrder(division)
		var ids, ready []EntityID
		byID := map[EntityID]ReportingBout{}
		for _, row := range rows {
			byID[row.ID] = row
			ids = append(ids, row.ID)
			if row.ReadyToCall {
				ready = append(ready, row.ID)
			}
		}
		if !slices.Equal(ids, []EntityID{"a", "b", "bye", "d", "c", "e"}) || !slices.Equal(ready, want) {
			t.Fatalf("order %v, ready %v, want ready %v", ids, ready, want)
		}
		return byID
	}
	check("a", "b")
	finish("a", 1)
	d := check("b")["d"]
	if d.RedID != lateID(2) || d.WhiteID != "" {
		t.Fatal(d)
	}
	finish("b", 3)
	check("d")
	finish("a", 2)
	if got := check("d")["d"].RedID; got != lateID(1) {
		t.Fatal(got)
	}
	finish("d", 1)
	check("c")
	finish("c", 2)
	if got := check("e")["e"].WhiteID; got != lateID(5) {
		t.Fatal(got)
	}
}

func TestDivisionReportingOrderPreservesPrintedDrawAndIndependentStages(t *testing.T) {
	s := lateFixture(Elimination)
	main, division, court := lateID(10), lateID(12), lateID(11)
	draw := eliminationDraw(main, court, []EntityID{lateID(1), lateID(2), lateID(3), lateID(4), lateID(5), lateID(6)})
	for _, p := range draw {
		s.Schedule[p.ID] = ScheduledMatch{ScheduledMatchDefinition: p}
	}
	s.refreshSchedule(EventID{})
	// A semifinal can already have both of its entrants when another first-round bout remains.
	first := s.Schedule[draw[1].ID]
	s.Matches[first.ID] = Match{ID: first.ID, StageID: main, CourtID: court, Round: first.Round, RedID: first.RedID, WhiteID: first.WhiteID, Result: &MatchResult{Winner: first.RedID}}
	s.refreshSchedule(EventID{})
	rows := s.DivisionReportingOrder(division)
	if len(rows) != len(draw) {
		t.Fatal(rows)
	}
	for i, row := range rows {
		if row.ID != draw[i].ID || row.Position != draw[i].Position {
			t.Fatal(i, row)
		}
	}
	if !rows[4].ReadyToCall {
		t.Fatal("independent stage lost its ready semifinal")
	}
	s.Stages["secondary"] = Stage{ID: "secondary", Kind: Elimination, DivisionID: division, ConsolationOf: main}
	s.Schedule["wait"] = ScheduledMatch{ScheduledMatchDefinition: ScheduledMatchDefinition{ID: "wait", StageID: "secondary", Round: 1, Red: ScheduleSlot{FirstLossOf: first.ID}, White: ScheduleSlot{FirstLossOf: draw[3].ID}}}
	s.Stages["pool"] = Stage{ID: "pool", Kind: RoundRobin, DivisionID: division}
	s.Matches["unrelated"] = Match{ID: "unrelated", StageID: "pool", CourtID: court, RedID: lateID(2), WhiteID: lateID(6)}
	s.Stages["other"] = Stage{ID: "other", Kind: Elimination, DivisionID: "different"}
	s.Matches["foreign"] = Match{ID: "foreign", StageID: "other", CourtID: court, RedID: lateID(2), WhiteID: lateID(6)}
	for _, row := range s.DivisionReportingOrder(division) {
		switch row.ID {
		case "foreign":
			t.Fatal("other division leaked")
		case "unrelated":
			if !row.ReadyToCall {
				t.Fatal("unrelated stage blocked")
			}
		case draw[4].ID:
			if row.ReadyToCall {
				t.Fatal("unfinished round one allowed a main semifinal")
			}
		}
	}
}

func TestReportingOrderRetainsCalledBoutOnItsCurrentCourt(t *testing.T) {
	s := lateFixture(Elimination)
	main, division := lateID(10), lateID(12)
	otherCourt := lateID(50)
	initial := ScheduledMatchDefinition{ID: "opening", StageID: main, CourtID: lateID(11), Round: 1, Red: ScheduleSlot{CompetitorID: lateID(1)}, White: ScheduleSlot{CompetitorID: lateID(2)}}
	s.Schedule[initial.ID] = ScheduledMatch{ScheduledMatchDefinition: initial}
	s.Matches[initial.ID] = Match{ID: initial.ID, StageID: main, CourtID: otherCourt, Round: 1, RedID: lateID(1), WhiteID: lateID(2), Called: true}
	s.refreshSchedule(EventID{})
	rows := s.DivisionReportingOrder(division)
	if len(rows) != 1 || rows[0].ID != initial.ID || rows[0].CourtID != otherCourt || !rows[0].Called || rows[0].ReadyToCall {
		t.Fatal(rows)
	}
}
