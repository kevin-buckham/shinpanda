package core

import (
	"slices"
	"testing"
)

func TestReconstructStrandedResultEdgeCases(t *testing.T) {
	h := newTransferHarness(t)
	// Register a third competitor C for changed-pairing mismatch tests.
	thirdID := EntityID("10000000-0000-4000-8000-000000000032")
	h.emit(h.mainID, "M", CompetitorRegistered, Competitor{ID: thirdID, DivisionGroup: "Adults", Name: Name{Full: "Third Fighter", Nafuda: "THD"}}, 0)

	// Add an Elimination stage + scheduled-only match (never MatchDefined or MatchStarted) for Case 3.
	elimStageID := EntityID("10000000-0000-4000-8000-000000000029")
	h.emit(h.mainID, "M", StageDefined, Stage{
		ID:            elimStageID,
		DivisionID:    h.divID,
		Name:          "Bracket",
		Kind:          Elimination,
		CompetitorIDs: []EntityID{h.redID, h.whiteID, thirdID},
	}, 0)
	schedID := EntityID("10000000-0000-4000-8000-000000000099")
	h.emit(h.mainID, "M", ScheduledMatchDefined, ScheduledMatchDefinition{
		ID:        schedID,
		StageID:   elimStageID,
		CourtID:   h.courtA,
		Round:     1,
		Position:  1,
		MatchCode: "E-1",
		Red:       ScheduleSlot{CompetitorID: h.redID},
		White:     ScheduleSlot{CompetitorID: h.whiteID},
	}, 0)
	match3 := EntityID("10000000-0000-4000-8000-000000000043")
	h.emit(h.mainID, "M", MatchDefined, MatchDefinition{ID: match3, StageID: h.stageID, CourtID: h.courtA, Round: 1, MatchCode: "A-3", RedID: h.redID, WhiteID: h.whiteID}, 0)
	match4 := EntityID("10000000-0000-4000-8000-000000000044")
	h.emit(h.mainID, "M", MatchDefined, MatchDefinition{ID: match4, StageID: h.stageID, CourtID: h.courtA, Round: 1, MatchCode: "A-4", RedID: h.redID, WhiteID: thirdID}, 0)
	match5 := EntityID("10000000-0000-4000-8000-000000000045")
	h.emit(h.mainID, "M", MatchDefined, MatchDefinition{ID: match5, StageID: h.stageID, CourtID: h.courtA, Round: 1, MatchCode: "A-5", RedID: h.redID, WhiteID: h.whiteID}, 0)

	// 1. Live bout with target edit (Men->Kote), Torikeshi (excluded from score), and paired Hansoku (1 ippon).
	_ = h.emit(h.devA, "A", MatchStarted, map[string]any{
		"match_id": h.match1,
		"red_id":   h.redID,
		"white_id": h.whiteID,
	}, 0)
	eMen := h.emit(h.devA, "A", PointAwarded, ScoreAction{MatchID: h.match1, CompetitorID: h.redID, Target: "men"}, 0)
	eDo := h.emit(h.devA, "A", PointAwarded, ScoreAction{MatchID: h.match1, CompetitorID: h.redID, Target: "do"}, 0)
	_ = h.emit(h.devA, "A", ScorecardCorrected, ScorecardEdit{
		MatchID: h.match1,
		Amendment: &MarkAmendment{
			Target: eMen.ID,
			Mark:   &ScoreMark{Kind: PointAwarded, CompetitorID: h.redID, Target: "kote"},
		},
	}, 0)
	_ = h.emit(h.devA, "A", ScorecardCorrected, ScorecardEdit{
		MatchID: h.match1,
		Amendment: &MarkAmendment{
			Target: eDo.ID,
			Mark:   &ScoreMark{Kind: PointAwarded, CompetitorID: h.redID, Target: "do", Torikeshi: true},
		},
	}, 0)
	// White gets 2 hansoku -> +1 ippon for Red -> Red now has 2-0 (1 kote + 1 hansoku ippon; Do is torikeshi!).
	_ = h.emit(h.devA, "A", HansokuGiven, ScoreAction{MatchID: h.match1, CompetitorID: h.whiteID}, 0)
	_ = h.emit(h.devA, "A", HansokuGiven, ScoreAction{MatchID: h.match1, CompetitorID: h.whiteID}, 0)
	eEnd := h.emit(h.devA, "A", MatchEnded, ResultPayload{
		MatchID: h.match1,
		Outcome: RecordedOutcome{Kind: OutcomePoints, Winner: h.redID},
	}, 0)

	st := h.state()
	matchEvs := matchEventsFor(h.log.Ordered(), h.match1)
	prev := ReconstructStrandedResult(st, matchEvs, eEnd)
	if !prev.CanAdopt || prev.Adoption == nil {
		t.Fatalf("expected CanAdopt=true for edited+torikeshi+hansoku bout, got warning=%q", prev.Warning)
	}
	if prev.Result.Winner != h.redID || prev.Result.RedIppon != 2 || prev.Result.WhiteIppon != 0 {
		t.Fatalf("derived result = %+v, want Red 2-0", prev.Result)
	}
	rTot, wTot := prev.Score.Totals()
	if rTot != 2 || wTot != 0 || prev.Score.WhiteHansoku != 2 {
		t.Fatalf("score totals = %d-%d (whiteH=%d), want 2-0 (whiteH=2)", rTot, wTot, prev.Score.WhiteHansoku)
	}
	sawTorikeshi, sawKote := false, false
	for _, mk := range prev.Scorecard {
		if mk.Torikeshi && mk.Target == "do" {
			sawTorikeshi = true
		}
		if !mk.Torikeshi && mk.Target == "kote" {
			sawKote = true
		}
		if mk.Origin.Valid() {
			t.Fatalf("expected stripped Origin on adopted scorecard mark, got %v", mk.Origin)
		}
	}
	if !sawTorikeshi || !sawKote {
		t.Fatalf("expected kote and torikeshi do on reconstructed scorecard, got %+v", prev.Scorecard)
	}

	// 2. Superseded-by-source: if devA later voids eEnd, eEnd must NOT be adoptable!
	_ = h.emit(h.devA, "A", ResultVoided, map[string]any{"match_id": h.match1, "note": "mistake"}, 0)
	prevVoided := ReconstructStrandedResult(h.state(), matchEventsFor(h.log.Ordered(), h.match1), eEnd)
	if !prevVoided.SupersededBySource || prevVoided.CanAdopt {
		t.Fatalf("voided source result must set SupersededBySource=true & CanAdopt=false, got %+v", prevVoided)
	}

	// 3. Fusen (Affected set, Winner empty) on scheduled-only match (never started on Main!).
	eFusen := h.emit(h.devB, "B", Fusen, ResultPayload{
		MatchID: schedID,
		Outcome: RecordedOutcome{Kind: OutcomeFusen, Affected: h.whiteID},
	}, 0)
	prevFusen := ReconstructStrandedResult(h.state(), matchEventsFor(h.log.Ordered(), schedID), eFusen)
	if !prevFusen.CanAdopt || prevFusen.Adoption == nil {
		t.Fatalf("Fusen scheduled-only should be adoptable, warning=%q", prevFusen.Warning)
	}
	if prevFusen.Result.Winner != h.redID || prevFusen.Result.RedIppon != 2 || prevFusen.Result.WhiteIppon != 0 {
		t.Fatalf("Fusen derived = %+v, want Red wins 2-0", prevFusen.Result)
	}
	if prevFusen.Adoption.RedID != h.redID || prevFusen.Adoption.WhiteID != h.whiteID {
		t.Fatalf("scheduled-only adoption missing participant IDs: %+v", prevFusen.Adoption)
	}
	h.emit(h.mainID, "M", ResultAdopted, *prevFusen.Adoption, 0)
	if stAfter := h.state(); stAfter.Matches[schedID].Result == nil || stAfter.Matches[schedID].Result.Winner != h.redID {
		t.Fatalf("scheduled-only Fusen adoption did not materialize official winner: %+v", stAfter.Matches[schedID].Result)
	}

	// 4. Kiken due to opponent_foul -> injured competitor (White) WINS!
	eKiken := h.emit(h.devA, "A", Kiken, ResultPayload{
		MatchID: h.match1,
		Outcome: RecordedOutcome{Kind: OutcomeKiken, Affected: h.whiteID, Cause: KikenOpponentFoul},
	}, 0)
	prevKiken := ReconstructStrandedResult(h.state(), matchEventsFor(h.log.Ordered(), h.match1), eKiken)
	if !prevKiken.CanAdopt || prevKiken.Result.Winner != h.whiteID {
		t.Fatalf("Kiken opponent_foul should award win to injured White (%s), got %+v (warn=%q)", h.whiteID, prevKiken.Result, prevKiken.Warning)
	}

	// 5. Tasuki swap (ParticipantCorrected) + genuine accepted pre-takeover mark:
	// devA legitimately starts match2 (with valid assignA) and scores Men (accepted on canonical state),
	// then Main forces transfer to devB; devB continues (without MatchStarted), swaps tasuki,
	// scores Kote for whiteID, and ends the bout (stranded after another force or stale assignment).
	assignA := h.state().Courts[h.courtA].AssignmentEvent
	_ = h.emit(h.devA, "A", MatchStarted, map[string]any{
		"match_id":   h.match2,
		"red_id":     h.whiteID,
		"white_id":   h.redID,
		"assignment": assignA,
	}, 0)
	_ = h.emit(h.devA, "A", PointAwarded, map[string]any{
		"match_id":      h.match2,
		"competitor_id": h.whiteID,
		"target":        "men",
		"assignment":    assignA,
	}, 0)
	// Confirm devA's Men mark is genuinely accepted on canonical match2 before takeover.
	if stMid := h.state(); len(stMid.Matches[h.match2].Scorecard) != 1 {
		t.Fatalf("expected 1 accepted pre-takeover mark on match2, got %+v", stMid.Matches[h.match2].Scorecard)
	}
	forceEv := h.emit(h.mainID, "M", OwnershipForced, OwnershipForce{
		FromCourtID: h.courtA,
		ToCourtID:   h.courtB,
		MatchIDs:    []EntityID{h.match2},
		Note:        "Court A battery died",
	}, 0)
	_ = h.emit(h.devB, "B", ParticipantCorrected, map[string]any{
		"match_id":         h.match2,
		"red_id":           h.redID,
		"white_id":         h.whiteID,
		"note":             "tasuki swapped",
		"owner_generation": forceEv.ID,
	}, 0)
	_ = h.emit(h.devB, "B", PointAwarded, map[string]any{
		"match_id":         h.match2,
		"competitor_id":    h.whiteID,
		"target":           "kote",
		"owner_generation": forceEv.ID,
	}, 0)
	eSwapEnd := h.emit(h.devB, "B", MatchEnded, map[string]any{
		"match_id":         h.match2,
		"outcome":          RecordedOutcome{Kind: OutcomePoints, Winner: h.whiteID},
		"owner_generation": forceEv.ID,
	}, 0)
	prevSwap := ReconstructStrandedResult(h.state(), matchEventsFor(h.log.Ordered(), h.match2), eSwapEnd)
	if !prevSwap.CanAdopt || prevSwap.Adoption == nil {
		t.Fatalf("expected CanAdopt=true for tasuki-swapped takeover bout, got warning=%q", prevSwap.Warning)
	}
	if prevSwap.Result.Winner != h.whiteID || prevSwap.Score.RedIppon != 2 || prevSwap.Score.WhiteIppon != 0 {
		t.Fatalf("tasuki swap derived = %+v / score %+v, want official Red (whiteID) 2-0", prevSwap.Result, prevSwap.Score)
	}

	// 6. BoutStartCancelled MUST clear prior marks so cancelled Men does NOT leak into restarted bout (1-0, not 2-0)!
	_ = h.emit(h.devA, "A", MatchStarted, map[string]any{
		"match_id": match3, "red_id": h.redID, "white_id": h.whiteID,
	}, 0)
	_ = h.emit(h.devA, "A", PointAwarded, ScoreAction{MatchID: match3, CompetitorID: h.redID, Target: "men"}, 0)
	_ = h.emit(h.devA, "A", BoutStartCancelled, BoutStartCancellation{MatchID: match3, Note: "wrong pair"}, 0)
	_ = h.emit(h.devA, "A", MatchStarted, map[string]any{
		"match_id": match3, "red_id": h.redID, "white_id": h.whiteID,
	}, 0)
	_ = h.emit(h.devA, "A", PointAwarded, ScoreAction{MatchID: match3, CompetitorID: h.redID, Target: "kote"}, 0)
	eCancelEnd := h.emit(h.devA, "A", MatchEnded, ResultPayload{
		MatchID: match3,
		Outcome: RecordedOutcome{Kind: OutcomePoints, Winner: h.redID},
	}, 0)
	prevCancel := ReconstructStrandedResult(h.state(), matchEventsFor(h.log.Ordered(), match3), eCancelEnd)
	if !prevCancel.CanAdopt {
		t.Fatalf("restarted bout after BoutStartCancelled should be adoptable, got warning=%q", prevCancel.Warning)
	}
	if r, w := prevCancel.Score.Totals(); r != 1 || w != 0 || len(prevCancel.Scorecard) != 1 || prevCancel.Scorecard[0].Target != "kote" {
		t.Fatalf("cancelled start leaked prior mark! score=%d-%d card=%+v, want 1-0 [kote]", r, w, prevCancel.Scorecard)
	}

	// 7. Changed competitor pairing (offline station fought redID vs whiteID, but canonical match4 is redID vs thirdID):
	// MUST reject auto-adoption so thirdID is never given a loss for a bout they didn't fight!
	_ = h.emit(h.devB, "B", MatchStarted, map[string]any{
		"match_id": match4, "red_id": h.redID, "white_id": h.whiteID,
	}, 0)
	_ = h.emit(h.devB, "B", PointAwarded, ScoreAction{MatchID: match4, CompetitorID: h.redID, Target: "men"}, 0)
	eMismatchEnd := h.emit(h.devB, "B", MatchEnded, map[string]any{
		"match_id": match4,
		"red_id":   h.redID,
		"white_id": h.whiteID,
		"outcome":  RecordedOutcome{Kind: OutcomePoints, Winner: h.redID},
	}, 0)
	prevMismatch := ReconstructStrandedResult(h.state(), matchEventsFor(h.log.Ordered(), match4), eMismatchEnd)
	if prevMismatch.CanAdopt {
		t.Fatalf("changed pairing (A vs B vs canonical A vs C) MUST NOT be auto-adoptable, got %+v", prevMismatch)
	}

	// 8. Earlier-HLC rejected/stranded mark from another station MUST NOT be silently inherited!
	// devB (not owner of courtA) emits a rejected PointAwarded at an earlier wall time;
	// devA independently starts match5, scores 1 Kote, and ends -> must fail closed rather than silently merging devB's rejected mark!
	_ = h.emit(h.devB, "B", PointAwarded, ScoreAction{MatchID: match5, CompetitorID: h.redID, Target: "men"}, 1700000000500)
	_ = h.emit(h.devA, "A", MatchStarted, map[string]any{
		"match_id": match5, "red_id": h.redID, "white_id": h.whiteID,
	}, 1700000009000)
	_ = h.emit(h.devA, "A", PointAwarded, ScoreAction{MatchID: match5, CompetitorID: h.redID, Target: "kote"}, 1700000009100)
	eAmbigEnd := h.emit(h.devA, "A", MatchEnded, ResultPayload{
		MatchID: match5,
		Outcome: RecordedOutcome{Kind: OutcomePoints, Winner: h.redID},
	}, 1700000009200)
	prevAmbig := ReconstructStrandedResult(h.state(), matchEventsFor(h.log.Ordered(), match5), eAmbigEnd)
	if prevAmbig.CanAdopt {
		t.Fatalf("earlier-HLC rejected mark from another station must block live-mark auto-adoption, got %+v", prevAmbig)
	}

	// 9. Successive forced transfers A -> B (gen 1) -> A (gen 2) where A scores White Do
	// in gen 2 with an earlier HLC than B's gen-1 mark -> genOrder MUST catch that gen 2 > gen 1
	// and block auto-adoption rather than leaking White Do into B's 2-0 report!
	t.Run("successive_forced_transfers_gen2_mark_blocked", func(t *testing.T) {
		h2 := newTransferHarness(t)
		aA := h2.state().Courts[h2.courtA].AssignmentEvent
		_ = h2.emit(h2.devA, "A", MatchStarted, map[string]any{
			"match_id": h2.match1, "red_id": h2.redID, "white_id": h2.whiteID, "assignment": aA,
		}, 1700000010000)
		_ = h2.emit(h2.devA, "A", PointAwarded, map[string]any{
			"match_id": h2.match1, "competitor_id": h2.redID, "target": "men", "assignment": aA,
		}, 1700000010100)
		forceAB := h2.emit(h2.mainID, "M", OwnershipForced, OwnershipForce{
			FromCourtID: h2.courtA,
			ToCourtID:   h2.courtB,
			MatchIDs:    []EntityID{h2.match1},
			Note:        "force A->B",
		}, 1700000010200)
		if st1 := h2.state(); st1.Matches[h2.match1].OwnerGeneration != forceAB.ID {
			t.Fatalf("forceAB did not apply: gen=%v want %v", st1.Matches[h2.match1].OwnerGeneration, forceAB.ID)
		}
		forceBA := h2.emit(h2.mainID, "M", OwnershipForced, OwnershipForce{
			FromCourtID:         h2.courtB,
			ToCourtID:           h2.courtA,
			MatchIDs:            []EntityID{h2.match1},
			ExpectedGenerations: map[EntityID]EventID{h2.match1: forceAB.ID},
			Note:                "force B->A",
		}, 1700000010300)
		if st2 := h2.state(); st2.Matches[h2.match1].OwnerGeneration != forceBA.ID {
			t.Fatalf("forceBA did not apply: gen=%v want %v", st2.Matches[h2.match1].OwnerGeneration, forceBA.ID)
		}
		// Court A records White Do in gen 2 (accepted on canonical match1) with HLC earlier than B's gen-1 mark.
		doEv := h2.emit(h2.devA, "A", PointAwarded, map[string]any{
			"match_id": h2.match1, "competitor_id": h2.whiteID, "target": "do", "assignment": aA, "owner_generation": forceBA.ID,
		}, 1700000010400)
		if st3 := h2.state(); !st3.AcceptedEvents[doEv.ID] {
			t.Fatalf("expected gen-2 White Do to be accepted on canonical state")
		}
		// Offline Court B still thinks it owns gen 1 (forceAB.ID), records Red Kote and ends 2-0!
		_ = h2.emit(h2.devB, "B", PointAwarded, map[string]any{
			"match_id": h2.match1, "competitor_id": h2.redID, "target": "kote", "owner_generation": forceAB.ID,
		}, 1700000011000)
		eGen2Leak := h2.emit(h2.devB, "B", MatchEnded, map[string]any{
			"match_id": h2.match1, "outcome": RecordedOutcome{Kind: OutcomePoints, Winner: h2.redID}, "owner_generation": forceAB.ID,
		}, 1700000011100)
		prevGen2 := ReconstructStrandedResult(h2.state(), matchEventsFor(h2.log.Ordered(), h2.match1), eGen2Leak)
		if prevGen2.CanAdopt {
			t.Fatalf("successive forced transfer gen-2 mark MUST NOT leak into gen-1 report (should block adoption), got %+v", prevGen2)
		}
	})

	// 10. Rejected non-owner BoutStartCancelled (not in ReviewInbox, only rejected by fold)
	// with an earlier HLC than B's first event MUST NOT wipe A's accepted Men mark!
	t.Run("rejected_non_owner_cancel_does_not_wipe_accepted_mark", func(t *testing.T) {
		h3 := newTransferHarness(t)
		aA := h3.state().Courts[h3.courtA].AssignmentEvent
		_ = h3.emit(h3.devA, "A", MatchStarted, map[string]any{
			"match_id": h3.match1, "red_id": h3.redID, "white_id": h3.whiteID, "assignment": aA,
		}, 1700000020000)
		menEv := h3.emit(h3.devA, "A", PointAwarded, map[string]any{
			"match_id": h3.match1, "competitor_id": h3.redID, "target": "men", "assignment": aA,
		}, 1700000020100)
		force7 := h3.emit(h3.mainID, "M", OwnershipForced, OwnershipForce{
			FromCourtID: h3.courtA,
			ToCourtID:   h3.courtB,
			MatchIDs:    []EntityID{h3.match1},
			Note:        "force A->B",
		}, 1700000020200)
		// Court A (now non-owner!) tries to cancel start offline — rejected by match_fold without ReviewInbox!
		cancelEv := h3.emit(h3.devA, "A", BoutStartCancelled, map[string]any{
			"match_id": h3.match1, "note": "stale cancel", "assignment": aA,
		}, 1700000020300)
		stMid := h3.state()
		if stMid.Matches[h3.match1].OwnerGeneration != force7.ID || !stMid.AcceptedEvents[menEv.ID] || stMid.AcceptedEvents[cancelEv.ID] {
			t.Fatalf("unexpected mid state: gen=%v menAccepted=%v cancelAccepted=%v", stMid.Matches[h3.match1].OwnerGeneration, stMid.AcceptedEvents[menEv.ID], stMid.AcceptedEvents[cancelEv.ID])
		}
		// Court B continues from A's accepted Men, records Kote, and confirms 2-0!
		_ = h3.emit(h3.devB, "B", PointAwarded, map[string]any{
			"match_id": h3.match1, "competitor_id": h3.redID, "target": "kote", "owner_generation": force7.ID,
		}, 1700000021000)
		eRejCancel := h3.emit(h3.devB, "B", MatchEnded, map[string]any{
			"match_id": h3.match1, "outcome": RecordedOutcome{Kind: OutcomePoints, Winner: h3.redID}, "owner_generation": force7.ID,
		}, 1700000021100)
		prevRejCancel := ReconstructStrandedResult(h3.state(), matchEventsFor(h3.log.Ordered(), h3.match1), eRejCancel)
		if !prevRejCancel.CanAdopt {
			t.Fatalf("rejected non-owner BoutStartCancelled should not block valid takeover adoption, got warning=%q", prevRejCancel.Warning)
		}
		if r, w := prevRejCancel.Score.Totals(); r != 2 || w != 0 {
			t.Fatalf("rejected non-owner cancel wiped accepted Men! score=%d-%d, want 2-0", r, w)
		}
	})

	// 11. Accepted BoutStartCancelled from a LATER ownership generation (A->B gen 1 -> A gen 2 cancel)
	// on an Elimination bout MUST NOT silently wipe A's gen-0 Men and produce a bogus 1-0 adoptable report!
	t.Run("later_generation_accepted_cancel_blocks_adoption", func(t *testing.T) {
		h4 := newTransferHarness(t)
		elimID := EntityID("10000000-0000-4000-8000-000000000088")
		h4.emit(h4.mainID, "M", StageDefined, Stage{
			ID:            elimID,
			DivisionID:    h4.divID,
			Name:          "Bracket",
			Kind:          Elimination,
			CompetitorIDs: []EntityID{h4.redID, h4.whiteID},
		}, 1700000029000)
		elimMatch := EntityID("10000000-0000-4000-8000-000000000089")
		h4.emit(h4.mainID, "M", ScheduledMatchDefined, ScheduledMatchDefinition{
			ID:        elimMatch,
			StageID:   elimID,
			CourtID:   h4.courtA,
			Round:     1,
			Position:  1,
			MatchCode: "E-1",
			Red:       ScheduleSlot{CompetitorID: h4.redID},
			White:     ScheduleSlot{CompetitorID: h4.whiteID},
		}, 1700000029100)
		aA := h4.state().Courts[h4.courtA].AssignmentEvent
		_ = h4.emit(h4.devA, "A", MatchStarted, map[string]any{
			"match_id": elimMatch, "red_id": h4.redID, "white_id": h4.whiteID, "assignment": aA,
		}, 1700000030000)
		_ = h4.emit(h4.devA, "A", PointAwarded, map[string]any{
			"match_id": elimMatch, "competitor_id": h4.redID, "target": "men", "assignment": aA,
		}, 1700000030100)
		forceAB := h4.emit(h4.mainID, "M", OwnershipForced, OwnershipForce{
			FromCourtID: h4.courtA,
			ToCourtID:   h4.courtB,
			MatchIDs:    []EntityID{elimMatch},
			Note:        "force A->B",
		}, 1700000030200)
		forceBA := h4.emit(h4.mainID, "M", OwnershipForced, OwnershipForce{
			FromCourtID:         h4.courtB,
			ToCourtID:           h4.courtA,
			MatchIDs:            []EntityID{elimMatch},
			ExpectedGenerations: map[EntityID]EventID{elimMatch: forceAB.ID},
			Note:                "force B->A",
		}, 1700000030300)
		cancelGen2 := h4.emit(h4.devA, "A", BoutStartCancelled, map[string]any{
			"match_id": elimMatch, "note": "reset in gen 2", "assignment": aA, "owner_generation": forceBA.ID,
		}, 1700000030400)
		if stMid := h4.state(); !stMid.AcceptedEvents[cancelGen2.ID] {
			t.Fatalf("expected gen-2 BoutStartCancelled to be accepted on elimination bout")
		}
		// Offline Court B on gen 1 scores Red Kote and confirms 2-0!
		_ = h4.emit(h4.devB, "B", PointAwarded, map[string]any{
			"match_id": elimMatch, "competitor_id": h4.redID, "target": "kote", "owner_generation": forceAB.ID,
		}, 1700000031000)
		eCancelGen2 := h4.emit(h4.devB, "B", MatchEnded, map[string]any{
			"match_id": elimMatch, "outcome": RecordedOutcome{Kind: OutcomePoints, Winner: h4.redID}, "owner_generation": forceAB.ID,
		}, 1700000031100)
		prevCancelGen2 := ReconstructStrandedResult(h4.state(), matchEventsFor(h4.log.Ordered(), elimMatch), eCancelGen2)
		if prevCancelGen2.CanAdopt {
			t.Fatalf("later-generation accepted cancel MUST block auto-adoption instead of emitting bogus 1-0, got %+v", prevCancelGen2)
		}
	})
}

func matchEventsFor(all []Event, id EntityID) []Event {
	var out []Event
	for _, ev := range all {
		if slices.Contains(MatchIDsForEvent(ev), id) {
			out = append(out, ev)
		}
	}
	return out
}
