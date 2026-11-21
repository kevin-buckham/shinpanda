package core

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
)

func TestScheduleFeedsAndActualBouts(t *testing.T) {
	id := func(n int) EntityID { return EntityID(fmt.Sprintf("00000000-0000-4000-8000-%012d", n)) }
	court, stage, semi, final := id(1), id(2), id(3), id(4)
	a, b, c, division, team, lineup := id(5), id(6), id(7), id(8), id(9), id(10)
	priv, pub := logTestKey(4)
	courtPrivate, courtPublic := logTestKey(5)
	keys := KeyRing{"main": pub, "court": courtPublic}
	log := NewLog(keys)
	author := NewAuthor("main", priv, 0, NewClock(HLC{}))
	courtAuthor := NewAuthor("court", courtPrivate, 0, NewClock(HLC{}))
	state := func() TournamentState { return FoldTournament(log, "main") }
	seq := int64(0)
	add := func(typ EventType, p any, old *EventID) EventID {
		t.Helper()
		seq++
		signer := author
		if typ == MatchEnded || typ == MatchStarted || typ == MatchCalled {
			signer = courtAuthor
		}
		e, err := signer.New(typ, p, "AB", old, seq)
		if err != nil {
			t.Fatal(err)
		}
		requireLogAdd(t, log, e, Added)
		return e.ID
	}
	act := func(typ EventType, p any, target *EventID) EventID {
		t.Helper()
		body, err := state().PrepareMatchPayload(typ, p, "AB", target)
		if err != nil {
			t.Fatal(err)
		}
		return add(typ, body, target)
	}
	add(TournamentCreated, Tournament{ID: id(100), Name: "Practice"}, nil)
	add(CourtDefined, Court{ID: court, DeviceID: "court", Name: "A"}, nil)
	for _, who := range []EntityID{a, c} {
		add(CompetitorRegistered, Competitor{ID: who, Name: Name{Full: "Test", Nafuda: "Test"}}, nil)
	}
	add(DivisionDefined, Division{ID: division, Name: "Practice", CourtID: court}, nil)
	add(StageDefined, Stage{ID: stage, Name: "Ladder", Kind: Elimination, DivisionID: division}, nil)
	direct := func(who EntityID) ScheduleSlot { return ScheduleSlot{CompetitorID: who} }
	add(ScheduledMatchDefined, ScheduledMatchDefinition{ID: semi, StageID: stage, Red: direct(a), White: ScheduleSlot{Bye: true}}, nil)
	add(ScheduledMatchDefined, ScheduledMatchDefinition{ID: final, StageID: stage, Red: ScheduleSlot{WinnerOf: semi}, White: direct(c)}, nil)
	if s := state(); s.Schedule[final].RedID != a || len(s.Matches) != 0 {
		t.Fatalf("bye must advance without a bout: %+v", s.Diagnostics)
	}
	add(CompetitorRegistered, Competitor{ID: b, Name: Name{Full: "Arrival", Nafuda: "Arrival"}}, nil)
	add(ScheduleSlotChanged, ScheduleSlotChange{MatchID: semi, Side: "white", Slot: direct(b)}, nil)
	if state().Schedule[final].RedID != "" {
		t.Fatal("semifinal winner must now be unresolved")
	}
	if _, err := state().PrepareMatchPayload(MatchStarted, MatchRef{final}, "", nil); err == nil {
		t.Fatal("prepared start for unresolved pairing")
	}
	win := func(who EntityID) ResultPayload {
		score := BoutScore{RedIppon: 2}
		if who == b {
			score = BoutScore{WhiteIppon: 2}
		}
		return ResultPayload{MatchID: semi, Score: &score, Outcome: RecordedOutcome{Kind: OutcomePoints}}
	}
	first := act(MatchEnded, win(a), nil)
	act(MatchCalled, MatchRef{final}, nil)
	if s := state(); !s.Schedule[final].Called || s.Matches[final].ID != "" {
		t.Fatal("call materialized an actual bout")
	}
	second := act(ResultCorrected, win(b), &first)
	if s := state(); s.Schedule[final].RedID != b {
		t.Fatalf("pending final failed to follow corrected winner: %+v", s.Diagnostics)
	}
	// The court prepared its start before it received the correction.
	start, err := state().PrepareMatchPayload(MatchStarted, MatchRef{final}, "AB", nil)
	if err != nil {
		t.Fatal(err)
	}
	third := act(ResultCorrected, win(a), &second)
	add(MatchStarted, start, nil)
	if s := state(); s.Matches[final].RedID != b || !s.Schedule[final].ParticipantConflict || len(s.Diagnostics) != 1 {
		t.Fatalf("replay changed court's captured participants: %+v", s.Diagnostics)
	}
	fourth := act(ResultCorrected, win(b), &third)
	if state().Schedule[final].ParticipantConflict {
		t.Fatal("resolved participant conflict remained active")
	}
	act(MatchEnded, ResultPayload{MatchID: final, Score: &BoutScore{RedIppon: 2}, Outcome: RecordedOutcome{Kind: OutcomePoints}}, nil)
	act(ResultCorrected, win(a), &fourth)
	if s := state(); s.Matches[final].RedID != b || s.Matches[final].Result.Winner != b || !s.Schedule[final].ParticipantConflict || len(s.Diagnostics) != 2 {
		t.Fatalf("changed feed lost actual bout or diagnostic: %+v", s.Diagnostics)
	}
	teamStage := id(11)
	add(StageDefined, Stage{ID: teamStage, Name: "Teams", Kind: TeamActivity, DivisionID: division}, nil)
	add(TeamDefined, Team{ID: team, Name: "Team", CompetitorIDs: []EntityID{a, b}}, nil)
	add(TeamLineupDefined, TeamLineup{ID: lineup, TeamID: team, Positions: []EntityID{a, "", a}}, nil)
	for position := 1; position <= 3; position++ {
		matchID := id(20 + position)
		add(ScheduledMatchDefined, ScheduledMatchDefinition{ID: matchID, StageID: teamStage, Red: ScheduleSlot{LineupID: lineup, Position: position}, White: direct(c)}, nil)
		if position == 2 {
			if _, err := state().PrepareMatchPayload(MatchStarted, MatchRef{matchID}, "", nil); err == nil {
				t.Fatal("prepared start for vacant lineup place")
			}
			continue
		}
		act(MatchStarted, MatchRef{matchID}, nil)
		if state().Matches[matchID].RedID != a {
			t.Fatal("repeated lineup fighter missing from actual bout")
		}
	}
	add(TeamDefined, Team{ID: id(30), Name: "Invalid", CompetitorIDs: []EntityID{a, a}}, nil)
	want := state()
	if len(want.Diagnostics) != 3 || len(want.Teams) != 1 {
		t.Fatalf("unique roster and repeated lineup positions were conflated: %+v", want.Diagnostics)
	}
	events := log.Ordered()
	slices.Reverse(events)
	replica := NewLog(keys)
	if _, errs := replica.Merge(append(events, events...)); len(errs) > 0 {
		t.Fatal(errs)
	}
	if got := FoldTournament(replica, "main"); !reflect.DeepEqual(got, want) {
		t.Fatal("schedule diverged after duplicate and reversed delivery")
	}
}
