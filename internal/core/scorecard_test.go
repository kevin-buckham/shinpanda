package core

import (
	"encoding/json"
	"testing"
)

func scorecardFixture() TournamentState {
	return TournamentState{
		Courts:    map[EntityID]Court{"court": {DeviceID: "owner"}},
		Matches:   map[EntityID]Match{"bout": {ID: "bout", CourtID: "court", RedID: "red", WhiteID: "white", StageID: "stage"}},
		Stages:    map[EntityID]Stage{"stage": {DivisionID: "division"}},
		Divisions: map[EntityID]Division{},
	}
}

func TestPaperScorecard(t *testing.T) {
	const id EntityID = "bout"
	s := scorecardFixture()
	seq := uint64(0)
	apply := func(device DeviceID, typ EventType, body any, initials string, prev *EventID) error {
		seq++
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		return s.matchEvent(Event{ID: EventID{device, seq}, Type: typ, Payload: b, Operator: initials, Supersedes: prev, Attribution: &Attribution{Actor: PersonReference{UserID: "test-user"}}}, "main")
	}
	p := ScoreAction{MatchID: id, CompetitorID: "red", Target: "kote"}
	if err := apply("owner", PointAwarded, p, "", nil); err != nil {
		t.Fatal(err)
	}
	if err := apply("owner", MatchEnded, ResultPayload{MatchID: id, Outcome: RecordedOutcome{Kind: OutcomePoints}}, "", nil); err != nil {
		t.Fatal(err)
	}
	before := s.Matches[id]
	marks := []ScoreMark{{Kind: PointAwarded, CompetitorID: "red", Target: "men", Torikeshi: true}, {Kind: PointAwarded, CompetitorID: "white", Target: "do"}}
	fix := ResultPayload{Source: "paper", Note: "Referee waved off the first point", MatchID: id, Outcome: RecordedOutcome{Kind: OutcomePoints}, Scorecard: &marks}
	for _, invalid := range []struct {
		device   DeviceID
		initials string
	}{{"other", "AB"}, {"main", "  "}} {
		if err := apply(invalid.device, ResultCorrected, fix, invalid.initials, &before.ResultEvent); err == nil {
			t.Fatal("accepted unauthorized correction")
		}
	}
	if err := apply("main", ResultCorrected, fix, "AB", &before.ResultEvent); err != nil {
		t.Fatal(err)
	}
	m := s.Matches[id]
	if m.Result.Winner != "white" || m.Score != (BoutScore{WhiteIppon: 1}) || !m.OfficialScorecard[0].Torikeshi {
		t.Fatalf("official score = %+v, result = %+v", m.OfficialScorecard, m.Result)
	}
	if m.LiveScore != (BoutScore{RedIppon: 1}) || m.Scorecard[0].Target != "kote" || len(m.Corrections) != 1 {
		t.Fatalf("live score = %+v, corrections = %+v", m.Scorecard, m.Corrections)
	}
	edit := m.Corrections[0]
	if edit.Attribution == nil || edit.Attribution.Actor.UserID != "test-user" || edit.Source != "paper" || edit.Note == "" || edit.Initials != "AB" || edit.Before.Marks[0].Target != "kote" || edit.After.Marks[0].Target != "men" {
		t.Fatalf("audit entry = %+v", edit)
	}
	if err := apply("owner", ResultCorrected, fix, "CD", &before.ResultEvent); err == nil {
		t.Fatal("accepted stale paper")
	}
}

func TestPreparedBoutRulesSurviveEarlierEdit(t *testing.T) {
	s := scorecardFixture()
	b, err := s.PrepareMatchPayload(Fusen, ResultPayload{MatchID: "bout", Outcome: RecordedOutcome{Kind: OutcomeFusen, Affected: "white"}}, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	one := 1
	s.Divisions["division"] = Division{Rules: RuleOverride{FusenIppon: &one}}
	if err := s.matchEvent(Event{ID: EventID{"owner", 1}, Type: Fusen, Payload: b}, "main"); err != nil {
		t.Fatal(err)
	}
	if got := s.Matches["bout"].Result.RedIppon; got != 2 {
		t.Fatalf("replayed fusen = %d", got)
	}
}

func TestLiveCorrectionSupersedesLatestCard(t *testing.T) {
	s := scorecardFixture()
	apply := func(id uint64, t EventType, p any, prev *EventID) error {
		b, err := json.Marshal(p)
		if err != nil {
			return err
		}
		return s.matchEvent(Event{ID: EventID{"owner", id}, Type: t, Payload: b, Operator: "AB", Supersedes: prev}, "main")
	}
	if err := apply(1, HansokuGiven, ScoreAction{MatchID: "bout", CompetitorID: "red"}, nil); err != nil {
		t.Fatal(err)
	}
	original := s.Matches["bout"].ScorecardEvent
	marks := []ScoreMark{{Kind: PointAwarded, Target: "men", CompetitorID: "red"}}
	fix := ScorecardEdit{MatchID: "bout", Marks: &marks}
	if err := apply(2, ScorecardCorrected, fix, &original); err != nil {
		t.Fatal(err)
	}
	if err := apply(3, ScorecardCorrected, fix, &original); err == nil {
		t.Fatal("accepted stale card")
	}
	m := s.Matches["bout"]
	if m.LiveScore != (BoutScore{RedIppon: 1}) || m.Corrections[0].Before.Marks[0].Kind != HansokuGiven {
		t.Fatalf("edited scorecard = %+v", m)
	}
}

func TestAuthorRejectsUnattributedCorrection(t *testing.T) {
	a := NewAuthor("court", signingTestKey(1), 0, NewClock(HLC{}))
	prev := EventID{"court", 1}
	for _, typ := range []EventType{ScorecardCorrected, ResultCorrected, ResultVoided, MatchEnded} {
		if _, err := a.New(typ, MatchRef{"bout"}, "  ", &prev, 1); err == nil {
			t.Errorf("accepted %s without initials", typ)
		}
	}
}

func TestRecordedRulesAfterLegacyStart(t *testing.T) {
	s := scorecardFixture()
	start := Event{ID: EventID{"owner", 1}, Type: MatchStarted, Payload: json.RawMessage(`{"match_id":"bout"}`)}
	if err := s.matchEvent(start, "main"); err != nil {
		t.Fatal(err)
	}
	p, err := s.PrepareMatchPayload(Fusen, ResultPayload{MatchID: "bout", Outcome: RecordedOutcome{Kind: OutcomeFusen, Affected: "white"}}, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	s = scorecardFixture()
	one := 1
	s.Divisions["division"] = Division{Rules: RuleOverride{FusenIppon: &one}}
	if err := s.matchEvent(start, "main"); err != nil {
		t.Fatal(err)
	}
	if err := s.matchEvent(Event{ID: EventID{"owner", 2}, Type: Fusen, Payload: p}, "main"); err != nil {
		t.Fatal(err)
	}
	if got := s.Matches["bout"].Result.RedIppon; got != 2 {
		t.Fatalf("signed rules after legacy start gave %d", got)
	}
}
