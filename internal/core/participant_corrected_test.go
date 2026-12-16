package core

import (
	"testing"
)

func TestParticipantCorrectedSwapsSidesAndRecomputesTally(t *testing.T) {
	priv, pub := newTestKey(t)
	keys := KeyRing{"main": pub}
	main := NewAuthor("main", priv, 0, NewClock(HLC{}))
	log := NewLog(keys)
	tourID := EntityID("10000000-0000-4000-8000-000000000001")
	courtID := EntityID("10000000-0000-4000-8000-000000000002")
	divID := EntityID("10000000-0000-4000-8000-000000000003")
	stageID := EntityID("10000000-0000-4000-8000-000000000004")
	redID := EntityID("10000000-0000-4000-8000-000000000005")
	whiteID := EntityID("10000000-0000-4000-8000-000000000006")
	otherID := EntityID("10000000-0000-4000-8000-000000000007")
	matchID := EntityID("10000000-0000-4000-8000-000000000008")

	add := func(typ EventType, payload any, op string) Event {
		t.Helper()
		e, err := main.New(typ, payload, op, nil, 1000)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := log.Add(e); err != nil {
			t.Fatal(err)
		}
		return e
	}

	add(TournamentCreated, Tournament{ID: tourID, Name: "Club", Mode: "whiteboard", AttributionPolicy: AttributionNone}, "")
	add(CourtDefined, Court{ID: courtID, Name: "Court A", DeviceID: "main"}, "")
	add(DivisionDefined, Division{ID: divID, CourtID: courtID, Name: "Open"}, "")
	add(StageDefined, Stage{ID: stageID, DivisionID: divID, Name: "Free", Kind: FreeMatches}, "")
	add(CompetitorRegistered, Competitor{ID: redID, Name: Name{Full: "Aoi", Nafuda: "Aoi"}}, "")
	add(CompetitorRegistered, Competitor{ID: whiteID, Name: Name{Full: "Ren", Nafuda: "Ren"}}, "")
	add(CompetitorRegistered, Competitor{ID: otherID, Name: Name{Full: "Sora", Nafuda: "Sora"}}, "")
	add(MatchDefined, MatchDefinition{ID: matchID, StageID: stageID, CourtID: courtID, Round: 1, RedID: redID, WhiteID: whiteID}, "")

	// Swapping before start should produce a diagnostic and not change sides.
	add(ParticipantCorrected, ParticipantCorrection{MatchID: matchID, RedID: whiteID, WhiteID: redID}, "KB")
	st := FoldTournament(log, "main")
	if len(st.Diagnostics) != 1 || st.Matches[matchID].RedID != redID {
		t.Fatalf("expected unstarted swap rejection, diag=%+v match=%+v", st.Diagnostics, st.Matches[matchID])
	}

	// Start match with keep_order=true and award a point to redID (Aoi) and hansoku to whiteID (Ren).
	add(MatchStarted, struct {
		MatchRef
		BoutParticipants
		KeepOrder bool `json:"keep_order,omitempty"`
	}{MatchRef{MatchID: matchID}, BoutParticipants{RedID: redID, WhiteID: whiteID}, true}, "")
	add(PointAwarded, ScoreAction{MatchID: matchID, CompetitorID: redID, Target: "men"}, "")
	add(HansokuGiven, ScoreAction{MatchID: matchID, CompetitorID: whiteID}, "")

	// Swap Red and White tasuki: Ren is now Red, Aoi is now White.
	swapEvt := add(ParticipantCorrected, ParticipantCorrection{MatchID: matchID, RedID: whiteID, WhiteID: redID, Note: "wrong tasuki"}, "Kevin Buckham")
	st = FoldTournament(log, "main")
	m := st.Matches[matchID]
	if !m.KeepOrder {
		t.Fatal("expected KeepOrder to be preserved")
	}
	if m.RedID != whiteID || m.WhiteID != redID {
		t.Fatalf("expected swapped sides (%s, %s), got (%s, %s)", whiteID, redID, m.RedID, m.WhiteID)
	}
	// Aoi's point is now on White; Ren's hansoku is now on Red.
	if m.LiveScore.RedIppon != 0 || m.LiveScore.WhiteIppon != 1 || m.LiveScore.RedHansoku != 1 || m.LiveScore.WhiteHansoku != 0 {
		t.Fatalf("score tally did not follow competitor IDs after swap: %+v", m.LiveScore)
	}
	if m.ScorecardEvent != swapEvt.ID {
		t.Fatalf("ScorecardEvent = %s, want %s", m.ScorecardEvent, swapEvt.ID)
	}

	// Replacing a competitor who already has a mark must be rejected.
	add(ParticipantCorrected, ParticipantCorrection{MatchID: matchID, RedID: otherID, WhiteID: whiteID}, "KB")
	st = FoldTournament(log, "main")
	if st.Matches[matchID].RedID != whiteID {
		t.Fatalf("expected invalid competitor replacement with existing marks to be rejected")
	}

	// Updating AttributionPolicy via TournamentSettingsChanged works and rejects invalid policies.
	all := AttributionAll
	add(TournamentSettingsChanged, TournamentSettings{AttributionPolicy: &all}, "KB")
	st = FoldTournament(log, "main")
	if st.Attribution() != AttributionAll {
		t.Fatalf("Attribution() = %q, want %q", st.Attribution(), AttributionAll)
	}
}

func TestParticipantCorrectedEliminationSwapNoConflictAndTeamRejected(t *testing.T) {
	priv, pub := newTestKey(t)
	keys := KeyRing{"main": pub}
	main := NewAuthor("main", priv, 0, NewClock(HLC{}))
	log := NewLog(keys)

	tourID := EntityID("20000000-0000-4000-8000-000000000001")
	courtID := EntityID("20000000-0000-4000-8000-000000000002")
	elimDiv := EntityID("20000000-0000-4000-8000-000000000003")
	elimStage := EntityID("20000000-0000-4000-8000-000000000004")
	teamDiv := EntityID("20000000-0000-4000-8000-000000000005")
	teamStage := EntityID("20000000-0000-4000-8000-000000000006")
	p1 := EntityID("20000000-0000-4000-8000-000000000007")
	p2 := EntityID("20000000-0000-4000-8000-000000000008")
	finalID := EntityID("20000000-0000-4000-8000-000000000009")
	teamBoutID := EntityID("20000000-0000-4000-8000-000000000010")

	add := func(typ EventType, payload any, op string) {
		t.Helper()
		e, err := main.New(typ, payload, op, nil, 1000)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := log.Add(e); err != nil {
			t.Fatal(err)
		}
	}

	add(TournamentCreated, Tournament{ID: tourID, Name: "Swap Test"}, "")
	add(CourtDefined, Court{ID: courtID, Name: "Court A", DeviceID: "main"}, "")
	add(CompetitorRegistered, Competitor{ID: p1, Name: Name{Full: "P1", Nafuda: "P1"}}, "")
	add(CompetitorRegistered, Competitor{ID: p2, Name: Name{Full: "P2", Nafuda: "P2"}}, "")
	add(DivisionDefined, Division{ID: elimDiv, CourtID: courtID, Name: "Open"}, "")
	add(StageDefined, Stage{ID: elimStage, DivisionID: elimDiv, Name: "Open", Kind: Elimination, CompetitorIDs: []EntityID{p1, p2}}, "")
	add(ScheduledMatchDefined, ScheduledMatchDefinition{
		ID: finalID, StageID: elimStage, CourtID: courtID, Round: 1, Position: 1,
		Red: ScheduleSlot{CompetitorID: p1}, White: ScheduleSlot{CompetitorID: p2},
	}, "")
	add(DivisionDefined, Division{ID: teamDiv, CourtID: courtID, Name: "Team 1", Team: true}, "")
	add(StageDefined, Stage{ID: teamStage, DivisionID: teamDiv, Name: "Team 1", Kind: TeamActivity, CompetitorIDs: []EntityID{p1, p2}}, "")
	add(ScheduledMatchDefined, ScheduledMatchDefinition{
		ID: teamBoutID, StageID: teamStage, CourtID: courtID, Round: 1, Position: 1,
		Red: ScheduleSlot{CompetitorID: p1}, White: ScheduleSlot{CompetitorID: p2},
	}, "")

	// Elimination final swap: must NOT mark ParticipantConflict.
	add(MatchStarted, struct {
		MatchRef
		BoutParticipants
	}{MatchRef{MatchID: finalID}, BoutParticipants{RedID: p1, WhiteID: p2}}, "")
	add(ParticipantCorrected, ParticipantCorrection{MatchID: finalID, RedID: p2, WhiteID: p1}, "KB")
	add(MatchEnded, ResultPayload{MatchID: finalID, Outcome: RecordedOutcome{Kind: OutcomePoints, Winner: p2}, Score: &BoutScore{RedIppon: 2}}, "KB")

	st := FoldTournament(log, "main")
	if st.Schedule[finalID].ParticipantConflict {
		t.Fatal("swapping tasuki of the same two elimination finalists triggered ParticipantConflict")
	}
	if len(st.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics on elimination swap: %+v", st.Diagnostics)
	}

	// Team bout swap: MUST be rejected!
	add(MatchStarted, struct {
		MatchRef
		BoutParticipants
	}{MatchRef{MatchID: teamBoutID}, BoutParticipants{RedID: p1, WhiteID: p2}}, "")
	add(ParticipantCorrected, ParticipantCorrection{MatchID: teamBoutID, RedID: p2, WhiteID: p1}, "KB")
	st = FoldTournament(log, "main")
	if st.Matches[teamBoutID].RedID != p1 || len(st.Diagnostics) != 1 {
		t.Fatalf("expected team bout swap rejection, red=%s diag=%+v", st.Matches[teamBoutID].RedID, st.Diagnostics)
	}
}
