package session

import (
	"fmt"
	"testing"

	"github.com/kevin-buckham/shinpanda/internal/core"
)

func TestAttributionPoliciesAndFullNameStorage(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	// 1. Club / Whiteboard defaults to AttributionNone: empty operator allowed everywhere.
	v, err := s.CreateWithOptions("wb-1", CreateOptions{Name: "Quick Whiteboard", Mode: "whiteboard"})
	if err != nil {
		t.Fatal(err)
	}
	if v.Mode != "whiteboard" || v.AttributionPolicy != string(core.AttributionNone) {
		t.Fatalf("unexpected mode/policy: %q / %q", v.Mode, v.AttributionPolicy)
	}
	v, err = s.Start(v.ID, "b1", "Aoi", "Ren")
	if err != nil {
		t.Fatal(err)
	}
	v, err = s.Mark(v.ID, "m1", v.Active.ID, "red", "men", "")
	if err != nil {
		t.Fatal(err)
	}
	// One-click undo with no initials works in AttributionNone.
	markID := v.Active.Match.ScorecardEvent
	v, err = s.UndoMark(v.ID, "u1", v.Active.ID, "", "mistake", markID, markID)
	if err != nil {
		t.Fatalf("expected AttributionNone undo without initials to succeed: %v", err)
	}
	if len(v.Active.Match.Scorecard) != 0 {
		t.Fatalf("expected mark removed, got %+v", v.Active.Match.Scorecard)
	}
	// Re-mark and confirm without initials.
	v, err = s.Mark(v.ID, "m2", v.Active.ID, "red", "kote", "")
	if err != nil {
		t.Fatal(err)
	}
	v, err = s.Confirm(v.ID, "c1", v.Active.ID, "red", "")
	if err != nil {
		t.Fatalf("expected AttributionNone confirm without initials to succeed: %v", err)
	}

	// 2. Full taikai defaults to AttributionAll: empty operator rejected, full name preserved verbatim.
	tv, err := s.CreateWithOptions("tk-1", CreateOptions{Name: "Annual Taikai", Mode: "taikai"})
	if err != nil {
		t.Fatal(err)
	}
	if tv.AttributionPolicy != string(core.AttributionAll) {
		t.Fatalf("expected taikai AttributionAll, got %q", tv.AttributionPolicy)
	}
	tv, err = s.Start(tv.ID, "tb1", "Hana", "Sora")
	if err != nil {
		t.Fatal(err)
	}
	tv, err = s.Mark(tv.ID, "tm1", tv.Active.ID, "red", "men", "Kevin Buckham")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Confirm(tv.ID, "tc-empty", tv.Active.ID, "red", ""); err == nil {
		t.Fatal("expected AttributionAll to reject empty operator on confirm")
	}
	tv, err = s.Confirm(tv.ID, "tc-ok", tv.Active.ID, "red", "Kevin Buckham")
	if err != nil {
		t.Fatal(err)
	}
	if tv.History[0].Initials != "Kevin Buckham" {
		t.Fatalf("expected full volunteer name stored, got %q", tv.History[0].Initials)
	}

	// 3. AttributionCorrections allows routine confirm without operator, requires operator on corrections.
	cv, err := s.CreateWithOptions("corr-1", CreateOptions{Name: "Corrections Policy", Mode: "club", AttributionPolicy: core.AttributionCorrections})
	if err != nil {
		t.Fatal(err)
	}
	cv, err = s.Start(cv.ID, "cb1", "Kai", "Mira")
	if err != nil {
		t.Fatal(err)
	}
	cv, err = s.Mark(cv.ID, "cm1", cv.Active.ID, "red", "men", "")
	if err != nil {
		t.Fatal(err)
	}
	cv, err = s.Confirm(cv.ID, "cc1", cv.Active.ID, "red", "")
	if err != nil {
		t.Fatalf("expected AttributionCorrections routine confirm without initials to succeed: %v", err)
	}
	resRev := cv.History[0].Match.ResultEvent
	if _, err := s.Correct(cv.ID, "cc-corr-empty", cv.History[0].ID, "white", "", nil, nil, resRev); err == nil {
		t.Fatal("expected AttributionCorrections to reject empty operator on correction")
	}
	cv, err = s.Correct(cv.ID, "cc-corr-ok", cv.History[0].ID, "white", "Maya Lin", nil, nil, resRev)
	if err != nil {
		t.Fatal(err)
	}
	if cv.History[0].LatestInitials != "Maya Lin" {
		t.Fatalf("expected full name on correction, got %q", cv.History[0].LatestInitials)
	}
}

func TestLiveMarkTargetEditEnchoSwapHanteiAndKiken(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	v, err := s.Create("bout-actions", "Club Day")
	if err != nil {
		t.Fatal(err)
	}
	v, err = s.Start(v.ID, "b1", "Aoi", "Ren")
	if err != nil {
		t.Fatal(err)
	}
	boutID := v.Active.ID
	origRed, origWhite := v.Active.Match.RedID, v.Active.Match.WhiteID

	// Record men, then edit target to kote.
	v, err = s.Mark(v.ID, "m1", boutID, "red", "men", "Kevin Buckham")
	if err != nil {
		t.Fatal(err)
	}
	markID := v.Active.Match.ScorecardEvent
	v, err = s.EditLiveMark(v.ID, "edit-kote", boutID, "Kevin Buckham", "kote", markID, markID)
	if err != nil {
		t.Fatalf("EditLiveMark failed: %v", err)
	}
	if len(v.Active.Match.Scorecard) != 1 || v.Active.Match.Scorecard[0].Target != "kote" {
		t.Fatalf("expected edited target 'kote', got %+v", v.Active.Match.Scorecard)
	}
	if v.Active.Match.Corrections[0].Note != "target_changed" {
		t.Fatalf("expected note 'target_changed', got %q", v.Active.Match.Corrections[0].Note)
	}

	// Swap sides: Ren becomes Red, Aoi becomes White (Aoi's kote moves to WhiteIppon).
	v, err = s.SwapSides(v.ID, "swap-1", boutID, "Kevin Buckham")
	if err != nil {
		t.Fatalf("SwapSides failed: %v", err)
	}
	if v.Active.Match.RedID != origWhite || v.Active.Match.WhiteID != origRed {
		t.Fatalf("expected sides swapped, got (%s, %s)", v.Active.Match.RedID, v.Active.Match.WhiteID)
	}
	if v.Active.Match.LiveScore.WhiteIppon != 1 || v.Active.Match.LiveScore.RedIppon != 0 {
		t.Fatalf("expected Aoi's point to follow Aoi to White, got %+v", v.Active.Match.LiveScore)
	}

	// Tie it up, start Encho, and decide by Hantei.
	v, err = s.Mark(v.ID, "m2", boutID, "red", "do", "Kevin Buckham")
	if err != nil {
		t.Fatal(err)
	}
	v, err = s.StartEncho(v.ID, "encho-1", boutID, "Kevin Buckham")
	if err != nil {
		t.Fatalf("StartEncho failed: %v", err)
	}
	if v.Active.Match.LiveScore.Encho != 1 {
		t.Fatalf("expected Encho=1, got %d", v.Active.Match.LiveScore.Encho)
	}
	v, err = s.Confirm(v.ID, "hantei-1", boutID, "white-hantei", "Kevin Buckham")
	if err != nil {
		t.Fatalf("Hantei confirm failed: %v", err)
	}
	if v.History[0].Match.Outcome.Kind != core.OutcomeHantei || v.History[0].Match.Result.Winner != origRed {
		t.Fatalf("unexpected hantei result: %+v", v.History[0].Match.Result)
	}

	// Start a second bout and finish with Kiken (white injured by self -> red wins).
	v, err = s.Start(v.ID, "b2", "Sora", "Mina")
	if err != nil {
		t.Fatal(err)
	}
	b2 := v.Active.ID
	b2Red, b2White := v.Active.Match.RedID, v.Active.Match.WhiteID
	v, err = s.Confirm(v.ID, "kiken-1", b2, "kiken:white:self", "Kevin Buckham")
	if err != nil {
		t.Fatalf("Kiken confirm failed: %v", err)
	}
	last := v.History[len(v.History)-1].Match
	if last.Outcome.Kind != core.OutcomeKiken || last.Outcome.Affected != b2White || last.Outcome.Cause != core.KikenSelf || last.Result.Winner != b2Red {
		t.Fatalf("unexpected kiken result: outcome=%+v result=%+v", last.Outcome, last.Result)
	}
}

func TestKeepOrderVsRotateQueueOnStart(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	v, err := s.Create("order", "Order test")
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 8)
	for i := range names {
		names[i] = fmt.Sprintf("P%d", i+1)
	}
	if _, err := s.Prepare(v.ID, "register", "reg", "", PreparationCommand{Group: "Adults", Names: names}); err != nil {
		t.Fatal(err)
	}
	v, err = s.Prepare(v.ID, "prepare", "draw", "", PreparationCommand{Group: "Adults", Format: "single"})
	if err != nil {
		t.Fatal(err)
	}
	// Collect first 4 bouts (Q1..Q4).
	q1, q2, q3, q4 := v.Queue[0], v.Queue[1], v.Queue[2], v.Queue[3]
	// Starting Q3 with rotate=false keeps Q1, Q2, Q4 in original order.
	v, err = s.StartScheduledWithOptions(v.ID, "call-q3-keep", string(q3.ID), string(q3.RedID), string(q3.WhiteID), false)
	if err != nil {
		t.Fatal(err)
	}
	var ready []core.EntityID
	for _, r := range v.Queue {
		if r.Ready {
			ready = append(ready, r.ID)
		}
	}
	if len(ready) != 3 || ready[0] != q1.ID || ready[1] != q2.ID || ready[2] != q4.ID {
		t.Fatalf("rotate=false expected [q1 q2 q4], got %v", ready)
	}
}

func TestPracticeModeOpenAndResetDoesNotTouchRealSessions(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	real, err := s.Create("real-1", "UVic Sunday Club")
	if err != nil {
		t.Fatal(err)
	}

	p1, err := s.OpenPractice("p-open-1", false)
	if err != nil {
		t.Fatalf("OpenPractice failed: %v", err)
	}
	if !p1.Practice || p1.Mode != "practice" || len(p1.Roster) != 8 || p1.Completed != 1 || len(p1.PoolStandings) == 0 {
		t.Fatalf("unexpected practice sandbox state: practice=%v roster=%d completed=%d pools=%d", p1.Practice, len(p1.Roster), p1.Completed, len(p1.PoolStandings))
	}

	// Opening again without reset reuses the same sandbox ID.
	pSame, err := s.OpenPractice("p-open-2", false)
	if err != nil || pSame.ID != p1.ID {
		t.Fatalf("expected same sandbox ID %s, got %s err=%v", p1.ID, pSame.ID, err)
	}

	// Resetting creates a fresh sandbox with a new ID and leaves the real session untouched.
	pReset, err := s.OpenPractice("p-reset-1", true)
	if err != nil {
		t.Fatalf("OpenPractice reset failed: %v", err)
	}
	if pReset.ID == p1.ID || pReset.Completed != 1 || len(pReset.Roster) != 8 {
		t.Fatalf("expected fresh reset sandbox, old=%s new=%s completed=%d", p1.ID, pReset.ID, pReset.Completed)
	}
	gotReal, err := s.Get(real.ID)
	if err != nil || gotReal.Name != "UVic Sunday Club" {
		t.Fatalf("real session affected by practice reset: %+v err=%v", gotReal.Summary, err)
	}

	// Retrying reset=true with the exact same requestID must replay idempotently without wiping!
	pRetry, err := s.OpenPractice("p-reset-1", true)
	if err != nil || pRetry.ID != pReset.ID {
		t.Fatalf("expected idempotent practice reset replay %s, got %s err=%v", pReset.ID, pRetry.ID, err)
	}
}

func TestReviewRegressionFixes(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	// 1. CreateWithOptions rejects conflicting Mode/AttributionPolicy on same requestID.
	if _, err := s.CreateWithOptions("dup-opts", CreateOptions{Name: "Same", Mode: "whiteboard"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateWithOptions("dup-opts", CreateOptions{Name: "Same", Mode: "taikai", AttributionPolicy: core.AttributionAll}); err == nil {
		t.Fatal("expected CreateWithOptions conflict when options differ on same requestID")
	}

	// 2. SwapSides retry is idempotent, Elimination Final swap preserves Champion, and EditLiveMark cannot resurrect Torikeshi.
	v, err := s.Create("swap-elim", "Elim Swap")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Prepare(v.ID, "register", "reg", "", PreparationCommand{Group: "Adults", Names: []string{"Alpha", "Beta"}}); err != nil {
		t.Fatal(err)
	}
	v, err = s.Prepare(v.ID, "prepare", "draw", "", PreparationCommand{Group: "Adults", Format: "single"})
	if err != nil {
		t.Fatal(err)
	}
	finalRow := v.Queue[0]
	v, err = s.StartScheduledWithOptions(v.ID, "start-fin", string(finalRow.ID), string(finalRow.RedID), string(finalRow.WhiteID), false)
	if err != nil {
		t.Fatal(err)
	}
	// Swap twice with SAME requestID -> idempotent!
	v, err = s.SwapSides(v.ID, "swap-req-1", string(finalRow.ID), "KB")
	if err != nil {
		t.Fatalf("SwapSides failed: %v", err)
	}
	swappedRed := v.Active.Match.RedID
	v, err = s.SwapSides(v.ID, "swap-req-1", string(finalRow.ID), "KB")
	if err != nil || v.Active.Match.RedID != swappedRed {
		t.Fatalf("SwapSides idempotent retry failed: red=%s err=%v", v.Active.Match.RedID, err)
	}
	// Mark, torikeshi, then ensure EditLiveMark rejects editing the torikeshi mark.
	v, err = s.Mark(v.ID, "m1", string(finalRow.ID), "red", "men", "KB")
	if err != nil {
		t.Fatal(err)
	}
	m1Rev := v.Active.Match.ScorecardEvent
	v, err = s.UndoMark(v.ID, "tk1", string(finalRow.ID), "KB", "torikeshi", m1Rev, m1Rev)
	if err != nil {
		t.Fatal(err)
	}
	tkRev := v.Active.Match.ScorecardEvent
	if _, err := s.EditLiveMark(v.ID, "resurrect", string(finalRow.ID), "KB", "kote", m1Rev, tkRev); err == nil {
		t.Fatal("EditLiveMark resurrected a torikeshi-cancelled point")
	}
	// Confirm Final after swap -> Champion & Runner-up must be settled (no ParticipantConflict).
	v, err = s.Mark(v.ID, "m2", string(finalRow.ID), "red", "do", "KB")
	if err != nil {
		t.Fatal(err)
	}
	v, err = s.Confirm(v.ID, "end-fin", string(finalRow.ID), "red", "KB")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range v.Placements {
		if p.Pending != "" || p.Name == "" {
			t.Fatalf("Elimination final swap left placement unresolved: %+v", p)
		}
	}

	// 3. RankPool works with empty operator in AttributionNone mode (no deadlock!).
	pv, err := s.CreateWithOptions("pool-none", CreateOptions{Name: "Club Pool", Mode: "club", AttributionPolicy: core.AttributionNone})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Prepare(pv.ID, "register", "reg-p", "", PreparationCommand{Group: "Juniors", Names: []string{"A", "B", "C"}}); err != nil {
		t.Fatal(err)
	}
	pv, err = s.Prepare(pv.ID, "prepare", "draw-p", "", PreparationCommand{Group: "Juniors", Format: "round-robin"})
	if err != nil {
		t.Fatal(err)
	}
	// Draw every pool bout 0-0 to force a 3-way playoff tie.
	for i, q := range pv.Queue {
		pv, err = s.ScheduledPaper(pv.ID, fmt.Sprintf("draw-%d", i), string(q.ID), string(q.RedID), string(q.WhiteID), "draw", "", core.ResultPayload{Source: "paper", Score: &core.BoutScore{}})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(pv.Playoffs) != 1 {
		t.Fatalf("expected 1 pool playoff, got %+v", pv.Playoffs)
	}
	pl := pv.Playoffs[0]
	pv, err = s.RankPool(pv.ID, "rank-none", "", pl.PlayoffPlacement)
	if err != nil {
		t.Fatalf("RankPool deadlocked in AttributionNone with empty operator: %v", err)
	}
	if len(pv.Playoffs) == 0 || pv.Playoffs[0].Previous == "" {
		t.Fatalf("expected recorded playoff placement, got %+v", pv.Playoffs)
	}

	// 4. AttributionCorrections requires operator on Hantei/Fusen/Kiken/SwapSides.
	cv, err := s.CreateWithOptions("corr-special", CreateOptions{Name: "Corr Special", Mode: "club", AttributionPolicy: core.AttributionCorrections})
	if err != nil {
		t.Fatal(err)
	}
	cv, err = s.Start(cv.ID, "cs-b1", "One", "Two")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SwapSides(cv.ID, "cs-swap-empty", cv.Active.ID, ""); err == nil {
		t.Fatal("AttributionCorrections allowed SwapSides without operator")
	}
	if _, err := s.Confirm(cv.ID, "cs-hantei-empty", cv.Active.ID, "red-hantei", ""); err == nil {
		t.Fatal("AttributionCorrections allowed Hantei without operator")
	}
	if _, err := s.Confirm(cv.ID, "cs-hantei-ok", cv.Active.ID, "red-hantei", "Kevin Buckham"); err != nil {
		t.Fatalf("AttributionCorrections Hantei with operator failed: %v", err)
	}
}
