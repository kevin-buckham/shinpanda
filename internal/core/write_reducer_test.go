package core

import (
	"reflect"
	"strconv"
	"testing"
)

func TestWriteReducerMatchesReplayAndOwnsReceipt(t *testing.T) {
	key, pub := logTestKey(3)
	keys := KeyRing{"main": pub}
	log := NewLog(keys)
	r := NewWriteReducer(NewLog(keys), "main")
	a := NewAuthor("main", key, 0, NewClock(HLC{}))
	court, division, stage := drawID(2), drawID(3), drawID(4)
	red, white, match := drawID(5), drawID(6), drawID(7)
	var official EventID
	for i, input := range []struct {
		kind EventType
		body any
	}{
		{TournamentCreated, Tournament{ID: "00000000-0000-4000-8000-000000000001", Name: "Practice"}},
		{CourtDefined, Court{ID: court, Name: "A", DeviceID: "main"}},
		{DivisionDefined, Division{ID: division, Name: "Practice", CourtID: court}},
		{StageDefined, Stage{ID: stage, Name: "Open", DivisionID: division, Kind: FreeMatches}},
		{CompetitorRegistered, Competitor{ID: red, Name: Name{Full: "Red", Nafuda: "Red"}}},
		{CompetitorRegistered, Competitor{ID: white, Name: Name{Full: "White", Nafuda: "White"}}},
		{MatchDefined, MatchDefinition{ID: match, StageID: stage, RedID: red, WhiteID: white}},
		{PointAwarded, ScoreAction{MatchID: match, CompetitorID: red, Target: "men"}},
		{MatchEnded, ResultPayload{MatchID: match, Outcome: RecordedOutcome{Kind: OutcomePoints}}},
		{ResultCorrected, ResultPayload{MatchID: match, Outcome: RecordedOutcome{Kind: OutcomeHikiwake}, Score: &BoutScore{}, Source: "paper"}},
		{Note, "signed court note"},
	} {
		var target *EventID
		if input.kind == ResultCorrected {
			target = &official
		}
		body, err := r.Prepare(input.kind, input.body, "RB", target)
		if err != nil {
			t.Fatal(err)
		}
		want, err := PrepareTournamentEvent(log, "main", input.kind, input.body, "RB", target)
		if err != nil || !reflect.DeepEqual(body, want) {
			t.Fatalf("%s preparation differs from replay: %v", input.kind, err)
		}
		e, err := a.New(input.kind, body, "RB", target, int64(i+1))
		if err != nil {
			t.Fatal(err)
		}
		e.Request = &RequestReceipt{ID: strconv.Itoa(i + 1)}
		e = Sign(e, key)
		if err := r.Admit(e); err != nil {
			t.Fatal(err)
		}
		requireLogAdd(t, log, e, Added)
		if input.kind == MatchEnded {
			official = e.ID
		}
		var touched []EntityID
		if err := r.VisitChangedMatches(func(m Match) error {
			touched = append(touched, m.ID)
			if len(m.Scorecard) > 0 {
				m.Scorecard[0].Target = "mutated"
			}
			if m.Rules != nil {
				m.Rules.IpponToWin = 77
			}
			if m.Result != nil {
				m.Result.Winner = ""
			}
			if len(m.Corrections) > 0 {
				m.Corrections[0].Before.Marks[0].Target = "mutated"
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if expected := input.kind == MatchDefined || needsMatchContext(input.kind); expected != reflect.DeepEqual(touched, []EntityID{match}) {
			t.Fatalf("%s touched %v", input.kind, touched)
		}
		if !reflect.DeepEqual(r.tournament, FoldTournament(log, "main")) || r.MaxHLC() != log.MaxHLC() {
			t.Fatal("incremental projection differs from replay")
		}
		got, ok := r.AppliedRequest(e.Request.ID)
		if !ok || !got.SameContent(e) {
			t.Fatal("missing applied event")
		}
		got.Payload[0]++
		e.Payload[0]++
		again, _ := r.AppliedRequest(e.Request.ID)
		if err := Verify(again, pub); err != nil {
			t.Fatal(err)
		}
	}
}
