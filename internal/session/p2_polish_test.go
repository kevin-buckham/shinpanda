package session_test

import (
	"testing"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/session"
)

func TestFloorBoardRecentTransferOutcomesAndReviewInboxAdoption(t *testing.T) {
	mainSvc, err := session.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open main: %v", err)
	}
	defer func() { _ = mainSvc.Close() }()

	courtBSvc, err := session.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open courtB: %v", err)
	}
	defer func() { _ = courtBSvc.Close() }()

	v, err := mainSvc.CreateWithOptions("req-create", session.CreateOptions{
		Name: "P2 Polish Taikai",
		Mode: "club",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	sid := v.ID

	_, err = mainSvc.Prepare(sid, "register", "req-reg", "", session.PreparationCommand{
		Group: "Juniors",
		People: []session.RegistrationPerson{
			{Name: "Kenji Sato", Dojo: "UVic"},
			{Name: "Hana Mori", Dojo: "Steveston"},
			{Name: "Ren Tanaka", Dojo: "Renbu"},
			{Name: "Yuki Ito", Dojo: "Victoria"},
		},
	})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	v, err = mainSvc.Prepare(sid, "prepare", "req-draw", "", session.PreparationCommand{
		Group:  "Juniors",
		Format: "round-robin",
	})
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if len(v.Queue) < 3 {
		t.Fatalf("expected >=3 bouts, got %d", len(v.Queue))
	}

	ov, err := mainSvc.AddCourt(sid, "req-add-b", "Court B", "HT")
	if err != nil {
		t.Fatalf("add court B: %v", err)
	}
	var courtAID, courtBID core.EntityID
	for _, c := range ov.Courts {
		if c.Name == "Court A" {
			courtAID = c.CourtID
		} else if c.Name == "Court B" {
			courtBID = c.CourtID
		}
	}

	// Enroll Court B via USB single-trip invite assigned to Court B.
	enrollBytes, _, _, err := mainSvc.CreateEnrollBundle(sid, "Court B", core.RoleCourt, courtBID, "HT", "req-inv-b")
	if err != nil {
		t.Fatalf("create enroll: %v", err)
	}
	if _, _, err := courtBSvc.AcceptEnrollBundle(enrollBytes, "Court B", "CB"); err != nil {
		t.Fatalf("accept enroll: %v", err)
	}
	// Sync Court B's DeviceInviteClaimed back to Main via .ktpack.
	packB, _, err := courtBSvc.ExportPack(sid)
	if err != nil {
		t.Fatalf("export pack B: %v", err)
	}
	if _, err := mainSvc.ImportPack(sid, packB); err != nil {
		t.Fatalf("import pack B on Main: %v", err)
	}

	// Move bouts 0 and 1 to Court B so Court B owns both.
	b0, b1 := v.Queue[0], v.Queue[1]
	if _, err := mainSvc.RequestMatchTransfer(sid, "req-move-ab", "HT", courtAID, courtBID, []core.EntityID{b0.ID, b1.ID}, "Initial balance", ""); err != nil {
		t.Fatalf("move A->B: %v", err)
	}
	packMain1, _, err := mainSvc.ExportPack(sid)
	if err != nil {
		t.Fatalf("export Main 1: %v", err)
	}
	if _, err := courtBSvc.ImportPack(sid, packMain1); err != nil {
		t.Fatalf("import Main 1 on B: %v", err)
	}

	// Court B starts b0 (so b0 CANNOT be auto-acked back to Court A!), leaving b1 unstarted.
	if _, err := courtBSvc.StartScheduled(sid, "req-b-start0", string(b0.ID), string(b0.RedID), string(b0.WhiteID)); err != nil {
		t.Fatalf("Court B start b0: %v", err)
	}

	// Head Table (unaware b0 just started) requests moving BOTH b0 and b1 back from B -> A.
	if _, err := mainSvc.RequestMatchTransfer(sid, "req-move-ba", "HT", courtBID, courtAID, []core.EntityID{b0.ID, b1.ID}, "Rebalance", ""); err != nil {
		t.Fatalf("request B->A: %v", err)
	}
	packMain2, _, err := mainSvc.ExportPack(sid)
	if err != nil {
		t.Fatalf("export Main 2: %v", err)
	}
	// Importing on Court B triggers transactional auto-ack: b1 accepted, b0 declined (already started)!
	if _, err := courtBSvc.ImportPack(sid, packMain2); err != nil {
		t.Fatalf("import Main 2 on B: %v", err)
	}
	packB2, _, err := courtBSvc.ExportPack(sid)
	if err != nil {
		t.Fatalf("export pack B2: %v", err)
	}
	if _, err := mainSvc.ImportPack(sid, packB2); err != nil {
		t.Fatalf("import pack B2 on Main: %v", err)
	}

	// Verify RecentTransferOutcomes reports 1 moved (b1) and 1 declined (b0)!
	fb, err := mainSvc.FloorBoard(sid)
	if err != nil {
		t.Fatalf("floorboard: %v", err)
	}
	if len(fb.RecentTransferOutcomes) != 1 {
		t.Fatalf("expected 1 recent transfer outcome with declined bout, got %+v", fb.RecentTransferOutcomes)
	}
	out := fb.RecentTransferOutcomes[0]
	if len(out.MovedCodes) != 1 || out.MovedCodes[0] != b1.MatchCode {
		t.Fatalf("MovedCodes = %v, want [%s]", out.MovedCodes, b1.MatchCode)
	}
	if len(out.Declined) != 1 || out.Declined[0].MatchCode != b0.MatchCode || out.Declined[0].Reason == "" {
		t.Fatalf("Declined = %+v, want [%s with reason]", out.Declined, b0.MatchCode)
	}

	// Now test ReviewInbox scorecard reconstruction + in-place AdoptResult!
	// Main forces b0 off Court B while Court B is offline and finishes scoring b0 (2-0).
	if _, err := mainSvc.ForceMatchTransfer(sid, "req-force-b0", "HT", "", courtBID, courtAID, []core.EntityID{b0.ID}, "Court B offline", ""); err != nil {
		t.Fatalf("force b0: %v", err)
	}
	// Offline Court B records 2 marks and confirms b0 -> will land in Main's ReviewInbox on sync!
	if _, err := courtBSvc.Mark(sid, "req-b-m1", string(b0.ID), "red", "men", "CB"); err != nil {
		t.Fatalf("Court B mark 1: %v", err)
	}
	if _, err := courtBSvc.Mark(sid, "req-b-m2", string(b0.ID), "red", "kote", "CB"); err != nil {
		t.Fatalf("Court B mark 2: %v", err)
	}
	if _, err := courtBSvc.Confirm(sid, "req-b-conf", string(b0.ID), "red", "CB"); err != nil {
		t.Fatalf("Court B confirm: %v", err)
	}
	packB3, _, err := courtBSvc.ExportPack(sid)
	if err != nil {
		t.Fatalf("export pack B3: %v", err)
	}
	if _, err := mainSvc.ImportPack(sid, packB3); err != nil {
		t.Fatalf("import pack B3 on Main: %v", err)
	}

	ovMain, err := mainSvc.SyncOverview(sid)
	if err != nil {
		t.Fatalf("sync overview: %v", err)
	}
	var adoptable *session.ReviewInboxDetail
	for i := range ovMain.ReviewInboxDetails {
		d := &ovMain.ReviewInboxDetails[i]
		if d.CanAdopt && d.ProposedAdoption != nil {
			adoptable = d
			break
		}
	}
	if adoptable == nil {
		t.Fatalf("expected an adoptable ReviewInboxDetail with reconstructed scorecard, got %+v", ovMain.ReviewInboxDetails)
	}
	if adoptable.MatchCode != b0.MatchCode {
		t.Fatalf("MatchCode = %q, want %q", adoptable.MatchCode, b0.MatchCode)
	}
	if adoptable.EventIDStr == "" || adoptable.EventType != string(core.MatchEnded) {
		t.Fatalf("expected canonical EventIDStr and EventType=MatchEnded, got id=%q type=%q", adoptable.EventIDStr, adoptable.EventType)
	}
	if adoptable.StrandedMarks == "" || adoptable.StrandedSummary == "" {
		t.Fatalf("expected reconstructed stranded summary and marks, got %+v", adoptable)
	}
	if adoptable.AlreadyAdopted {
		t.Fatal("should not be marked AlreadyAdopted yet")
	}
	if adoptable.ProposedAdoption.Scorecard == nil || len(*adoptable.ProposedAdoption.Scorecard) != 2 {
		t.Fatalf("expected 2 reconstructed marks on ProposedAdoption, got %+v", adoptable.ProposedAdoption.Scorecard)
	}

	// Tampered/stale proposal for an inbox-backed SourceEventID MUST be rejected
	// atomically at write time (including provenance fields SourceTournamentID / SourceMatchID),
	// while supplying an operator Note is allowed!
	tampered := *adoptable.ProposedAdoption
	tampered.Outcome = core.RecordedOutcome{Kind: core.OutcomePoints, Winner: b0.WhiteID}
	if _, err := mainSvc.AdoptResult(sid, "req-adopt-tampered", "HT", tampered); err == nil {
		t.Fatal("expected AdoptResult to reject tampered/mismatched inbox proposal winner")
	}
	tamperedTourn := *adoptable.ProposedAdoption
	tamperedTourn.SourceTournamentID = core.EntityID("90000000-0000-4000-8000-000000000001")
	if _, err := mainSvc.AdoptResult(sid, "req-adopt-tampered-tourn", "HT", tamperedTourn); err == nil {
		t.Fatal("expected AdoptResult to reject tampered SourceTournamentID")
	}
	tamperedMatch := *adoptable.ProposedAdoption
	tamperedMatch.SourceMatchID = core.EntityID("90000000-0000-4000-8000-000000000002")
	if _, err := mainSvc.AdoptResult(sid, "req-adopt-tampered-match", "HT", tamperedMatch); err == nil {
		t.Fatal("expected AdoptResult to reject tampered SourceMatchID")
	}

	// Adopt the stranded result directly using ProposedAdoption (with operator Note)!
	withNote := *adoptable.ProposedAdoption
	withNote.Note = "Verified against Court B paper scoresheet"
	if _, err := mainSvc.AdoptResult(sid, "req-adopt-b0", "HT", withNote); err != nil {
		t.Fatalf("AdoptResult: %v", err)
	}
	// Retrying the exact same committed requestID must remain idempotent!
	if _, err := mainSvc.AdoptResult(sid, "req-adopt-b0", "HT", withNote); err != nil {
		t.Fatalf("idempotent retry of AdoptResult failed: %v", err)
	}
	ovAfter, err := mainSvc.SyncOverview(sid)
	if err != nil {
		t.Fatalf("sync overview after adopt: %v", err)
	}
	foundAdopted := false
	for _, d := range ovAfter.ReviewInboxDetails {
		if d.EventID == adoptable.EventID && d.AlreadyAdopted {
			foundAdopted = true
		}
	}
	if !foundAdopted {
		t.Fatalf("expected AlreadyAdopted=true after AdoptResult, got %+v", ovAfter.ReviewInboxDetails)
	}
	mainAfter, err := mainSvc.Get(sid)
	if err != nil {
		t.Fatalf("get main after adopt: %v", err)
	}
	if mainAfter.Completed != 1 || len(mainAfter.History) != 1 {
		t.Fatalf("expected 1 completed bout after adoption, got completed=%d history=%d", mainAfter.Completed, len(mainAfter.History))
	}
	adoptedBout := mainAfter.History[0]
	if adoptedBout.Match.Result == nil || adoptedBout.Match.Result.Winner != b0.RedID {
		t.Fatalf("adopted winner = %+v, want %s", adoptedBout.Match.Result, b0.RedID)
	}
	if r, w := adoptedBout.Match.Score.Totals(); r != 2 || w != 0 {
		t.Fatalf("adopted score = %d-%d, want 2-0", r, w)
	}
	if adoptedBout.Match.InterruptedTakeover {
		t.Fatal("adoption must clear InterruptedTakeover flag")
	}

	// Verify superseding adoption rejects stale revision and accepts exact active revision!
	bogusSup := core.EventID{Device: "stale", Seq: 999}
	supAdoption := core.ResultAdoption{
		MatchID:       b0.ID,
		SourceEventID: core.EventID{Device: "manual", Seq: 1},
		Outcome:       core.RecordedOutcome{Kind: core.OutcomeHantei, Winner: b0.WhiteID},
		Score:         &core.BoutScore{RedIppon: 1, WhiteIppon: 1},
		Note:          "Paper verification override",
	}
	if _, err := mainSvc.AdoptResult(sid, "req-adopt-stale-sup", "HT", supAdoption, bogusSup); err == nil {
		t.Fatal("expected stale supersedes event ID to be rejected")
	}
	if _, err := mainSvc.AdoptResult(sid, "req-adopt-valid-sup", "HT", supAdoption, adoptedBout.Match.ResultEvent); err != nil {
		t.Fatalf("valid superseding adoption failed: %v", err)
	}
	mainSup, err := mainSvc.Get(sid)
	if err != nil {
		t.Fatalf("get main after supersede: %v", err)
	}
	if mainSup.History[0].Match.Result.Winner != b0.WhiteID {
		t.Fatalf("superseding adoption did not update official winner: %+v", mainSup.History[0].Match.Result)
	}

	// Verify write-time inbox eligibility revalidation: if a stranded report is later
	// voided by its reporting station, submitting its stale ProposedAdoption directly to
	// AdoptResult MUST be rejected with conflictError!
	if len(v.Queue) >= 3 {
		b2 := v.Queue[2]
		if _, err := mainSvc.RequestMatchTransfer(sid, "req-move-b2", "HT", courtAID, courtBID, []core.EntityID{b2.ID}, "Assign b2", ""); err != nil {
			t.Fatalf("move b2 to B: %v", err)
		}
		packB2Assign, _, err := mainSvc.ExportPack(sid)
		if err != nil {
			t.Fatalf("export b2 assign: %v", err)
		}
		if _, err := courtBSvc.ImportPack(sid, packB2Assign); err != nil {
			t.Fatalf("import b2 assign on B: %v", err)
		}
		if _, err := courtBSvc.StartScheduled(sid, "cb-start-2", string(b2.ID), string(b2.RedID), string(b2.WhiteID)); err != nil {
			t.Fatalf("courtB start b2: %v", err)
		}
		if _, err := courtBSvc.Mark(sid, "cb-m2-1", string(b2.ID), "red", "men", "CB"); err != nil {
			t.Fatalf("courtB mark b2: %v", err)
		}
		if _, err := courtBSvc.Confirm(sid, "cb-end-2", string(b2.ID), "red", "CB"); err != nil {
			t.Fatalf("courtB confirm b2: %v", err)
		}
		// Force b2 back to Court A on Main BEFORE importing Court B's confirmation so it lands in Review Inbox.
		if _, err := mainSvc.ForceMatchTransfer(sid, "req-force-b2", "HT", "", courtBID, courtAID, []core.EntityID{b2.ID}, "rebalance", ""); err != nil {
			t.Fatalf("force b2 back: %v", err)
		}
		packPreVoid, _, err := courtBSvc.ExportPack(sid)
		if err != nil {
			t.Fatalf("export b2 pre-void: %v", err)
		}
		if _, err := mainSvc.ImportPack(sid, packPreVoid); err != nil {
			t.Fatalf("import b2 pre-void on Main: %v", err)
		}
		ovPreVoid, err := mainSvc.SyncOverview(sid)
		if err != nil {
			t.Fatalf("sync overview pre-void: %v", err)
		}
		var b2Proposal *core.ResultAdoption
		for i := range ovPreVoid.ReviewInboxDetails {
			d := &ovPreVoid.ReviewInboxDetails[i]
			if d.MatchID == b2.ID && d.CanAdopt && d.ProposedAdoption != nil {
				b2Proposal = d.ProposedAdoption
				break
			}
		}
		if b2Proposal == nil {
			t.Fatalf("expected adoptable proposal for b2 before void, got %+v", ovPreVoid.ReviewInboxDetails)
		}
		// Now Court B voids its own confirmation offline and syncs!
		vB2, err := courtBSvc.Get(sid)
		if err != nil {
			t.Fatalf("get courtB b2: %v", err)
		}
		var b2ResEv core.EventID
		for _, hb := range vB2.History {
			if hb.Match.ID == b2.ID {
				b2ResEv = hb.Match.ResultEvent
			}
		}
		if _, err := courtBSvc.VoidResult(sid, "cb-void-2", string(b2.ID), "CB", "wrong winner", b2ResEv); err != nil {
			t.Fatalf("courtB void b2: %v", err)
		}
		packVoid, _, err := courtBSvc.ExportPack(sid)
		if err != nil {
			t.Fatalf("export void b2: %v", err)
		}
		if _, err := mainSvc.ImportPack(sid, packVoid); err != nil {
			t.Fatalf("import void b2 on Main: %v", err)
		}
		// Attempting to adopt the stale pre-void proposal MUST fail at write time!
		if _, err := mainSvc.AdoptResult(sid, "req-adopt-voided-b2", "HT", *b2Proposal); err == nil {
			t.Fatal("expected write-time AdoptResult to reject a source report that was later voided by its station")
		}
	}
}
