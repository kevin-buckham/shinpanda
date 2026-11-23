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
	if m.ResultSource != "paper" || m.Result.Winner != "white" || m.Score != (BoutScore{WhiteIppon: 1}) || !m.OfficialScorecard[0].Torikeshi {
		t.Fatalf("official score = %+v, result = %+v", m.OfficialScorecard, m.Result)
	}
	if m.LiveScore != (BoutScore{RedIppon: 1}) || m.Scorecard[0].Target != "kote" || len(m.Corrections) != 1 {
		t.Fatalf("live score = %+v, corrections = %+v", m.Scorecard, m.Corrections)
	}
	edit := m.Corrections[0]
	if edit.Attribution == nil || edit.Attribution.Actor.UserID != "test-user" || edit.Source != "paper" || edit.Note == "" || edit.Initials != "AB" || edit.Before.Marks[0].Target != "kote" || edit.After.Marks[0].Target != "men" {
		t.Fatalf("audit entry = %+v", edit)
	}
	amend := ResultPayload{MatchID: id, Outcome: RecordedOutcome{Kind: OutcomeHantei, Winner: "white"}, Score: &m.Score}
	if err := apply("main", ResultCorrected, amend, "EF", &m.ResultEvent); err != nil {
		t.Fatal(err)
	}
	if s.Matches[id].ResultSource != "paper" {
		t.Fatal("outcome edit lost source of official score")
	}
	if card := s.Matches[id].OfficialScorecard; len(card) != 2 || !card[0].Torikeshi {
		t.Fatalf("decision edit lost paper marks: %+v", card)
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

func TestAmendExactLiveMark(t *testing.T) {
	s := scorecardFixture()
	apply := func(n uint64, typ EventType, p any, prev *EventID) error {
		b, err := json.Marshal(p)
		if err != nil {
			return err
		}
		return s.matchEvent(Event{ID: EventID{"owner", n}, Operator: "AB", Type: typ, Payload: b, Supersedes: prev}, "main")
	}
	for i, typ := range []EventType{PointAwarded, PointAwarded, HansokuGiven, HansokuGiven} {
		if err := apply(uint64(i+1), typ, ScoreAction{MatchID: "bout", CompetitorID: "red"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	edit := func(n uint64, target EventID, replacement *ScoreMark) {
		t.Helper()
		payload, prev, err := s.Matches["bout"].EditLiveMark(target, replacement)
		if err != nil {
			t.Fatal(err)
		}
		if err := apply(n, ScorecardCorrected, payload, prev); err != nil {
			t.Fatal(err)
		}
	}
	edit(5, EventID{"owner", 2}, &ScoreMark{Kind: PointAwarded, CompetitorID: "red", Torikeshi: true})
	edit(6, EventID{"owner", 4}, nil)
	edit(7, EventID{}, &ScoreMark{Kind: PointAwarded, CompetitorID: "white", Target: "men"})
	m := s.Matches["bout"]
	if m.Scorecard[0].Torikeshi || !m.Scorecard[1].Torikeshi || m.Scorecard[1].Origin != (EventID{"owner", 2}) || m.Scorecard[2].Origin != (EventID{"owner", 3}) || m.Scorecard[3].Origin != (EventID{"owner", 7}) {
		t.Fatalf("amended marks: %+v", m.Scorecard)
	}
	if m.LiveScore != (BoutScore{RedIppon: 1, RedHansoku: 1, WhiteIppon: 1}) || m.Corrections[1].Before.Score.RedHansoku/2 != 1 || m.Corrections[1].After.Score.RedHansoku/2 != 0 || m.Corrections[1].Target != (EventID{"owner", 4}) {
		t.Fatalf("audit: %+v", m.Corrections)
	}
}

func TestEditTranscribedMarkByPosition(t *testing.T) {
	s := scorecardFixture()
	m := s.Matches["bout"]
	m.Scorecard = []ScoreMark{{Kind: PointAwarded, CompetitorID: "red", Target: "men"}, {Kind: PointAwarded, CompetitorID: "red", Target: "men"}}
	m.ScorecardEvent = EventID{"owner", 1}
	revised := ScoreMark{Kind: PointAwarded, CompetitorID: "red", Target: "kote"}
	live, prev, err := m.EditLiveMarkAt(1, &revised)
	if err != nil || *prev != m.ScorecardEvent || (*live.Marks)[0].Target != "men" || (*live.Marks)[1].Target != "kote" {
		t.Fatalf("live edit = %+v %v", live, err)
	}
	m.Result = &MatchResult{}
	m.Outcome = &RecordedOutcome{Kind: OutcomePoints}
	m.OfficialScorecard = m.Scorecard
	m.ResultEvent = EventID{"owner", 2}
	paper, prev, err := m.EditOfficialMarkAt(1, &revised)
	if err != nil || *prev != m.ResultEvent || (*paper.Scorecard)[0].Target != "men" || (*paper.Scorecard)[1].Target != "kote" || m.OfficialScorecard[1].Target != "men" {
		t.Fatalf("paper edit = %+v %v", paper, err)
	}
}

func TestInitialPaperResultSource(t *testing.T) {
	s := scorecardFixture()
	p := ResultPayload{MatchID: "bout", Source: "paper", Outcome: RecordedOutcome{Kind: OutcomePoints}, Score: &BoutScore{RedIppon: 1}}
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	id := EventID{"owner", 1}
	if err := s.matchEvent(Event{ID: id, Type: MatchEnded, Payload: b}, "main"); err != nil {
		t.Fatal(err)
	}
	if s.Matches["bout"].ResultSource != "paper" {
		t.Fatal("missing paper score source")
	}
	if err := s.matchEvent(Event{ID: EventID{"main", 2}, Type: ResultVoided, Payload: b, Operator: "AB", Supersedes: &id}, "main"); err != nil {
		t.Fatal(err)
	}
	if s.Matches["bout"].ResultSource != "" {
		t.Fatal("void preserved result source")
	}
}

func TestUnreportedPaperCorrection(t *testing.T) {
	s := scorecardFixture()
	p := ResultPayload{MatchID: "bout", Source: "paper", Outcome: RecordedOutcome{Kind: OutcomePoints, Winner: "red"}, ScoreUnreported: true}
	for i := range 3 {
		typ := MatchEnded
		var prev *EventID
		if i > 0 {
			typ = ResultCorrected
			id := s.Matches["bout"].ResultEvent
			prev = &id
			p.ScoreUnreported = false
		}
		if i == 2 {
			p.Score = &BoutScore{}
			p.Outcome = RecordedOutcome{Kind: OutcomeHikiwake}
		}
		body, _ := json.Marshal(p)
		if err := s.matchEvent(Event{ID: EventID{"owner", uint64(i + 1)}, Type: typ, Payload: body, Operator: "AA", Supersedes: prev}, "main"); err != nil {
			t.Fatal(err)
		}
		m := s.Matches["bout"]
		if m.Result.ScoreUnreported != (i < 2) || (i < 2 && (m.Result.Winner != "red" || len(m.Result.Flags) > 0)) {
			t.Fatalf("step %d: %+v", i, m.Result)
		}
		if i == 2 && !m.Corrections[1].Before.ScoreUnreported {
			t.Fatal("lost unreported score history")
		}
	}
}
