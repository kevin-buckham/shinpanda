package core

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func drawID(n int) EntityID { return EntityID(fmt.Sprintf("00000000-0000-4000-8000-%012d", n)) }

func TestBracket37Golden(t *testing.T) {
	priv, pub := logTestKey(13)
	log := NewLog(KeyRing{"main": pub})
	author := NewAuthor("main", priv, 0, NewClock(HLC{}))
	seq := int64(0)
	add := func(typ EventType, p any) {
		t.Helper()
		seq++
		e, err := author.New(typ, p, "", nil, seq)
		if err != nil {
			t.Fatal(err)
		}
		requireLogAdd(t, log, e, Added)
	}
	stage, div, court := drawID(100), drawID(101), drawID(102)
	add(TournamentCreated, Tournament{ID: drawID(103), Name: "Fictional cup"})
	add(CourtDefined, Court{ID: court, DeviceID: "main", Name: "Court A"})
	add(DivisionDefined, Division{ID: div, Name: "Open", CourtID: court})
	var roster []EntityID
	for i := 1; i <= 37; i++ {
		id := drawID(i)
		roster = append(roster, id)
		add(CompetitorRegistered, Competitor{ID: id, Name: Name{Full: "Example", Nafuda: "Example"}})
	}
	add(StageDefined, Stage{ID: stage, Name: "Ladder", Kind: Elimination, DivisionID: div, CompetitorIDs: roster})
	add(BracketGenerated, DrawDefinition{StageID: stage, Seed: 37, Seeds: roster[:2]})
	s := FoldTournament(log, "main")
	if len(s.Diagnostics) != 0 || len(s.Schedule) != 63 || len(s.Matches) != 0 {
		t.Fatalf("schedule=%d matches=%d diagnostics=%v", len(s.Schedule), len(s.Matches), s.Diagnostics)
	}
	replay := NewLog(KeyRing{"main": pub})
	events := log.Ordered()
	slices.Reverse(events)
	for _, e := range events {
		requireLogAdd(t, replay, e, Added)
	}
	if !reflect.DeepEqual(s, FoldTournament(replay, "main")) {
		t.Fatal("reordered draw diverged")
	}
	slots := func(p ScheduleSlot) string {
		if p.Bye {
			return "bye"
		}
		if p.WinnerOf != "" {
			return "winner " + string(p.WinnerOf)
		}
		return string(p.CompetitorID)
	}
	var lines []string
	byes := 0
	for _, m := range s.Schedule {
		if m.Red.Bye || m.White.Bye {
			byes++
		}
		lines = append(lines, fmt.Sprintf("%d %s %s / %s", m.Round, m.ID, slots(m.Red), slots(m.White)))
	}
	if byes != 27 {
		t.Fatalf("byes=%d", byes)
	}
	slices.Sort(lines)
	got := strings.Join(lines, "\n") + "\n"
	want, err := os.ReadFile("testdata/bracket37.golden")
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Fatalf("bracket differs:\n%s", got)
	}
	// Play the same fixture to completion through the court's signed path.
	// The first seed stays on the red side and wins each bout in this scenario.
	var final EntityID
	for round := 1; round <= 6; round++ {
		for _, mid := range s.StageQueue(stage) {
			m := s.Schedule[mid]
			if m.Round != round {
				continue // A bye may make a later-round bout ready immediately.
			}
			p := ResultPayload{MatchID: mid, Score: &BoutScore{RedIppon: 2}, Outcome: RecordedOutcome{Kind: OutcomePoints}}
			raw, err := s.PrepareMatchPayload(MatchEnded, p, "AB", nil)
			if err != nil {
				t.Fatal(err)
			}
			add(MatchEnded, raw)
			if round == 6 {
				final = mid
			}
		}
		s = FoldTournament(log, "main")
	}
	if len(s.Diagnostics) != 0 || len(s.Matches) != 36 || s.Matches[final].Result == nil || s.Matches[final].Result.Winner != roster[0] || len(s.StageQueue(stage)) != 0 {
		t.Fatalf("completed 37-person ladder: bouts=%d final=%+v diagnostics=%v", len(s.Matches), s.Matches[final], s.Diagnostics)
	}
}

func TestPoolDrawAndRankFeed(t *testing.T) {
	roster := []EntityID{drawID(1), drawID(2), drawID(3), drawID(4), drawID(5)}
	stage, div, court := drawID(100), drawID(101), drawID(102)
	s := TournamentState{Stages: map[EntityID]Stage{stage: {ID: stage, DivisionID: div, Kind: RoundRobin, CompetitorIDs: roster}}, Divisions: map[EntityID]Division{div: {ID: div, CourtID: court}}, Courts: map[EntityID]Court{court: {ID: court}}, Competitors: map[EntityID]Competitor{}, Matches: map[EntityID]Match{}, Pools: map[EntityID]Pool{}, Schedule: map[EntityID]ScheduledMatch{}}
	for _, id := range roster {
		s.Competitors[id] = Competitor{ID: id}
	}
	d := DrawDefinition{StageID: stage, Seed: 19, PoolCount: 2}
	if err := s.generateDraw(d, PoolsDrawn); err != nil {
		t.Fatal(err)
	}
	if len(s.Matches) != 4 || len(s.Pools) != 2 {
		t.Fatalf("matches=%d pools=%d", len(s.Matches), len(s.Pools))
	}
	for _, p := range s.Pools {
		if len(p.CompetitorIDs) != 2 {
			continue
		}
		slot := ScheduleSlot{PoolID: p.ID, Rank: 1}
		if !s.validSlot(slot) || s.poolRank(slot) != "" {
			t.Fatal("premature or invalid rank")
		}
		for id, m := range s.Matches {
			if m.PoolID != p.ID {
				continue
			}
			for _, winner := range []EntityID{m.RedID, m.WhiteID} {
				m.Result = &MatchResult{Kind: OutcomePoints, Winner: winner}
				s.Matches[id] = m
				if s.poolRank(slot) != winner {
					t.Fatal("rank failed to follow result")
				}
			}
			m.Result = &MatchResult{Kind: OutcomeHikiwake}
			s.Matches[id] = m
			if s.poolRank(slot) != "" {
				t.Fatal("joint rank silently resolved")
			}
		}
	}
	old := maps.Clone(s.Matches)
	if err := s.generateDraw(d, PoolsDrawn); err == nil || !reflect.DeepEqual(old, s.Matches) {
		t.Fatal("duplicate draw changed schedule")
	}
}

func TestDojoSeparationKeepsManualSeeds(t *testing.T) {
	order := []EntityID{drawID(1), drawID(2), drawID(3), drawID(4), drawID(5), drawID(6), drawID(7), drawID(8)}
	s := TournamentState{Competitors: map[EntityID]Competitor{}}
	for i, id := range order {
		s.Competitors[id] = Competitor{ID: id, DojoID: drawID(10 + i/4)}
	}
	for _, pools := range []int{0, 2} {
		got := s.separateDojos(order, 1, pools)
		if got[0] != order[0] {
			t.Fatal("moved first seed")
		}
		if pools == 0 {
			for _, m := range eliminationDraw(drawID(100), drawID(101), got) {
				if m.Round == 1 && s.Competitors[m.Red.CompetitorID].DojoID == s.Competitors[m.White.CompetitorID].DojoID {
					t.Fatal("avoidable same-dojo first bout")
				}
			}
		} else {
			for _, start := range []int{0, 1} {
				count := 0
				for i := start; i < len(got); i += 2 {
					if s.Competitors[got[i]].DojoID == drawID(10) {
						count++
					}
				}
				if count != 2 {
					t.Fatal("uneven dojo distribution")
				}
			}
		}
	}
}

func TestSignedPoolFeedCorrectionAndCycle(t *testing.T) {
	mainKey, mainPub := logTestKey(41)
	courtKey, courtPub := logTestKey(42)
	log := NewLog(KeyRing{"main": mainPub, "court": courtPub})
	main := NewAuthor("main", mainKey, 0, NewClock(HLC{}))
	court := NewAuthor("court", courtKey, 0, NewClock(HLC{}))
	seq := int64(0)
	add := func(signer *Author, typ EventType, p any, target *EventID) EventID {
		t.Helper()
		seq++
		e, err := signer.New(typ, p, "AB", target, seq)
		if err != nil {
			t.Fatal(err)
		}
		requireLogAdd(t, log, e, Added)
		return e.ID
	}
	state := func() TournamentState { return FoldTournament(log, "main") }
	c, d, group, ladder, semi, final := drawID(101), drawID(102), drawID(103), drawID(104), drawID(105), drawID(106)
	a, b, third := drawID(1), drawID(2), drawID(3)
	add(main, TournamentCreated, Tournament{ID: drawID(100), Name: "Fictional cup"}, nil)
	add(main, CourtDefined, Court{ID: c, Name: "A", DeviceID: "court"}, nil)
	add(main, DivisionDefined, Division{ID: d, Name: "Open", CourtID: c}, nil)
	for _, id := range []EntityID{a, b, third} {
		add(main, CompetitorRegistered, Competitor{ID: id, Name: Name{Full: "Example", Nafuda: "Example"}}, nil)
	}
	add(main, StageDefined, Stage{ID: group, Name: "Pool", Kind: RoundRobin, DivisionID: d, CompetitorIDs: []EntityID{a, b}}, nil)
	add(main, PoolsDrawn, DrawDefinition{StageID: group, Seed: 1, PoolCount: 1}, nil)
	add(main, StageDefined, Stage{ID: ladder, Name: "Finals", Kind: Elimination, DivisionID: d}, nil)
	slot := ScheduleSlot{CompetitorID: third}
	add(main, ScheduledMatchDefined, ScheduledMatchDefinition{ID: semi, StageID: ladder, Red: slot, White: ScheduleSlot{Bye: true}}, nil)
	add(main, ScheduledMatchDefined, ScheduledMatchDefinition{ID: final, StageID: ladder, Red: ScheduleSlot{WinnerOf: semi}, White: slot}, nil)
	pool := slices.Collect(maps.Keys(state().Pools))[0]
	feed := ScheduleSlotChange{MatchID: semi, Side: "red", Slot: ScheduleSlot{PoolID: pool, Rank: 1}}
	add(main, FeedRuleDefined, feed, nil)
	m := slices.Collect(maps.Values(state().Matches))[0]
	action := func(signer *Author, typ EventType, score BoutScore, target *EventID) EventID {
		t.Helper()
		p, err := state().PrepareMatchPayload(typ, ResultPayload{MatchID: m.ID, Score: &score, Outcome: RecordedOutcome{Kind: OutcomePoints}}, "AB", target)
		if err != nil {
			t.Fatal(err)
		}
		return add(signer, typ, p, target)
	}
	active := action(court, MatchEnded, BoutScore{RedIppon: 2}, nil)
	if s := state(); s.Schedule[final].RedID != m.RedID || len(s.Diagnostics) != 0 {
		t.Fatalf("winner unavailable: %+v", s.Diagnostics)
	}
	action(main, ResultCorrected, BoutScore{WhiteIppon: 2}, &active)
	if state().Schedule[final].RedID != m.WhiteID {
		t.Fatal("pool rank did not propagate through bye")
	}
	add(main, FeedRuleDefined, ScheduleSlotChange{MatchID: semi, Side: "red", Slot: ScheduleSlot{LoserOf: final}}, nil)
	if s := state(); s.Schedule[semi].Red != feed.Slot || len(s.Diagnostics) != 1 {
		t.Fatal("cyclic feed applied")
	}
	add(court, FeedRuleDefined, ScheduleSlotChange{MatchID: final, Side: "red", Slot: ScheduleSlot{LoserOf: m.ID}}, nil)
	if s := state(); s.Schedule[final].RedID != m.WhiteID || len(s.Diagnostics) != 2 {
		t.Fatal("court changed main-table feed")
	}
	add(court, MatchCalled, MatchRef{final}, nil)
	add(main, FeedRuleDefined, ScheduleSlotChange{MatchID: semi, Side: "red", Slot: ScheduleSlot{LoserOf: m.ID}}, nil)
	if s := state(); s.Schedule[semi].Red != feed.Slot || len(s.Diagnostics) != 3 {
		t.Fatal("administrative edit changed an already called downstream pairing")
	}

}

func TestCloseFirstLossFeed(t *testing.T) {
	s := lateFixture(Elimination)
	s.Tournament.ID = drawID(100)
	s.Clearances = map[EntityID]EventID{}
	source, semi, final := drawID(51), drawID(52), drawID(53)
	holder, injured, third := lateID(1), lateID(2), lateID(3)
	revision := EventID{"court", 1}
	m := Match{ID: source, RedID: holder, WhiteID: injured, StageID: lateID(10)}
	s.Matches[source] = m
	s.Schedule[semi] = ScheduledMatch{ScheduledMatchDefinition: ScheduledMatchDefinition{ID: semi, Red: ScheduleSlot{FirstLossOf: source}, White: ScheduleSlot{CompetitorID: holder}}}
	s.Schedule[final] = ScheduledMatch{ScheduledMatchDefinition: ScheduledMatchDefinition{ID: final, Red: ScheduleSlot{WinnerOf: semi}, White: ScheduleSlot{CompetitorID: third}}}
	closeSlot := func(device DeviceID, from EntityID, observed EventID) error {
		p := FeedChange{ScheduleSlotChange: ScheduleSlotChange{MatchID: semi, Side: "red", Slot: ScheduleSlot{Bye: true}}, CloseFirstLoss: &FirstLossClosure{SourceID: from, ResultEvent: observed}}
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		return s.applyVerified(Event{Type: FeedRuleDefined, ID: EventID{device, 2}, Payload: raw}, "main", nil, nil)
	}
	if closeSlot("main", source, revision) == nil {
		t.Fatal("closed pending source")
	}
	m.Result = &MatchResult{Winner: holder}
	m.Outcome = &RecordedOutcome{Kind: OutcomeKiken, Affected: injured, Cause: KikenSelf}
	m.ResultEvent, m.InjuryEvent = revision, revision
	s.Matches[source] = m
	if closeSlot("court", source, revision) == nil || closeSlot("main", semi, revision) == nil || closeSlot("main", source, EventID{"court", 9}) == nil {
		t.Fatal("closed without authority or against stale source")
	}
	s.Clearances[source] = revision
	if closeSlot("main", source, revision) == nil {
		t.Fatal("closed a qualifying first loss after clearance")
	}
	delete(s.Clearances, source)
	if err := closeSlot("main", source, revision); err != nil || s.Schedule[final].RedID != holder {
		t.Fatalf("failed to advance: %v", err)
	}
	s.Matches[final] = Match{ID: final, RedID: holder, WhiteID: third}
	s.Clearances[source] = revision
	s.refreshSchedule(EventID{})
	if s.firstLossLoser(source) != injured || !s.Schedule[semi].Red.Bye || s.Schedule[final].RedID != holder || s.Schedule[final].ParticipantConflict {
		t.Fatal("later clearance changed the confirmed branch")
	}
}

func TestEmptyConsolationBranchAdvancesRemainingEntrant(t *testing.T) {
	s := lateFixture(Elimination)
	empty, semi, final := lateID(20), lateID(21), lateID(22)
	s.Schedule[empty] = ScheduledMatch{ScheduledMatchDefinition: ScheduledMatchDefinition{ID: empty, Red: ScheduleSlot{Bye: true}, White: ScheduleSlot{Bye: true}}}
	s.Schedule[semi] = ScheduledMatch{ScheduledMatchDefinition: ScheduledMatchDefinition{ID: semi, Red: ScheduleSlot{WinnerOf: empty}, White: ScheduleSlot{CompetitorID: lateID(1)}}}
	s.Schedule[final] = ScheduledMatch{ScheduledMatchDefinition: ScheduledMatchDefinition{ID: final, Red: ScheduleSlot{WinnerOf: semi}, White: ScheduleSlot{CompetitorID: lateID(2)}}}
	s.refreshSchedule(EventID{})
	if s.Schedule[final].RedID != lateID(1) {
		t.Fatal("empty branch stalled the final")
	}
	// A court can still record a real bout in the nominally empty branch.
	s.Matches[empty] = Match{ID: empty, RedID: lateID(3), WhiteID: lateID(4), Called: true}
	s.refreshSchedule(EventID{})
	if s.Schedule[final].RedID != "" {
		t.Fatal("bypassed an actual bout awaiting its result")
	}
}

func TestReviewedByeFollowsOpeningResultRevision(t *testing.T) {
	for _, reassigned := range []bool{false, true} {
		s := lateFixture(Elimination)
		stage := lateID(7)
		source, semi, final := lateID(30), lateID(31), lateID(32)
		first, other, third := lateID(1), lateID(2), lateID(3)
		s.Matches[source] = Match{ID: source, StageID: stage, Round: 1, RedID: first, WhiteID: other, ResultEvent: EventID{"court", 1}, Outcome: &RecordedOutcome{Kind: OutcomeFusen, Affected: other}, Result: &MatchResult{Kind: OutcomeFusen, Winner: first}}
		s.Schedule[semi] = ScheduledMatch{ScheduledMatchDefinition: ScheduledMatchDefinition{ID: semi, StageID: stage, Round: 2, Red: ScheduleSlot{FirstLossOf: source}, White: ScheduleSlot{CompetitorID: first}}}
		s.Schedule[final] = ScheduledMatch{ScheduledMatchDefinition: ScheduledMatchDefinition{ID: final, StageID: stage, Round: 3, Red: ScheduleSlot{WinnerOf: semi}, White: ScheduleSlot{CompetitorID: third}}}
		err := s.defineFeed(FeedChange{ScheduleSlotChange: ScheduleSlotChange{MatchID: semi, Side: "red", Slot: ScheduleSlot{Bye: true}}, CloseFirstLoss: &FirstLossClosure{SourceID: source, ResultEvent: s.Matches[source].ResultEvent}})
		if err != nil {
			t.Fatal(err)
		}
		s.refreshSchedule(EventID{})
		if reassigned {
			change := ScheduleSlotChange{MatchID: semi, Side: "red", Slot: ScheduleSlot{CompetitorID: other}}
			raw, err := json.Marshal(change)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.scheduleEvent(Event{Type: ScheduleSlotChanged, Payload: raw}); err != nil {
				t.Fatal(err)
			}
		} else {
			s.Matches[final] = Match{ID: final, RedID: first, WhiteID: third, Started: true}
		}
		m := s.Matches[source]
		m.ResultEvent = EventID{"court", 2}
		m.Outcome = &RecordedOutcome{Kind: OutcomePoints, Winner: first}
		m.Result = &MatchResult{Kind: OutcomePoints, Winner: first}
		s.Matches[source] = m
		s.refreshSchedule(m.ResultEvent)
		if reassigned {
			if s.Schedule[semi].Red.CompetitorID != other {
				t.Fatal("restored old feed over organizer replacement")
			}
		} else if s.Schedule[semi].Red.FirstLossOf != source || s.Schedule[semi].RedID != other || !s.Schedule[final].ParticipantConflict || s.Matches[final].RedID != first {
			t.Fatalf("stale bye survived correction; semi %+v final %+v", s.Schedule[semi], s.Schedule[final])
		}
	}
}
