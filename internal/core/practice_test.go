package core

import "testing"

func TestPracticeOpeningSplitProducesThirteenBouts(t *testing.T) {
	s := FoldTournament(NewLog(nil), "main")
	court := drawEntityID("", "court", 0, 0)
	s.Tournament.ID = court
	s.Courts[court] = Court{ID: court, DeviceID: "main"}
	ids := make([]EntityID, 10)
	for i := range ids {
		ids[i] = drawEntityID(court, "entrant", 0, i)
		s.Competitors[ids[i]] = Competitor{ID: ids[i]}
	}
	a := PracticeActivity{ID: drawEntityID(court, "division", 0, 0), CourtID: court, Group: "Adults", Format: "opening-split", Entrants: ids}
	if err := s.preparePractice(a); err != nil {
		t.Fatal(err)
	}
	rows := s.DivisionReportingOrder(a.ID)
	if len(rows) != 13 {
		t.Fatalf("expected 13 bouts, got %d", len(rows))
	}
	for i := range 5 {
		if !rows[i].ReadyToCall {
			t.Fatalf("opening bout %d blocked", i)
		}
	}
	if s.Stages[rows[5].StageID].ConsolationOf == "" {
		t.Fatal("opening losers missing from reporting order")
	}
}
