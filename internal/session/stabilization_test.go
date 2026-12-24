package session

import (
	"slices"
	"testing"

	"github.com/kevin-buckham/shinpanda/internal/core"
)

func TestStabilizationSessionCourtRecoveryAndGuards(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	v, err := s.Create("s1", "Club Night")
	if err != nil {
		t.Fatal(err)
	}
	v, err = s.Prepare(v.ID, "register", "reg1", "", PreparationCommand{Group: "Juniors", Dojo: "UVIC", Names: []string{"Mara Chen", "Emi Kato", "Ken Sato"}})
	if err != nil {
		t.Fatal(err)
	}
	// Preview draw with shuffle, generate matches, check permanent match codes, then discard and re-generate.
	prev, err := s.PreviewDraw(v.ID, "Juniors", "single", "shuffle", 42)
	if err != nil {
		t.Fatal(err)
	}
	if prev.EntrantCount != 3 || prev.MatchCount != 2 {
		t.Fatalf("unexpected 3-person single preview: %+v", prev)
	}
	v, err = s.Prepare(v.ID, "prepare", "draw1", "", PreparationCommand{Group: "Juniors", Format: "single", OrderMode: "shuffle", Seed: 42})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Activities) != 1 || !v.Activities[0].CanDiscard {
		t.Fatalf("expected discardable activity before start, got %+v", v.Activities)
	}
	if v.Queue[0].MatchCode == "" {
		t.Fatalf("expected permanent match code on generated match, got %+v", v.Queue[0])
	}
	// 3-person single elimination must emit exactly 1 Third place (not 2 Shared thirds for a bye semifinal).
	thirds := 0
	for _, pl := range v.Placements {
		if pl.Label == "Shared third" {
			t.Fatalf("3-person single elimination should emit single Third place, not Shared third: %+v", v.Placements)
		}
		if pl.Label == "Third place" {
			thirds++
		}
	}
	if thirds != 1 {
		t.Fatalf("expected exactly 1 Third place in 3-person single elimination, got %d (%+v)", thirds, v.Placements)
	}

	// Discard draw before first start, then regenerate as round-robin.
	v, err = s.Prepare(v.ID, "discard-draw", "disc1", "", PreparationCommand{Group: "Juniors"})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Activities) != 0 || len(v.Queue) != 0 {
		t.Fatalf("expected empty draw after discard, got activities=%d queue=%d", len(v.Activities), len(v.Queue))
	}
	v, err = s.Prepare(v.ID, "prepare", "draw2", "", PreparationCommand{Group: "Juniors", Format: "round-robin"})
	if err != nil {
		t.Fatal(err)
	}
	first := v.Queue[0]

	// Start first bout, add Men, then cancel start -> returns to queue cleanly.
	v, err = s.StartScheduledWithOptions(v.ID, "start1", string(first.ID), string(first.RedID), string(first.WhiteID), false)
	if err != nil {
		t.Fatal(err)
	}
	v, err = s.Mark(v.ID, "m1", v.Active.ID, "red", "men", "Alex")
	if err != nil {
		t.Fatal(err)
	}
	v, err = s.CancelStart(v.ID, "cancel1", v.Active.ID, "Alex", "wrong pair")
	if err != nil {
		t.Fatal(err)
	}
	if v.Active != nil {
		t.Fatalf("expected no active bout after CancelStart, got %+v", v.Active)
	}

	// Restart bout, record Men, swap keeping marks with Red colour, then guard stale tab!
	v, err = s.StartScheduledWithOptions(v.ID, "start2", string(first.ID), string(first.RedID), string(first.WhiteID), false)
	if err != nil {
		t.Fatal(err)
	}
	v, err = s.Mark(v.ID, "m2", v.Active.ID, "red", "men", "Alex")
	if err != nil {
		t.Fatal(err)
	}
	oldRev := v.Active.Match.ScorecardEvent
	oldRedID := string(v.Active.Match.RedID)
	v, err = s.SwapSidesWithOptions(v.ID, "swap1", v.Active.ID, "Alex", true, &oldRev)
	if err != nil {
		t.Fatal(err)
	}
	if r, w := v.Active.Match.Score.Totals(); r != 1 || w != 0 {
		t.Fatalf("expected Men to remain on Red after keepMarksWithSide swap, got %d-%d", r, w)
	}
	// Stale tab trying to mark with old revision / old red ID must be rejected!
	if _, err := s.MarkWithGuard(v.ID, "stale-m", v.Active.ID, "red", "kote", "Alex", oldRedID, &oldRev); err == nil {
		t.Fatal("expected stale tab mark to be rejected after swap")
	}

	// Men -> Kote after keep-colour swap must keep the point on the SWAPPED Red competitor (P0-5)!
	swappedRedID := v.Active.Match.RedID
	origMark := v.Active.Match.Scorecard[0].Origin
	curRev := v.Active.Match.ScorecardEvent
	v, err = s.EditLiveMark(v.ID, "edit1", v.Active.ID, "Alex", "kote", origMark, curRev)
	if err != nil {
		t.Fatal(err)
	}
	if r, w := v.Active.Match.Score.Totals(); r != 1 || w != 0 || v.Active.Match.Scorecard[0].CompetitorID != swappedRedID {
		t.Fatalf("expected Men->Kote after keep-colour swap to remain on swapped Red (%s), got score=%d-%d mark=%+v", swappedRedID, r, w, v.Active.Match.Scorecard[0])
	}
	curRev = v.Active.Match.ScorecardEvent
	v, err = s.UndoMark(v.ID, "tori1", v.Active.ID, "Alex", "torikeshi", origMark, curRev)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Active.Match.Scorecard) != 1 || v.Active.Match.Scorecard[0].Target != "kote" || !v.Active.Match.Scorecard[0].Torikeshi {
		t.Fatalf("expected cancelled Kote after Men->Kote->Torikeshi, got %+v", v.Active.Match.Scorecard)
	}

	// Confirm as kiken -> verify InjuryHold on roster -> ClearInjury -> verify hold cleared!
	injuredSide := "white"
	injuredID := v.Active.Match.WhiteID
	v, err = s.Confirm(v.ID, "conf1", v.Active.ID, "kiken:"+injuredSide+":self", "Alex")
	if err != nil {
		t.Fatal(err)
	}
	var heldEntry RosterEntry
	for _, r := range v.Roster {
		if r.ID == injuredID {
			heldEntry = r
		}
	}
	if !heldEntry.InjuryHold || heldEntry.InjuryEvent == "" || heldEntry.InjuryMatchID == "" {
		t.Fatalf("expected InjuryHold surfaced on roster after kiken, got %+v", heldEntry)
	}
	injEvt, err := core.ParseEventID(heldEntry.InjuryEvent)
	if err != nil {
		t.Fatal(err)
	}
	v, err = s.ClearInjury(v.ID, "clear1", string(heldEntry.InjuryMatchID), string(injuredID), "Dr. Lee", injEvt)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range v.Roster {
		if r.ID == injuredID && r.InjuryHold {
			t.Fatalf("expected InjuryHold cleared after ClearInjury, got %+v", r)
		}
	}

	// Verify paper check, complete second bout, then correct first bout -> history order stays [first, second]!
	firstEvt := v.History[0].Match.ResultEvent
	v, err = s.VerifyPaper(v.ID, "pv1", string(first.ID), "Shinpan", "sheet 1", firstEvt)
	if err != nil {
		t.Fatal(err)
	}
	if !v.Queue[0].PaperVerified {
		t.Fatalf("expected PaperVerified=true on queue row 0, got %+v", v.Queue[0])
	}
	second := v.Queue[1]
	v, err = s.ScheduledPaper(v.ID, "sp2", string(second.ID), string(second.RedID), string(second.WhiteID), "red", "Alex", core.ResultPayload{Source: "paper", ScoreUnreported: true})
	if err != nil {
		t.Fatal(err)
	}
	// Correct bout 1: History order must remain [first, second] AND bout 1 paper check must clear!
	v, err = s.Correct(v.ID, "corr1", string(first.ID), "red", "Alex", &core.BoutScore{RedIppon: 2}, nil, firstEvt)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.History) != 2 || v.History[0].ID != string(first.ID) || v.History[1].ID != string(second.ID) {
		t.Fatalf("expected original completion order preserved after correcting bout 1, got %s then %s", v.History[0].ID, v.History[1].ID)
	}
	if v.Queue[0].PaperVerified {
		t.Fatalf("expected paper verification invalidated after correction")
	}

	// Start third bout live, then void bout 2 WHILE third bout is active (P0-4) and retry void (P1-10)!
	third := v.Queue[2]
	v, err = s.StartScheduledWithOptions(v.ID, "start3", string(third.ID), string(third.RedID), string(third.WhiteID), false)
	if err != nil {
		t.Fatal(err)
	}
	secondEvt := v.History[1].Match.ResultEvent
	v, err = s.VoidResult(v.ID, "void2", string(second.ID), "Alex", "entered wrong bout", secondEvt)
	if err != nil {
		t.Fatal(err)
	}
	// Retry void with same request ID must succeed idempotently.
	v, err = s.VoidResult(v.ID, "void2", string(second.ID), "Alex", "entered wrong bout", secondEvt)
	if err != nil {
		t.Fatalf("retry VoidResult failed: %v", err)
	}
	if len(v.History) != 1 || v.Active == nil || v.Active.ID != string(third.ID) {
		t.Fatalf("expected 1 completed bout and third bout still active after voiding bout 2, got hist=%d active=%+v", len(v.History), v.Active)
	}
	// Voided paper bout 2 must return to Ready in Queue (P1-11).
	foundReadySecond := false
	for _, q := range v.Queue {
		if q.ID == second.ID && q.Ready && !q.Done && !q.Started {
			foundReadySecond = true
		}
	}
	if !foundReadySecond {
		t.Fatalf("expected voided paper bout %s to return to Ready in queue, got %+v", second.ID, v.Queue)
	}
	// Cancel third bout and retry cancel idempotently.
	v, err = s.CancelStart(v.ID, "cancel3", v.Active.ID, "Alex", "test cancel")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CancelStart(v.ID, "cancel3", string(third.ID), "Alex", "test cancel"); err != nil {
		t.Fatalf("retry CancelStart failed: %v", err)
	}

	// Backup and Restore flow — AND verify we can actually score & confirm AFTER restoring (P0-1, P0-2, P0-3)!
	binfo, err := s.BackupSession(v.ID)
	if err != nil {
		t.Fatal(err)
	}
	backups, err := s.ListBackups()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(backups, func(b BackupInfo) bool { return b.Filename == binfo.Filename }) {
		t.Fatalf("expected backup %s in ListBackups, got %+v", binfo.Filename, backups)
	}
	restored, err := s.RestoreBackup(binfo.Filename)
	if err != nil {
		t.Fatal(err)
	}
	if restored.ID != v.ID || restored.Completed != 1 {
		t.Fatalf("expected restored summary matching session, got %+v", restored)
	}
	// Score and confirm bout 2 AFTER restore to prove active_writer was safely resumed!
	v, err = s.StartScheduledWithOptions(v.ID, "post-restore-start", string(second.ID), string(second.RedID), string(second.WhiteID), false)
	if err != nil {
		t.Fatalf("StartScheduled after restore failed: %v", err)
	}
	v, err = s.Mark(v.ID, "post-restore-m1", v.Active.ID, "red", "men", "Alex")
	if err != nil {
		t.Fatalf("Mark after restore failed: %v", err)
	}
	v, err = s.Confirm(v.ID, "post-restore-conf", v.Active.ID, "red", "Alex")
	if err != nil {
		t.Fatalf("Confirm after restore failed: %v", err)
	}
	if v.Completed != 2 {
		t.Fatalf("expected 2 completed bouts after post-restore confirm, got %d", v.Completed)
	}
	// Verify rolling auto-backup updated cleanly to contain BOTH confirmed bouts (P0-3)!
	autoName := "auto-" + v.ID + ".sqlite"
	autoRestored, err := s.RestoreBackup(autoName)
	if err != nil {
		t.Fatalf("RestoreBackup of rolling auto-backup failed: %v", err)
	}
	if autoRestored.Completed != 2 {
		t.Fatalf("expected rolling auto-backup to include both confirmed bouts, got %d", autoRestored.Completed)
	}
}
