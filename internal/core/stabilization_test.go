package core

import (
	"slices"
	"testing"
)

func setupCoreFixture(t *testing.T) (*Log, *Author, func(EventType, any, string, *EventID) Event, EntityID, EntityID, EntityID) {
	t.Helper()
	priv, pub := newTestKey(t)
	keys := KeyRing{"main": pub}
	main := NewAuthor("main", priv, 0, NewClock(HLC{}))
	log := NewLog(keys)
	tourID := EntityID("20000000-0000-4000-8000-000000000001")
	courtID := EntityID("20000000-0000-4000-8000-000000000002")
	divID := EntityID("20000000-0000-4000-8000-000000000003")

	var wall int64 = 1000
	add := func(typ EventType, payload any, op string, supersedes *EventID) Event {
		t.Helper()
		wall += 10
		e, err := main.New(typ, payload, op, supersedes, wall)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := log.Add(e); err != nil {
			t.Fatal(err)
		}
		return e
	}
	add(TournamentCreated, Tournament{ID: tourID, Name: "Club Day", Mode: "club"}, "", nil)
	add(CourtDefined, Court{ID: courtID, Name: "Court A", DeviceID: "main"}, "", nil)
	add(DivisionDefined, Division{ID: divID, CourtID: courtID, Name: "Open"}, "", nil)
	return log, main, add, tourID, courtID, divID
}

func TestStabilizationSwapKeepMarksWithSideAndAuditPairing(t *testing.T) {
	log, _, add, _, courtID, divID := setupCoreFixture(t)
	stageID := EntityID("20000000-0000-4000-8000-000000000010")
	redID := EntityID("20000000-0000-4000-8000-000000000011")
	whiteID := EntityID("20000000-0000-4000-8000-000000000012")
	matchID := EntityID("20000000-0000-4000-8000-000000000013")

	add(StageDefined, Stage{ID: stageID, DivisionID: divID, Name: "Free", Kind: FreeMatches}, "", nil)
	add(CompetitorRegistered, Competitor{ID: redID, Name: Name{Full: "Mara Chen", Nafuda: "Mara"}}, "", nil)
	add(CompetitorRegistered, Competitor{ID: whiteID, Name: Name{Full: "Emi Kato", Nafuda: "Emi"}}, "", nil)
	add(MatchDefined, MatchDefinition{ID: matchID, StageID: stageID, CourtID: courtID, Round: 1, MatchCode: "A-1", RedID: redID, WhiteID: whiteID}, "", nil)
	add(MatchStarted, struct {
		MatchRef
		BoutParticipants
	}{MatchRef{MatchID: matchID}, BoutParticipants{RedID: redID, WhiteID: whiteID}}, "", nil)
	add(PointAwarded, ScoreAction{MatchID: matchID, CompetitorID: redID, Target: "men"}, "", nil)
	add(ParticipantCorrected, ParticipantCorrection{
		MatchID:           matchID,
		RedID:             whiteID,
		WhiteID:           redID,
		KeepMarksWithSide: true,
		Note:              "wrong tasuki",
	}, "Alex Sato", nil)

	st := FoldTournament(log, "main")
	if len(st.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", st.Diagnostics)
	}
	m := st.Matches[matchID]
	if m.RedID != whiteID || m.WhiteID != redID {
		t.Fatalf("expected swapped pairing, got red=%s white=%s", m.RedID, m.WhiteID)
	}
	if m.Score.RedIppon != 1 || m.Score.WhiteIppon != 0 {
		t.Fatalf("expected Men to stay on Red (now Emi), got score=%+v", m.Score)
	}
	if len(m.Scorecard) != 1 || m.Scorecard[0].CompetitorID != whiteID {
		t.Fatalf("expected mark remapped to Emi (%s), got %+v", whiteID, m.Scorecard)
	}
	if len(m.Corrections) != 1 || m.Corrections[0].Before.RedID != redID || m.Corrections[0].After.RedID != whiteID {
		t.Fatalf("expected swap revision history with pairings, got %+v", m.Corrections)
	}
	if m.MatchCode != "A-1" {
		t.Fatalf("expected match code A-1 preserved, got %q", m.MatchCode)
	}
}

func TestStabilizationCancelStartAndDiscardDrawAndPaperVerify(t *testing.T) {
	log, _, add, _, courtID, divID := setupCoreFixture(t)
	stageID := EntityID("20000000-0000-4000-8000-000000000020")
	c1 := EntityID("20000000-0000-4000-8000-000000000021")
	c2 := EntityID("20000000-0000-4000-8000-000000000022")
	matchID := EntityID("20000000-0000-4000-8000-000000000023")

	add(CompetitorRegistered, Competitor{ID: c1, Name: Name{Full: "Ken", Nafuda: "Ken"}}, "", nil)
	add(CompetitorRegistered, Competitor{ID: c2, Name: Name{Full: "Ren", Nafuda: "Ren"}}, "", nil)
	add(StageDefined, Stage{ID: stageID, DivisionID: divID, Name: "Elim", Kind: Elimination, CompetitorIDs: []EntityID{c1, c2}}, "", nil)
	add(ScheduledMatchDefined, ScheduledMatchDefinition{
		ID: matchID, StageID: stageID, CourtID: courtID, Round: 1, Position: 1, MatchCode: "A-1",
		Red: ScheduleSlot{CompetitorID: c1}, White: ScheduleSlot{CompetitorID: c2},
	}, "", nil)

	// Start bout by mistake, add a point, then cancel start.
	add(MatchCalled, MatchRef{MatchID: matchID}, "", nil)
	add(MatchStarted, struct {
		MatchRef
		BoutParticipants
	}{MatchRef{MatchID: matchID}, BoutParticipants{RedID: c1, WhiteID: c2}}, "", nil)
	add(PointAwarded, ScoreAction{MatchID: matchID, CompetitorID: c1, Target: "men"}, "", nil)
	add(BoutStartCancelled, BoutStartCancellation{MatchID: matchID, Note: "wrong pair"}, "Alex", nil)

	st := FoldTournament(log, "main")
	if len(st.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics after cancel: %+v", st.Diagnostics)
	}
	if _, exists := st.Matches[matchID]; exists {
		t.Fatalf("expected cancelled scheduled match removed from active Matches")
	}
	if st.Schedule[matchID].Called {
		t.Fatalf("expected scheduled match un-called after cancel")
	}

	// Now draw has 0 started bouts -> DrawDiscarded must succeed.
	add(DrawDiscarded, DrawDiscard{DivisionID: divID, Note: "late arrival before start"}, "Alex", nil)
	st = FoldTournament(log, "main")
	if len(st.Diagnostics) != 0 || len(st.Stages) != 0 || len(st.Schedule) != 0 {
		t.Fatalf("expected clean discard, diag=%+v stages=%d sched=%d", st.Diagnostics, len(st.Stages), len(st.Schedule))
	}

	// Re-create match, confirm result, verify against paper, then correct result -> paper verification clears.
	add(StageDefined, Stage{ID: stageID, DivisionID: divID, Name: "Elim", Kind: Elimination, CompetitorIDs: []EntityID{c1, c2}}, "", nil)
	add(ScheduledMatchDefined, ScheduledMatchDefinition{
		ID: matchID, StageID: stageID, CourtID: courtID, Round: 1, Position: 1, MatchCode: "A-1",
		Red: ScheduleSlot{CompetitorID: c1}, White: ScheduleSlot{CompetitorID: c2},
	}, "", nil)
	add(MatchStarted, struct {
		MatchRef
		BoutParticipants
	}{MatchRef{MatchID: matchID}, BoutParticipants{RedID: c1, WhiteID: c2}}, "", nil)
	res1 := add(MatchEnded, ResultPayload{MatchID: matchID, Outcome: RecordedOutcome{Kind: OutcomePoints, Winner: c1}, Score: &BoutScore{RedIppon: 2}}, "Alex", nil)
	add(PaperVerified, PaperVerification{MatchID: matchID, ResultEvent: res1.ID, Note: "sheet #1"}, "Shinpan-cho", nil)

	st = FoldTournament(log, "main")
	m := st.Matches[matchID]
	if m.PaperVerifiedResult != res1.ID || m.PaperVerifiedBy != "Shinpan-cho" {
		t.Fatalf("expected paper verification saved, got %+v", m)
	}
	if m.FirstResultEvent != res1.ID {
		t.Fatalf("expected FirstResultEvent=%s, got %s", res1.ID, m.FirstResultEvent)
	}

	// Correcting result preserves FirstResultEvent but invalidates PaperVerifiedResult.
	res2 := add(ResultCorrected, ResultPayload{MatchID: matchID, Outcome: RecordedOutcome{Kind: OutcomePoints, Winner: c2}, Score: &BoutScore{WhiteIppon: 2}}, "Alex", &res1.ID)
	st = FoldTournament(log, "main")
	m = st.Matches[matchID]
	if m.ResultEvent != res2.ID || m.FirstResultEvent != res1.ID {
		t.Fatalf("expected FirstResultEvent frozen at %s and ResultEvent=%s, got first=%s cur=%s", res1.ID, res2.ID, m.FirstResultEvent, m.ResultEvent)
	}
	if m.PaperVerifiedResult.Valid() {
		t.Fatalf("expected paper verification invalidated after correction, got %s", m.PaperVerifiedResult)
	}
}

func TestStabilizationWithdrawalLateByeAndLatePoolOrderingAndFusen(t *testing.T) {
	log, _, add, _, courtID, divID := setupCoreFixture(t)
	// 1. Elimination withdrawal -> omitted match must NOT be offered as LateBye (Astra P0-03).
	elimStage := EntityID("20000000-0000-4000-8000-000000000030")
	e1 := EntityID("20000000-0000-4000-8000-000000000031")
	e2 := EntityID("20000000-0000-4000-8000-000000000032")
	e3 := EntityID("20000000-0000-4000-8000-000000000033")
	e4 := EntityID("20000000-0000-4000-8000-000000000034")
	lateE := EntityID("20000000-0000-4000-8000-000000000035")
	for i, id := range []EntityID{e1, e2, e3, e4, lateE} {
		add(CompetitorRegistered, Competitor{ID: id, Name: Name{Full: "P" + string(rune('1'+i)), Nafuda: "P"}}, "", nil)
	}
	add(StageDefined, Stage{ID: elimStage, DivisionID: divID, Name: "Elim", Kind: Elimination, CompetitorIDs: []EntityID{e1, e2, e3, e4}}, "", nil)
	for _, sm := range EliminationDrawMatches(elimStage, courtID, []EntityID{e1, e2, e3, e4}) {
		add(ScheduledMatchDefined, sm, "", nil)
	}
	withdrawn := true
	add(CompetitorEdited, CompetitorPatch{CompetitorID: e2, Withdrawn: &withdrawn}, "", nil)
	st := FoldTournament(log, "main")
	pending := st.PendingWithdrawal(divID, e2)
	if len(pending) != 1 {
		t.Fatalf("expected 1 pending withdrawal match, got %v", pending)
	}
	add(WithdrawalRevised, WithdrawalRevision{DivisionID: divID, CompetitorID: e2, MatchIDs: pending}, "", nil)
	st = FoldTournament(log, "main")
	for _, opt := range st.LateOptions(elimStage, lateE) {
		if opt.Kind == LateBye && opt.MatchID == pending[0] {
			t.Fatalf("omitted withdrawal match %s must not be offered as LateBye", pending[0])
		}
	}

	// 2. Round-robin pool: late arrival excludes withdrawn pool member (Astra P1-03),
	// sorts AFTER original pool bouts (Opus P1-3 / Astra P1-02), and winner-only fusen
	// counts 2-0 without stalling tiebreakers (Opus P1-9).
	poolDiv := EntityID("20000000-0000-4000-8000-000000000040")
	poolStage := EntityID("20000000-0000-4000-8000-000000000041")
	poolID := EntityID("20000000-0000-4000-8000-000000000042")
	p1 := EntityID("20000000-0000-4000-8000-000000000043")
	p2 := EntityID("20000000-0000-4000-8000-000000000044")
	p3 := EntityID("20000000-0000-4000-8000-000000000045")
	p4 := EntityID("20000000-0000-4000-8000-000000000046")
	pLate := EntityID("20000000-0000-4000-8000-000000000047")
	add(DivisionDefined, Division{ID: poolDiv, CourtID: courtID, Name: "Juniors"}, "", nil)
	for i, id := range []EntityID{p1, p2, p3, p4, pLate} {
		add(CompetitorRegistered, Competitor{ID: id, Name: Name{Full: "J" + string(rune('1'+i)), Nafuda: "J"}}, "", nil)
	}
	add(StageDefined, Stage{ID: poolStage, DivisionID: poolDiv, Name: "Juniors", Kind: RoundRobin, CompetitorIDs: []EntityID{p1, p2, p3, p4}}, "", nil)
	pool := Pool{ID: poolID, StageID: poolStage, CourtID: courtID, CompetitorIDs: []EntityID{p1, p2, p3, p4}}
	add(PoolDefined, pool, "", nil)
	origDefs := PoolDrawMatchDefs(pool)
	for _, md := range origDefs {
		add(MatchDefined, md, "", nil)
	}
	// Withdraw p4 and revise -> active pool members are {p1, p2, p3} (3 members, not 4!).
	add(CompetitorEdited, CompetitorPatch{CompetitorID: p4, Withdrawn: &withdrawn}, "", nil)
	st = FoldTournament(log, "main")
	p4Pending := st.PendingWithdrawal(poolDiv, p4)
	add(WithdrawalRevised, WithdrawalRevision{DivisionID: poolDiv, CompetitorID: p4, MatchIDs: p4Pending}, "", nil)
	st = FoldTournament(log, "main")
	if got := st.ActivePoolMembers(poolID); len(got) != 3 || slices.Contains(got, p4) {
		t.Fatalf("expected 3 active pool members excluding p4, got %v", got)
	}
	lateMatchIDs := []EntityID{
		"20000000-0000-4000-8000-000000000051",
		"20000000-0000-4000-8000-000000000052",
		"20000000-0000-4000-8000-000000000053",
	}
	add(LateArrivalPlaced, LatePlacement{
		LateOption:    LateOption{StageID: poolStage, CompetitorID: pLate, Kind: LatePool, PoolID: poolID},
		NewMatchIDs:   lateMatchIDs,
		NewMatchCodes: []string{"J-7", "J-8", "J-9"},
	}, "", nil)
	st = FoldTournament(log, "main")
	if len(st.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics placing late pool entrant: %+v", st.Diagnostics)
	}
	order := st.DivisionReportingOrder(poolDiv)
	// Filter non-omitted rows: original bouts MUST precede all lateMatchIDs.
	var activeOrder []EntityID
	for _, r := range order {
		if !st.OmittedMatches[r.ID] {
			activeOrder = append(activeOrder, r.ID)
		}
	}
	if len(activeOrder) != 6 {
		t.Fatalf("expected 6 active pool bouts (3 orig + 3 late), got %d", len(activeOrder))
	}
	for i := 0; i < 3; i++ {
		if slices.Contains(lateMatchIDs, activeOrder[i]) {
			t.Fatalf("late pool bout %s jumped ahead of original draw at index %d: %v", activeOrder[i], i, activeOrder)
		}
	}
	for i := 3; i < 6; i++ {
		if activeOrder[i] != lateMatchIDs[i-3] {
			t.Fatalf("expected late pool bout %s at index %d, got %s", lateMatchIDs[i-3], i, activeOrder[i])
		}
	}

	// Record a winner-only fusen (ScoreUnreported: true) in the pool and confirm it counts 2-0 without stalling standings.
	fusenMatch := activeOrder[0]
	fm := st.Matches[fusenMatch]
	add(MatchEnded, ResultPayload{
		MatchID:         fusenMatch,
		Source:          "paper",
		ScoreUnreported: true,
		Outcome:         RecordedOutcome{Kind: OutcomeFusen, Affected: fm.WhiteID},
	}, "", nil)
	st = FoldTournament(log, "main")
	standings, err := st.PoolStandings(poolID)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range standings {
		if row.CompetitorID == fm.RedID {
			if row.IpponFor != 2 || row.ScoreUnreported {
				t.Fatalf("expected fusen winner to get 2 ippon and ScoreUnreported=false, got %+v", row)
			}
		}
	}
}
