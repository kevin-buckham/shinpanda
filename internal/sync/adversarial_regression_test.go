package sync_test

import (
	"crypto/ed25519"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/session"
	"github.com/kevin-buckham/shinpanda/internal/store"
	shsync "github.com/kevin-buckham/shinpanda/internal/sync"
)

func TestCompetingUSBInviteClaimsConvergeAcrossOppositeDeliveryOrder(t *testing.T) {
	mainDB, mainID, mainPriv, _, courtID := openMainTestStore(t)
	invID := core.EntityID("71000000-0000-4000-8000-000000000001")
	bundleRaw, _, err := shsync.CreateEnrollBundle(mainDB, mainID, mainPriv, invID, "Court A", core.RoleCourt, courtID, "HT", "inv-compete")
	if err != nil {
		t.Fatal(err)
	}

	lap1DB, _ := store.Open(filepath.Join(t.TempDir(), "lap1.db"))
	defer lap1DB.Close()
	claim1, err := shsync.AcceptEnrollBundle(lap1DB, bundleRaw, "Lap 1", "L1")
	if err != nil {
		t.Fatal(err)
	}
	lap2DB, _ := store.Open(filepath.Join(t.TempDir(), "lap2.db"))
	defer lap2DB.Close()
	claim2, err := shsync.AcceptEnrollBundle(lap2DB, bundleRaw, "Lap 2", "L2")
	if err != nil {
		t.Fatal(err)
	}

	// Exchange ACTUAL signed .ktpack files from both competing claimants in OPPOSITE
	// orders on two independent Main replicas and assert identical logs + full state!
	lap1Priv := ed25519.NewKeyFromSeed(claim1.StationSeed)
	lap2Priv := ed25519.NewKeyFromSeed(claim2.StationSeed)
	pack1, _, err := shsync.ExportPack(lap1DB, claim1.StationDevice, lap1Priv, "Lap 1")
	if err != nil {
		t.Fatal(err)
	}
	pack2, _, err := shsync.ExportPack(lap2DB, claim2.StationDevice, lap2Priv, "Lap 2")
	if err != nil {
		t.Fatal(err)
	}

	baseEvents, _ := mainDB.Events()
	mainPub := mainPriv.Public().(ed25519.PublicKey)

	makeReplica := func(name string, packs [][]byte) ([]core.Event, core.TournamentState) {
		db, err := store.Open(filepath.Join(t.TempDir(), name+".db"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if err := db.Bootstrap(mainID, mainPub); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ImportVerified(baseEvents); err != nil {
			t.Fatal(err)
		}
		for i, p := range packs {
			if _, err := shsync.VerifyAndImportPack(db, p); err != nil {
				t.Fatalf("%s VerifyAndImportPack[%d]: %v", name, i, err)
			}
		}
		log, diags, err := db.RestoreLog(nil)
		if err != nil || len(diags) != 0 {
			t.Fatalf("%s RestoreLog: %v %v", name, diags, err)
		}
		return log.Ordered(), core.FoldTournament(log, mainID)
	}

	evAB, stAB := makeReplica("replicaAB", [][]byte{pack1, pack2})
	evBA, stBA := makeReplica("replicaBA", [][]byte{pack2, pack1})

	if !slices.EqualFunc(evAB, evBA, core.Event.SameContent) {
		t.Fatalf("opposite .ktpack delivery order diverged on accepted logs (%d vs %d)", len(evAB), len(evBA))
	}
	if !reflect.DeepEqual(stAB, stBA) {
		t.Fatalf("opposite .ktpack delivery order diverged on full TournamentState")
	}
	if len(stAB.ReviewInbox) == 0 {
		t.Fatalf("expected non-empty ReviewInbox flagging duplicate claim")
	}
}

func TestDelayedInviteDoesNotStealReassignedCourt(t *testing.T) {
	mainDB, mainID, mainPriv, _, courtID := openMainTestStore(t)
	invID := core.EntityID("72000000-0000-4000-8000-000000000001")
	bundleRaw, _, err := shsync.CreateEnrollBundle(mainDB, mainID, mainPriv, invID, "Delayed Lap", core.RoleCourt, courtID, "HT", "inv-delayed")
	if err != nil {
		t.Fatal(err)
	}

	// Before the invite is claimed, Main enrolls LegitCourt and assigns Court A to LegitCourt!
	legitPriv, legitPub := syncTestKey(55)
	legitID := core.DerivedDeviceID(legitPub)
	if err := mainDB.Enroll(legitID, legitPub); err != nil {
		t.Fatal(err)
	}
	log0, _, _ := mainDB.RestoreLog(nil)
	st0 := core.FoldTournament(log0, mainID)
	now := time.Now().UnixMilli()
	if _, err := mainDB.WriteBatch(mainID, mainPriv, []store.WriteRequest{
		{ID: "enr-legit", Draft: store.EventDraft{Type: core.DeviceEnrolled, Payload: core.DeviceEnrollmentPayload{DeviceID: legitID, PublicKey: legitPub, Name: "Legit Court", Role: core.RoleCourt}, Operator: "HT"}},
		{ID: "assign-legit", Draft: store.EventDraft{Type: core.CourtDeviceChanged, Payload: core.CourtReassignment{CourtID: courtID, Previous: mainID, Device: legitID, ExpectedAssignment: st0.Courts[courtID].AssignmentEvent}, Operator: "HT"}},
	}, now+50); err != nil {
		t.Fatal(err)
	}

	// Now someone claims the stale invite bundle and imports it into Main!
	delayedDB, _ := store.Open(filepath.Join(t.TempDir(), "delayed.db"))
	defer delayedDB.Close()
	claim, err := shsync.AcceptEnrollBundle(delayedDB, bundleRaw, "Delayed Lap", "DL")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mainDB.ImportVerified([]core.Event{claim.ClaimEvent}); err != nil {
		t.Fatal(err)
	}

	log1, _, _ := mainDB.RestoreLog(nil)
	st1 := core.FoldTournament(log1, mainID)
	if st1.Courts[courtID].DeviceID != legitID {
		t.Fatalf("delayed invite stole reassigned court! owner=%s, want %s", st1.Courts[courtID].DeviceID, legitID)
	}
	if st1.Devices[claim.StationDevice].Role != core.RoleSpare {
		t.Fatalf("delayed invite claimant role = %s, want spare", st1.Devices[claim.StationDevice].Role)
	}
	if len(st1.ReviewInbox) == 0 {
		t.Fatal("expected ReviewInbox warning for delayed invite on reassigned court")
	}
	_ = legitPriv
}

func TestMainAuthorityABATransferAndHLCBoundAndCrossDeviceReceipts(t *testing.T) {
	mainDB, mainID, mainPriv, _, _ := openMainTestStore(t)
	standbyPriv, standbyPub := syncTestKey(61)
	standbyID := core.DerivedDeviceID(standbyPub)
	if err := mainDB.Enroll(standbyID, standbyPub); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UnixMilli()
	if _, err := mainDB.Write(mainID, mainPriv, "enr-sb", store.EventDraft{
		Type:     core.DeviceEnrolled,
		Payload:  core.DeviceEnrollmentPayload{DeviceID: standbyID, PublicKey: standbyPub, Name: "Standby", Role: core.RoleStandby},
		Operator: "HT",
	}, now+10); err != nil {
		t.Fatal(err)
	}

	// 1a. Extreme HLC beyond MaxImportedHLCWall MUST be rejected on import!
	ceilingAttack := core.Sign(core.Event{
		ID:       core.EventID{Device: standbyID, Seq: 1},
		HLC:      core.HLC{Wall: core.MaxAllowedHLCWall, Logical: math.MaxUint32},
		WallTime: now,
		Type:     core.Note,
		Payload:  []byte(`"freeze"`),
	}, standbyPriv)
	rep, err := mainDB.ImportVerified([]core.Event{ceilingAttack})
	if err != nil || rep.Rejected != 1 || rep.Inserted != 0 {
		t.Fatalf("expected ceiling HLC event rejected, got rep=%+v err=%v", rep, err)
	}
	// 1b. Importing the MAXIMUM VALID remote HLC (MaxAllowedHLCWall, math.MaxUint32-1)
	//     MUST NOT poison or freeze local authoring clocks, AND subsequent local writes
	//     MUST replicate cleanly to peers via .ktpack!
	maxValidRemote := core.Sign(core.Event{
		ID:       core.EventID{Device: standbyID, Seq: 1},
		HLC:      core.HLC{Wall: core.MaxAllowedHLCWall, Logical: math.MaxUint32 - 1},
		WallTime: now,
		Type:     core.Note,
		Payload:  []byte(`"max-valid-remote"`),
	}, standbyPriv)
	repMax, err := mainDB.ImportVerified([]core.Event{maxValidRemote})
	if err != nil || repMax.Inserted != 1 {
		t.Fatalf("expected max valid remote HLC accepted, got rep=%+v err=%v", repMax, err)
	}
	localAfterMax, err := mainDB.Write(mainID, mainPriv, "post-max-valid-note", store.EventDraft{
		Type:     core.Note,
		Payload:  "local write is not poisoned by extreme-future HLC",
		Operator: "HT",
	}, now+15)
	if err != nil {
		t.Fatalf("local write failed after importing max valid remote HLC: %v", err)
	}
	if localAfterMax.HLC.Wall > core.MaxImportedHLCWall {
		t.Fatalf("local HLC was poisoned past sane authoring bound: %+v", localAfterMax.HLC)
	}
	// Verify peer accepts BOTH the extreme-future event AND the subsequent local write via .ktpack!
	packAfterMax, _, err := shsync.ExportPack(mainDB, mainID, mainPriv, "Head Table")
	if err != nil {
		t.Fatalf("ExportPack after max-HLC: %v", err)
	}
	peerAfterMax, err := store.Open(filepath.Join(t.TempDir(), "peer-max.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer peerAfterMax.Close()
	if err := peerAfterMax.Bootstrap(mainID, mainPriv.Public().(ed25519.PublicKey)); err != nil {
		t.Fatal(err)
	}
	if _, err := shsync.VerifyAndImportPack(peerAfterMax, packAfterMax); err != nil {
		t.Fatalf("peer failed to replicate post-max-HLC local write: %v", err)
	}
	peerLog, peerDiags, err := peerAfterMax.RestoreLog(nil)
	if err != nil || len(peerDiags) != 0 {
		t.Fatalf("peer RestoreLog: %v %v", peerDiags, err)
	}
	mainLogAfterMax, _, _ := mainDB.RestoreLog(nil)
	if !slices.EqualFunc(peerLog.Ordered(), mainLogAfterMax.Ordered(), core.Event.SameContent) {
		t.Fatalf("peer log (%d) did not persist both max-valid-remote and post-max local write (%d)", peerLog.Len(), mainLogAfterMax.Len())
	}

	// 2. Cross-device receipt collision + Main A -> B -> A transfer on a fresh tournament store
	//    (so normal wall clocks are used for replicated handoffs).
	db2, main2ID, main2Priv, _, court2ID := openMainTestStore(t)
	if err := db2.Enroll(standbyID, standbyPub); err != nil {
		t.Fatal(err)
	}
	if _, err := db2.Write(main2ID, main2Priv, "enr-sb2", store.EventDraft{
		Type:     core.DeviceEnrolled,
		Payload:  core.DeviceEnrollmentPayload{DeviceID: standbyID, PublicKey: standbyPub, Name: "Standby", Role: core.RoleStandby},
		Operator: "HT",
	}, now+10); err != nil {
		t.Fatal(err)
	}
	sbAuthor2 := core.NewAuthor(standbyID, standbyPriv, 0, core.NewClock(core.HLC{Wall: now + 18}))
	noteEvt, _ := sbAuthor2.New(core.Note, "standby note", "SB", nil, now+20)
	noteEvt.Request = &core.RequestReceipt{ID: "main-req-1"}
	noteEvt = core.Sign(noteEvt, standbyPriv)
	if _, err := db2.ImportVerified([]core.Event{noteEvt}); err != nil {
		t.Fatal(err)
	}
	divID := core.EntityID("73000000-0000-4000-8000-000000000001")
	if _, err := db2.Write(main2ID, main2Priv, "main-req-1", store.EventDraft{
		Type:     core.DivisionDefined,
		Payload:  core.Division{ID: divID, Name: "Survives Collision", CourtID: court2ID},
		Operator: "HT",
	}, now+30); err != nil {
		t.Fatalf("Main write was wrongly suppressed by Standby receipt: %v", err)
	}

	// 3. Main A -> Standby B -> Main A transfer: verify intermediate authority == B,
	//    A's direct handoff is NOT invalidated by Pass 2, and A can write again in its NEW tenure!
	log1, _, _ := db2.RestoreLog(nil)
	st1 := core.FoldTournament(log1, main2ID)
	aSeq := log1.VersionVector()[main2ID]
	if _, err := db2.Write(main2ID, main2Priv, "handoff-a-b", store.EventDraft{
		Type:     core.MainChanged,
		Payload:  core.MainHandoff{Previous: st1.Authority.Revision, Successor: standbyID, ThroughSeq: aSeq},
		Operator: "HT",
	}, now+40); err != nil {
		t.Fatal(err)
	}
	log2, _, _ := db2.RestoreLog(nil)
	st2 := core.FoldTournament(log2, main2ID)
	if st2.Authority.Main != standbyID {
		t.Fatalf("intermediate authority after A->B = %s, want Standby %s (Pass 2 must not invalidate direct handoff!)", st2.Authority.Main, standbyID)
	}
	sbAuthor3 := core.NewAuthor(standbyID, standbyPriv, log2.VersionVector()[standbyID], core.NewClock(log2.MaxHLC()))
	handoffBA, _ := sbAuthor3.New(core.MainChanged, core.MainHandoff{
		Previous: st2.Authority.Revision, Successor: main2ID, ThroughSeq: log2.VersionVector()[standbyID],
	}, "SB", nil, now+50)
	if _, err := db2.ImportVerified([]core.Event{handoffBA}); err != nil {
		t.Fatal(err)
	}
	log3, _, _ := db2.RestoreLog(nil)
	st3 := core.FoldTournament(log3, main2ID)
	if st3.Authority.Main != main2ID {
		t.Fatalf("authority after B->A = %s, want Main %s", st3.Authority.Main, main2ID)
	}
	div2 := core.EntityID("73000000-0000-4000-8000-000000000002")
	if _, err := db2.Write(main2ID, main2Priv, "new-tenure-div", store.EventDraft{
		Type:     core.DivisionDefined,
		Payload:  core.Division{ID: div2, Name: "New Tenure Div", CourtID: court2ID},
		Operator: "HT",
	}, now+60); err != nil {
		t.Fatalf("Main A failed to write in new tenure after A->B->A handoff: %v", err)
	}
}

func TestRemoveSessionRefusesCatalogAndRejoinRefusesOverwrite(t *testing.T) {
	dir := t.TempDir()
	svc, err := session.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	v, err := svc.Create("c1", "Multi Court Test")
	if err != nil {
		t.Fatal(err)
	}
	ov, err := svc.AddCourt(v.ID, "add-court-b", "Court B", "HT")
	if err != nil {
		t.Fatalf("AddCourt: %v", err)
	}
	if len(ov.Courts) != 2 {
		t.Fatalf("courts = %d, want 2", len(ov.Courts))
	}

	// Rejoining a tournament that ALREADY exists locally via USB enroll MUST be refused (no overwrite)!
	bundle, _, _, err := svc.CreateEnrollBundle(v.ID, "Dup Station", core.RoleCourt, "", "HT", "inv-dup-self")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.AcceptEnrollBundle(bundle, "Dup", "DP"); err == nil {
		t.Fatal("expected AcceptEnrollBundle to refuse overwriting existing local tournament")
	}

	// RemoveSession MUST refuse "sessions" (the catalog DB!), path traversal, and unknown UUIDs!
	for _, bad := range []string{"sessions", "../sessions", "foo/bar", "99999999-9999-4999-8999-999999999999"} {
		if err := svc.RemoveSession(bad); err == nil {
			t.Fatalf("RemoveSession(%q) succeeded, expected rejection!", bad)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "sessions.sqlite")); err != nil {
		t.Fatalf("catalog sessions.sqlite missing after rejected RemoveSession calls: %v", err)
	}
	if err := svc.RemoveSession(v.ID); err != nil {
		t.Fatalf("RemoveSession(%s): %v", v.ID, err)
	}
	if _, err := os.Stat(filepath.Join(dir, v.ID+".sqlite")); !os.IsNotExist(err) {
		t.Fatalf("removed session sqlite file still exists")
	}
}

func TestRevokedPackSenderRefused(t *testing.T) {
	mainDB, mainID, mainPriv, _, _ := openMainTestStore(t)
	courtPriv, courtPub := syncTestKey(71)
	courtID := core.DerivedDeviceID(courtPub)
	if err := mainDB.Enroll(courtID, courtPub); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UnixMilli()
	if _, err := mainDB.WriteBatch(mainID, mainPriv, []store.WriteRequest{
		{ID: "enr-c", Draft: store.EventDraft{Type: core.DeviceEnrolled, Payload: core.DeviceEnrollmentPayload{DeviceID: courtID, PublicKey: courtPub, Name: "Revoked Court", Role: core.RoleCourt}, Operator: "HT"}},
	}, now+10); err != nil {
		t.Fatal(err)
	}
	pack, _, err := shsync.ExportPack(mainDB, courtID, courtPriv, "Revoked Court")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mainDB.Write(mainID, mainPriv, "rev-c", store.EventDraft{
		Type:     core.DeviceEnrolled,
		Payload:  core.DeviceEnrollmentPayload{DeviceID: courtID, Revoked: true, ThroughSeq: 0},
		Operator: "HT",
	}, now+20); err != nil {
		t.Fatal(err)
	}
	if _, err := shsync.VerifyAndImportPack(mainDB, pack); err == nil {
		t.Fatal("expected pack signed by revoked station to be refused")
	}
}
