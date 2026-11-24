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

func TestPracticeDivisionDurationPreservesOtherDivisions(t *testing.T) {
	formalSeconds := 300
	s := TournamentState{
		Divisions: map[EntityID]Division{
			"formal":   {ID: "formal", Rules: RuleOverride{DurationSeconds: &formalSeconds}},
			"activity": {ID: "activity"},
		},
		PracticeActivities: []PracticeActivity{{ID: "activity", Group: "Kyu"}},
	}
	e := Event{Type: PracticeDivisionChanged, Payload: []byte(`{"group":"Kyu","minutes":4}`)}
	if err := s.practiceEvent(e); err != nil {
		t.Fatal(err)
	}
	if got := *s.Divisions["formal"].Rules.DurationSeconds; got != 300 {
		t.Fatalf("formal duration = %d", got)
	}
	if got := *s.Divisions["activity"].Rules.DurationSeconds; got != 240 {
		t.Fatalf("practice duration = %d", got)
	}
}

func TestPracticeSettingsPreserveFormalDivisionRules(t *testing.T) {
	seconds := 300
	s := TournamentState{Divisions: map[EntityID]Division{"formal": {ID: "formal", Rules: RuleOverride{DurationSeconds: &seconds}}, "quick": {ID: "quick"}}, Courts: map[EntityID]Court{"court": {ID: "court"}}}
	e := Event{Type: PracticeSettingsChanged, Payload: []byte(`{"courtID":"court","quickDivisionID":"quick","date":"2026-11-23","name":"Weekend","court":"West","timing":{"minutes":3,"budget":60}}`)}
	if err := s.practiceEvent(e); err != nil {
		t.Fatal(err)
	}
	if got := *s.Divisions["formal"].Rules.DurationSeconds; got != 300 {
		t.Fatalf("formal duration = %d", got)
	}
	if got := *s.Divisions["quick"].Rules.DurationSeconds; got != 180 {
		t.Fatalf("quick duration = %d", got)
	}
}
