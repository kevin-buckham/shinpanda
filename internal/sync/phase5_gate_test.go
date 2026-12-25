package sync_test

import (
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/session"
)

func TestPhase5MultiCourtTransfersAutoAckForceAndConvergence(t *testing.T) {
	mainSvc, err := session.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = mainSvc.Close() }()

	courtASvc, err := session.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = courtASvc.Close() }()

	courtBSvc, err := session.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = courtBSvc.Close() }()

	// 1. Main creates a 2-court tournament with 4 round-robin competitors (6 bouts on Court A).
	v, err := mainSvc.CreateWithOptions("p5-create", session.CreateOptions{
		Name: "Phase 5 Multi-Court Gate",
		Mode: "taikai",
	})
	if err != nil {
		t.Fatal(err)
	}
	sid := v.ID
	courtA := v.CourtID
	ov, err := mainSvc.AddCourt(sid, "p5-court-b", "Court B", "HT")
	if err != nil {
		t.Fatal(err)
	}
	var courtB core.EntityID
	for _, c := range ov.Courts {
		if c.CourtID != courtA {
			courtB = c.CourtID
		}
	}
	if !courtB.Valid() {
		t.Fatal("Court B missing")
	}
	if _, err := mainSvc.Prepare(sid, "register", "p5-reg", "", session.PreparationCommand{
		Group: "Adults",
		Names: []string{"Aka One", "Shiro Two", "Kuro Three", "Midori Four"},
	}); err != nil {
		t.Fatal(err)
	}
	v, err = mainSvc.Prepare(sid, "prepare", "p5-draw", "", session.PreparationCommand{
		Group:  "Adults",
		Format: "round-robin",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Queue) < 4 {
		t.Fatalf("expected >=4 bouts, got %d", len(v.Queue))
	}
	q1, q2, q3, q4 := v.Queue[0], v.Queue[1], v.Queue[2], v.Queue[3]

	// 2. Main starts TLS 1.3 LAN hub and pairs Court A & Court B stations.
	ov, err = mainSvc.StartLANHub(sid, "127.0.0.1:0", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	pairStation := func(svc *session.Service, name string, cid core.EntityID) {
		t.Helper()
		ovNow, err := mainSvc.RotatePairCode(sid)
		if err != nil {
			t.Fatal(err)
		}
		st, pairID, err := svc.StartLANJoin(ov.HubAddr, ovNow.PairCode, name, core.RoleCourt)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := mainSvc.ApprovePairing(sid, pairID, st.SAS, core.RoleCourt, cid, "HT"); err != nil {
			t.Fatal(err)
		}
		res, err := svc.PollLANJoin(pairID)
		if err != nil || res.Status != "approved" {
			t.Fatalf("pair %s failed: %+v, %v", name, res, err)
		}
	}
	pairStation(courtASvc, "Court A Laptop", courtA)
	pairStation(courtBSvc, "Court B Laptop", courtB)

	waitUntil := func(label string, fn func() bool) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if fn() {
				return
			}
			time.Sleep(40 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", label)
	}

	// 3. Court A starts q1 (active live bout!) while q2, q3, q4 remain unstarted.
	if _, err := courtASvc.StartScheduled(sid, "p5-start-q1", string(q1.ID), string(q1.RedID), string(q1.WhiteID)); err != nil {
		t.Fatalf("Court A start q1: %v", err)
	}
	waitUntil("Main sees q1 started on Court A", func() bool {
		fb, err := mainSvc.FloorBoard(sid)
		if err != nil {
			return false
		}
		for _, c := range fb.Courts {
			if c.CourtID == courtA && c.ActiveBout != nil && c.ActiveBout.ID == q1.ID {
				return true
			}
		}
		return false
	})

	// 4. Main requests moving q1 (started!) + q2 + q3 from Court A -> Court B.
	//    Court A MUST auto-ack q2 & q3 and decline q1 (already_started) without interrupting q1!
	if _, err := mainSvc.RequestMatchTransfer(sid, "p5-move-1", "HT", courtA, courtB, []core.EntityID{q1.ID, q2.ID, q3.ID}, "Balance load", "Head Organizer"); err != nil {
		t.Fatalf("RequestMatchTransfer: %v", err)
	}
	waitUntil("Court B receives q2 and q3 via Court A auto-ack", func() bool {
		vb, err := courtBSvc.Get(sid)
		if err != nil {
			return false
		}
		got2, got3 := false, false
		for _, q := range vb.Queue {
			if q.ID == q2.ID && q.CourtID == courtB {
				got2 = true
			}
			if q.ID == q3.ID && q.CourtID == courtB {
				got3 = true
			}
		}
		return got2 && got3
	})

	// Verify q1 stayed undisturbed on Court A, and Court B can score q2 cleanly!
	va, _ := courtASvc.Get(sid)
	if va.Active == nil || va.Active.Match.ID != q1.ID {
		t.Fatalf("Court A live bout q1 was disturbed by transfer!")
	}
	if _, err := courtBSvc.StartScheduled(sid, "p5-b-start-q2", string(q2.ID), string(q2.RedID), string(q2.WhiteID)); err != nil {
		t.Fatalf("Court B start q2: %v", err)
	}
	if _, err := courtBSvc.Result(sid, "p5-b-end-q2", string(q2.ID), "red", "CB", core.ResultPayload{
		Score: &core.BoutScore{RedIppon: 2, WhiteIppon: 0},
	}, nil, nil); err != nil {
		t.Fatalf("Court B confirm q2: %v", err)
	}

	// 5. Simulate Court A offline via USB-only partition: stop hub temporarily while Court A finishes q4 offline,
	//    and Main forces q4 from Court A -> Court B, then Court B scores q4!
	if _, err := mainSvc.StopLANHub(sid); err != nil {
		t.Fatal(err)
	}
	// Court A finishes q1 and records an offline result for q4 while disconnected from Main.
	if _, err := courtASvc.Result(sid, "p5-a-end-q1", string(q1.ID), "red", "CA", core.ResultPayload{
		Score: &core.BoutScore{RedIppon: 2, WhiteIppon: 0},
	}, nil, nil); err != nil {
		t.Fatalf("Court A confirm q1: %v", err)
	}
	if _, err := courtASvc.ScheduledPaper(sid, "p5-a-offline-q4", string(q4.ID), string(q4.RedID), string(q4.WhiteID), "red", "CA", core.ResultPayload{
		Score: &core.BoutScore{RedIppon: 2, WhiteIppon: 0},
	}); err != nil {
		t.Fatalf("Court A offline q4: %v", err)
	}

	// Main forces q4 off offline Court A to Court B.
	if _, err := mainSvc.ForceMatchTransfer(sid, "p5-force-q4", "HT", "", courtA, courtB, []core.EntityID{q4.ID}, "Court A offline", ""); err != nil {
		t.Fatalf("Main ForceMatchTransfer q4: %v", err)
	}

	// Exchange packs between Main <-> Court B so Court B receives forced q4 and confirms White wins!
	packMainToB, _, err := mainSvc.ExportPack(sid)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := courtBSvc.ImportPack(sid, packMainToB); err != nil {
		t.Fatal(err)
	}
	if _, err := courtBSvc.ScheduledPaper(sid, "p5-b-end-q4", string(q4.ID), string(q4.RedID), string(q4.WhiteID), "white", "CB", core.ResultPayload{
		Score: &core.BoutScore{RedIppon: 0, WhiteIppon: 2},
	}); err != nil {
		t.Fatalf("Court B confirm forced q4: %v", err)
	}

	// 6. Full gossip convergence via signed .ktpack across all 3 stations!
	gossipAll := func() {
		svcs := []*session.Service{mainSvc, courtASvc, courtBSvc}
		for round := 0; round < 2; round++ {
			for i, src := range svcs {
				raw, _, err := src.ExportPack(sid)
				if err != nil {
					t.Fatalf("export pack %d: %v", i, err)
				}
				for j, dst := range svcs {
					if i == j {
						continue
					}
					if _, err := dst.ImportPack(sid, raw); err != nil {
						t.Fatalf("import %d->%d: %v", i, j, err)
					}
				}
			}
		}
	}
	gossipAll()

	// 7. Verify Court B's forced q4 winner (White) stands on ALL 3 nodes, Court A's offline q4
	//    landed in ReviewInbox, and all 3 nodes have identical canonical FloorBoard awards & results!
	var baseAwards []session.DivisionAwardSummary
	var baseCompleted int
	for idx, svc := range []*session.Service{mainSvc, courtASvc, courtBSvc} {
		fb, err := svc.FloorBoard(sid)
		if err != nil {
			t.Fatalf("node %d FloorBoard: %v", idx, err)
		}
		if len(fb.Flags.ReviewInbox) == 0 {
			t.Fatalf("node %d expected Court A's offline forced-bout result in ReviewInbox", idx)
		}
		vv, err := svc.Get(sid)
		if err != nil {
			t.Fatalf("node %d Get: %v", idx, err)
		}
		foundQ4 := false
		for _, b := range vv.History {
			if b.Match.ID == q4.ID {
				foundQ4 = true
				if b.Match.Result == nil || b.Match.Result.Winner != q4.WhiteID {
					t.Fatalf("node %d q4 winner = %v, want Court B's White (%s)", idx, b.Match.Result, q4.WhiteID)
				}
			}
		}
		if !foundQ4 {
			t.Fatalf("node %d missing q4 result", idx)
		}
		if idx == 0 {
			baseAwards = fb.Awards
			baseCompleted = vv.Completed
		} else {
			if vv.Completed != baseCompleted {
				t.Fatalf("node %d completed=%d != baseline %d", idx, vv.Completed, baseCompleted)
			}
			if !reflect.DeepEqual(fb.Awards, baseAwards) {
				t.Fatalf("node %d awards differ from baseline", idx)
			}
		}
	}
	_ = slices.Sort[[]int]
}

func TestPhase5ConcurrentStartVsAutoAckRace(t *testing.T) {
	mainSvc, err := session.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = mainSvc.Close() }()

	courtASvc, err := session.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = courtASvc.Close() }()

	v, err := mainSvc.CreateWithOptions("race-create", session.CreateOptions{Name: "Race Gate", Mode: "taikai"})
	if err != nil {
		t.Fatal(err)
	}
	sid := v.ID
	courtA := v.CourtID
	ov, err := mainSvc.AddCourt(sid, "race-court-b", "Court B", "HT")
	if err != nil {
		t.Fatal(err)
	}
	var courtB core.EntityID
	for _, c := range ov.Courts {
		if c.CourtID != courtA {
			courtB = c.CourtID
		}
	}
	if _, err := mainSvc.Prepare(sid, "register", "race-reg", "", session.PreparationCommand{
		Group: "Adults", Names: []string{"Red Racer", "White Racer"},
	}); err != nil {
		t.Fatal(err)
	}
	v, err = mainSvc.Prepare(sid, "prepare", "race-draw", "", session.PreparationCommand{
		Group: "Adults", Format: "round-robin",
	})
	if err != nil {
		t.Fatal(err)
	}
	q := v.Queue[0]

	// Enroll Court A via USB bundle so we can deliver the transfer request and race Start vs Reconcile!
	enrollBytes, _, _, err := mainSvc.CreateEnrollBundle(sid, "Court A", core.RoleCourt, courtA, "HT", "race-enroll-a")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := courtASvc.AcceptEnrollBundle(enrollBytes, "Court A", "CA"); err != nil {
		t.Fatal(err)
	}
	// Sync Court A's claim back to Main, then Main requests transfer of q -> Court B.
	claimPack, _, err := courtASvc.ExportPack(sid)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mainSvc.ImportPack(sid, claimPack); err != nil {
		t.Fatal(err)
	}
	if _, err := mainSvc.RequestMatchTransfer(sid, "race-move-q", "HT", courtA, courtB, []core.EntityID{q.ID}, "", ""); err != nil {
		t.Fatal(err)
	}
	transferPack, _, err := mainSvc.ExportPack(sid)
	if err != nil {
		t.Fatal(err)
	}

	// Race StartScheduled against ImportPack + ReconcilePendingTransfers on Court A!
	var wg sync.WaitGroup
	var startErr, impErr, recErr error
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, startErr = courtASvc.StartScheduled(sid, "race-start-q", string(q.ID), string(q.RedID), string(q.WhiteID))
	}()
	go func() {
		defer wg.Done()
		_, impErr = courtASvc.ImportPack(sid, transferPack)
		_, recErr = courtASvc.ReconcilePendingTransfers(sid)
	}()
	wg.Wait()
	if impErr != nil {
		t.Fatalf("ImportPack failed during race: %v", impErr)
	}
	if recErr != nil {
		t.Fatalf("ReconcilePendingTransfers failed during race: %v", recErr)
	}

	va, err := courtASvc.Get(sid)
	if err != nil {
		t.Fatal(err)
	}
	var movedToB bool
	for _, row := range va.Queue {
		if row.ID == q.ID && row.CourtID == courtB {
			movedToB = true
		}
	}
	startedOnA := va.Active != nil && va.Active.Match.ID == q.ID
	if movedToB && startedOnA {
		t.Fatalf("invariant violation: bout q both started on Court A AND moved to Court B!")
	}
	if !movedToB && !startedOnA {
		t.Fatalf("unexpected state: bout neither moved to Court B nor started on Court A (startErr=%v)", startErr)
	}
}
