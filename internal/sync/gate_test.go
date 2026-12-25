package sync_test

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"math/rand"
	"net/http"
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

type simStation struct {
	name   string
	path   string
	db     *store.Store
	device core.DeviceID
	priv   ed25519.PrivateKey
	pub    ed25519.PublicKey
	client *shsync.SyncClient
}

func pairLANStation(t *testing.T, hub *shsync.SyncHub, hubAddr, name string, role core.StationRole, courtID core.EntityID) *simStation {
	t.Helper()
	code, _ := hub.PairCode()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	ps, err := shsync.StartLANPairing(ctx, hubAddr, code, name, role)
	if err != nil {
		t.Fatalf("StartLANPairing(%s): %v", name, err)
	}
	if _, err := hub.ApprovePairing(ps.PairID, ps.SAS, role, courtID, "HT"); err != nil {
		t.Fatalf("ApprovePairing(%s): %v", name, err)
	}
	resp, err := ps.PollApproval(ctx)
	if err != nil || resp.Status != "approved" {
		t.Fatalf("PollApproval(%s) = %+v, %v", name, resp, err)
	}
	priv := ed25519.NewKeyFromSeed(ps.StationSeed)
	pub := priv.Public().(ed25519.PublicKey)

	if role == core.RoleDisplay {
		return &simStation{name: name, device: ps.StationDevice, priv: priv, pub: pub}
	}

	dbPath := filepath.Join(t.TempDir(), name+".sqlite")
	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.ProvisionStation(resp.BootstrapMain, resp.BootstrapPub, ps.StationDevice, pub); err != nil {
		t.Fatalf("ProvisionStation(%s): %v", name, err)
	}
	if _, err := shsync.VerifyAndImportPack(db, resp.PackBytes); err != nil {
		t.Fatalf("VerifyAndImportPack(%s): %v", name, err)
	}
	pins := []ed25519.PublicKey{resp.MainPub}
	if len(resp.StandbyPub) == ed25519.PublicKeySize {
		pins = append(pins, resp.StandbyPub)
	}
	client, err := shsync.NewSyncClient(db, ps.StationDevice, priv, hubAddr, pins, nil)
	if err != nil {
		t.Fatalf("NewSyncClient(%s): %v", name, err)
	}
	return &simStation{name: name, path: dbPath, db: db, device: ps.StationDevice, priv: priv, pub: pub, client: client}
}

func TestPhase3SixCourtConvergenceGate(t *testing.T) {
	mainPath := filepath.Join(t.TempDir(), "main.sqlite")
	mainDB, err := store.Open(mainPath)
	if err != nil {
		t.Fatal(err)
	}
	mainPriv, mainPub := syncTestKey(1)
	mainID := core.DerivedDeviceID(mainPub)
	if err := mainDB.Bootstrap(mainID, mainPub); err != nil {
		t.Fatal(err)
	}
	if err := mainDB.ActivateWriter(mainID, mainPub); err != nil {
		t.Fatal(err)
	}

	tourneyID := core.EntityID("10000000-0000-4000-8000-000000000001")
	divID := core.EntityID("10000000-0000-4000-8000-000000000002")
	stageID := core.EntityID("10000000-0000-4000-8000-000000000003")
	var courtIDs [6]core.EntityID
	var matchIDs [6]core.EntityID
	var redIDs, whiteIDs [6]core.EntityID

	now := time.Now().UnixMilli()
	setupReqs := []store.WriteRequest{
		{ID: "t0", Draft: store.EventDraft{Type: core.TournamentCreated, Payload: core.Tournament{ID: tourneyID, Name: "6-Court Convergence Gate", ProtocolVersion: 2}, Operator: "HT"}},
	}
	for i := range 6 {
		courtIDs[i] = core.EntityID(fmt.Sprintf("20000000-0000-4000-8000-00000000000%d", i+1))
		redIDs[i] = core.EntityID(fmt.Sprintf("30000000-0000-4000-8000-00000000000%d", i+1))
		whiteIDs[i] = core.EntityID(fmt.Sprintf("40000000-0000-4000-8000-00000000000%d", i+1))
		matchIDs[i] = core.EntityID(fmt.Sprintf("50000000-0000-4000-8000-00000000000%d", i+1))
		setupReqs = append(setupReqs,
			store.WriteRequest{ID: fmt.Sprintf("c%d", i), Draft: store.EventDraft{Type: core.CourtDefined, Payload: core.Court{ID: courtIDs[i], Name: fmt.Sprintf("Court %d", i+1), DeviceID: mainID}, Operator: "HT"}},
			store.WriteRequest{ID: fmt.Sprintf("r%d", i), Draft: store.EventDraft{Type: core.CompetitorRegistered, Payload: core.Competitor{ID: redIDs[i], Name: core.Name{Full: fmt.Sprintf("Red %d", i+1), Nafuda: fmt.Sprintf("R%d", i+1)}}, Operator: "HT"}},
			store.WriteRequest{ID: fmt.Sprintf("w%d", i), Draft: store.EventDraft{Type: core.CompetitorRegistered, Payload: core.Competitor{ID: whiteIDs[i], Name: core.Name{Full: fmt.Sprintf("White %d", i+1), Nafuda: fmt.Sprintf("W%d", i+1)}}, Operator: "HT"}},
		)
	}
	setupReqs = append(setupReqs,
		store.WriteRequest{ID: "div", Draft: store.EventDraft{Type: core.DivisionDefined, Payload: core.Division{ID: divID, Name: "Open", CourtID: courtIDs[0]}, Operator: "HT"}},
		store.WriteRequest{ID: "stage", Draft: store.EventDraft{Type: core.StageDefined, Payload: core.Stage{ID: stageID, DivisionID: divID, Name: "Bouts", Kind: core.FreeMatches}, Operator: "HT"}},
	)
	for i := range 6 {
		setupReqs = append(setupReqs, store.WriteRequest{
			ID: fmt.Sprintf("m%d", i),
			Draft: store.EventDraft{
				Type:     core.MatchDefined,
				Payload:  core.MatchDefinition{ID: matchIDs[i], StageID: stageID, CourtID: courtIDs[i], RedID: redIDs[i], WhiteID: whiteIDs[i], Round: 1},
				Operator: "HT",
			},
		})
	}
	if _, err := mainDB.WriteBatch(mainID, mainPriv, setupReqs, now); err != nil {
		t.Fatalf("setup WriteBatch: %v", err)
	}

	// Start Main's TLS 1.3 LAN hub on loopback ephemeral port.
	mainHub := shsync.NewSyncHub(mainDB, mainID, mainPriv, func(_ core.DeviceID, cid core.EntityID) (any, error) {
		return map[string]string{"court": string(cid), "status": "live"}, nil
	}, nil)
	mainAddr, err := mainHub.Start("127.0.0.1:0", false)
	if err != nil {
		t.Fatalf("mainHub.Start: %v", err)
	}

	// Pair Standby + 4 LAN courts (Courts 1..4) + replacement spare for Court 3!
	standby := pairLANStation(t, mainHub, mainAddr, "Standby", core.RoleStandby, "")
	lanCourts := make([]*simStation, 4)
	for i := range 4 {
		lanCourts[i] = pairLANStation(t, mainHub, mainAddr, fmt.Sprintf("Court-%d", i+1), core.RoleCourt, courtIDs[i])
	}
	court3Replacement := pairLANStation(t, mainHub, mainAddr, "Court-3-Spare", core.RoleSpare, "")

	// Enroll 2 USB-only courts (Courts 5..6) via single-trip .shinpanda-enroll bundles!
	usbCourts := make([]*simStation, 2)
	for i := range 2 {
		invID := core.EntityID(fmt.Sprintf("60000000-0000-4000-8000-00000000000%d", i+5))
		rawBundle, _, err := shsync.CreateEnrollBundle(mainDB, mainID, mainPriv, invID, fmt.Sprintf("USB-Court-%d", i+5), core.RoleCourt, courtIDs[i+4], "HT", fmt.Sprintf("usb-inv-%d", i+5))
		if err != nil {
			t.Fatalf("CreateEnrollBundle USB court %d: %v", i+5, err)
		}
		dbPath := filepath.Join(t.TempDir(), fmt.Sprintf("usb-court-%d.sqlite", i+5))
		db, err := store.Open(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		claim, err := shsync.AcceptEnrollBundle(db, rawBundle, fmt.Sprintf("USB-Court-%d", i+5), "UC")
		if err != nil {
			t.Fatalf("AcceptEnrollBundle USB court %d: %v", i+5, err)
		}
		priv := ed25519.NewKeyFromSeed(claim.StationSeed)
		usbCourts[i] = &simStation{
			name:   fmt.Sprintf("USB-Court-%d", i+5),
			path:   dbPath,
			db:     db,
			device: claim.StationDevice,
			priv:   priv,
			pub:    priv.Public().(ed25519.PublicKey),
		}
	}

	// Track every confirmed result EventID authored across all 6 courts so we can assert
	// EVERY confirmed result is either applied in state.Matches OR preserved in state.ReviewInbox!
	var confirmedResults []core.EventID

	ctx := context.Background()
	// Sync all LAN stations once so they hold the Standby pin & court assignments.
	for _, st := range append([]*simStation{standby, court3Replacement}, lanCourts...) {
		if _, err := st.client.ExchangeOnce(ctx); err != nil {
			t.Fatalf("initial exchange %s: %v", st.name, err)
		}
	}

	// Score bouts on LAN Courts 1, 2, 4 and USB Courts 5, 6!
	scoreBout := func(st *simStation, idx int, winnerRed bool, ts int64, reqTag string) core.Event {
		winner := whiteIDs[idx]
		score := core.BoutScore{WhiteIppon: 2}
		if winnerRed {
			winner = redIDs[idx]
			score = core.BoutScore{RedIppon: 2}
		}
		ev, err := st.db.Write(st.device, st.priv, reqTag, store.EventDraft{
			Type: core.MatchEnded,
			Payload: core.ResultPayload{
				MatchID: matchIDs[idx],
				Score:   &score,
				Outcome: core.RecordedOutcome{Kind: core.OutcomePoints, Winner: winner},
			},
			Operator: "SC",
		}, ts)
		if err != nil {
			t.Fatalf("scoreBout(%s, match %d): %v", st.name, idx+1, err)
		}
		confirmedResults = append(confirmedResults, ev.ID)
		return ev
	}

	scoreBout(lanCourts[0], 0, true, now+1000, "res-c1")
	scoreBout(lanCourts[1], 1, false, now+1010, "res-c2")
	scoreBout(lanCourts[3], 3, true, now+1020, "res-c4")
	// Court 3 (original) scores offline (never synced before replacement!)
	scoreBout(lanCourts[2], 2, true, now+1015, "res-c3-old")
	// USB Courts 5 & 6 score completely offline!
	scoreBout(usbCourts[0], 4, true, now+1030, "res-c5-usb")
	scoreBout(usbCourts[1], 5, false, now+1040, "res-c6-usb")

	// Simulate network drops: only Court 1, Court 2, Standby sync before Court 3 replacement.
	for _, st := range []*simStation{lanCourts[0], lanCourts[1], standby} {
		if _, err := st.client.ExchangeOnce(ctx); err != nil {
			t.Fatalf("sync %s: %v", st.name, err)
		}
	}

	// Mid-event Court 3 laptop replacement on Main (L3a -> Court-3-Spare with ThroughSeq=0)!
	mainLog, _, _ := mainDB.RestoreLog(nil)
	mainState := core.FoldTournament(mainLog, mainID)
	c3 := mainState.Courts[courtIDs[2]]
	if _, err := mainDB.Write(mainID, mainPriv, "replace-c3", store.EventDraft{
		Type: core.CourtDeviceChanged,
		Payload: core.CourtReassignment{
			CourtID:            courtIDs[2],
			Previous:           c3.DeviceID,
			Device:             court3Replacement.device,
			ExpectedAssignment: c3.AssignmentEvent,
			ThroughSeq:         0,
		},
		Operator: "HT",
	}, now+1050); err != nil {
		t.Fatalf("replace court 3: %v", err)
	}
	// Sync replacement laptop & Standby; replacement scores Court 3's match from paper (White wins)!
	if _, err := court3Replacement.client.ExchangeOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := standby.client.ExchangeOnce(ctx); err != nil {
		t.Fatal(err)
	}
	scoreBout(court3Replacement, 2, false, now+1060, "res-c3-new")
	if _, err := court3Replacement.client.ExchangeOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := standby.client.ExchangeOnce(ctx); err != nil {
		t.Fatal(err)
	}

	// USB gossip: export pack from USB Court 5 -> USB Court 6 -> Main -> Standby!
	pack5, _, err := shsync.ExportPack(usbCourts[0].db, usbCourts[0].device, usbCourts[0].priv, usbCourts[0].name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := shsync.VerifyAndImportPack(usbCourts[1].db, pack5); err != nil {
		t.Fatalf("gossip USB5 -> USB6: %v", err)
	}
	pack6, _, err := shsync.ExportPack(usbCourts[1].db, usbCourts[1].device, usbCourts[1].priv, usbCourts[1].name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := shsync.VerifyAndImportPack(mainDB, pack6); err != nil {
		t.Fatalf("gossip USB6 -> Main: %v", err)
	}
	if _, err := standby.client.ExchangeOnce(ctx); err != nil {
		t.Fatal(err)
	}

	// --- MAIN FAILURE & STANDBY PROMOTION ---
	_ = mainHub.Stop()
	// Partitioned Old Main writes a slow-clock post-cutoff DivisionDefined that must NOT survive!
	oldMainSeqBeforeFail, _ := standby.db.LastSeq(mainID)
	if _, err := mainDB.Write(mainID, mainPriv, "ghost-div", store.EventDraft{
		Type:     core.DivisionDefined,
		Payload:  core.Division{ID: core.EntityID("77777777-0000-4000-8000-000000000001"), Name: "Ghost Division", CourtID: courtIDs[0]},
		Operator: "HT",
	}, now+1055); err != nil {
		t.Fatalf("old Main slow-clock write: %v", err)
	}

	// Standby promotes to Main citing its BackupDesignationEvent + ThroughSeq = oldMainSeqBeforeFail!
	sbLog, _, _ := standby.db.RestoreLog(nil)
	sbState := core.FoldTournament(sbLog, mainID)
	if _, err := standby.db.Write(standby.device, standby.priv, "promote-standby", store.EventDraft{
		Type: core.MainChanged,
		Payload: core.MainHandoff{
			Previous:    sbState.Authority.Revision,
			Designation: sbState.Authority.BackupDesignationEvent,
			Successor:   standby.device,
			ThroughSeq:  oldMainSeqBeforeFail,
		},
		Operator: "SB",
	}, now+1100); err != nil {
		t.Fatalf("Standby promotion failed: %v", err)
	}

	// Promoted Standby starts its OWN TLS 1.3 hub; LAN courts fail over WITHOUT re-pairing (pinned Standby key)!
	standbyHub := shsync.NewSyncHub(standby.db, standby.device, standby.priv, nil, nil)
	standbyAddr, err := standbyHub.Start("127.0.0.1:0", false)
	if err != nil {
		t.Fatalf("standbyHub.Start: %v", err)
	}
	defer func() { _ = standbyHub.Stop() }()

	// Failover all LAN stations (including Court 4 and replaced Court 3 original laptop!) to Standby's hub!
	allLAN := append([]*simStation{court3Replacement}, lanCourts...)
	for _, st := range allLAN {
		st.client.SetHubAddr(standbyAddr)
		if _, err := st.client.ExchangeOnce(ctx); err != nil {
			t.Fatalf("failover exchange %s -> promoted Standby: %v", st.name, err)
		}
	}

	// Returning original Main & USB courts exchange packs with promoted Standby in randomized order!
	rng := rand.New(rand.NewSource(42))
	packOldMain, _, err := shsync.ExportPack(mainDB, mainID, mainPriv, "Old Main")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := shsync.VerifyAndImportPack(standby.db, packOldMain); err != nil {
		t.Fatalf("returning old Main -> promoted Standby: %v", err)
	}
	// Final convergence rounds across all LAN + USB + returning Old Main in shuffled order.
	for range 2 {
		perm := rng.Perm(len(allLAN))
		for _, idx := range perm {
			if _, err := allLAN[idx].client.ExchangeOnce(ctx); err != nil {
				t.Fatalf("final convergence %s: %v", allLAN[idx].name, err)
			}
		}
		fullPack, _, err := shsync.ExportPack(standby.db, standby.device, standby.priv, "Promoted Standby")
		if err != nil {
			t.Fatal(err)
		}
		for _, st := range append([]*simStation{usbCourts[0], usbCourts[1]}, &simStation{name: "OldMain", db: mainDB}) {
			if _, err := shsync.VerifyAndImportPack(st.db, fullPack); err != nil {
				t.Fatalf("final pack -> %s: %v", st.name, err)
			}
		}
	}

	// Close & reopen ALL 9 SQLite databases (OldMain, Standby, 4 LAN courts, Court3Replacement, 2 USB courts)
	// and assert IDENTICAL accepted events, authority, enrollments, diagnostics, inbox, and match results!
	allPaths := []struct {
		name string
		path string
		db   *store.Store
	}{
		{"OldMain", mainPath, mainDB},
		{"Standby", standby.path, standby.db},
		{"Court1", lanCourts[0].path, lanCourts[0].db},
		{"Court2", lanCourts[1].path, lanCourts[1].db},
		{"Court3-Old", lanCourts[2].path, lanCourts[2].db},
		{"Court3-New", court3Replacement.path, court3Replacement.db},
		{"Court4", lanCourts[3].path, lanCourts[3].db},
		{"Court5-USB", usbCourts[0].path, usbCourts[0].db},
		{"Court6-USB", usbCourts[1].path, usbCourts[1].db},
	}

	var baselineEvents []core.Event
	var baselineState core.TournamentState
	for i, node := range allPaths {
		if err := node.db.Close(); err != nil {
			t.Fatalf("close %s: %v", node.name, err)
		}
		reopened, err := store.OpenExisting(node.path)
		if err != nil {
			t.Fatalf("reopen %s: %v", node.name, err)
		}
		defer reopened.Close()

		log, diags, err := reopened.RestoreLog(nil)
		if err != nil || len(diags) != 0 {
			t.Fatalf("%s RestoreLog: diags=%v, err=%v", node.name, diags, err)
		}
		evts := log.Ordered()
		st := core.FoldTournament(log, mainID)
		if i == 0 {
			baselineEvents = evts
			baselineState = st
			// Verify gate invariants on baseline:
			if st.Authority.Main != standby.device {
				t.Fatalf("Authority.Main = %s, want promoted Standby %s", st.Authority.Main, standby.device)
			}
			if _, ghost := st.Divisions[core.EntityID("77777777-0000-4000-8000-000000000001")]; ghost {
				t.Fatal("old Main's post-cutoff Ghost Division must not be present")
			}
			if st.Matches[matchIDs[2]].Result == nil || st.Matches[matchIDs[2]].Result.Winner != whiteIDs[2] {
				t.Fatalf("Court 3 winner = %+v, want replacement White", st.Matches[matchIDs[2]].Result)
			}
			// Completeness assertion: EVERY confirmed result is either applied in Matches OR in ReviewInbox!
			appliedResults := map[core.EventID]bool{}
			for _, m := range st.Matches {
				if m.ResultEvent.Valid() {
					appliedResults[m.ResultEvent] = true
				}
			}
			inboxEvents := map[core.EventID]bool{}
			for _, item := range st.ReviewInbox {
				inboxEvents[item.EventID] = true
			}
			for _, resID := range confirmedResults {
				if !appliedResults[resID] && !inboxEvents[resID] {
					t.Fatalf("confirmed result %s was silently lost (neither applied nor in ReviewInbox)", resID)
				}
			}
			continue
		}
		if !slices.EqualFunc(evts, baselineEvents, core.Event.SameContent) {
			t.Fatalf("%s accepted events (%d) differ from baseline (%d)", node.name, len(evts), len(baselineEvents))
		}
		if st.Authority.Main != baselineState.Authority.Main || st.Authority.Revision != baselineState.Authority.Revision {
			t.Fatalf("%s authority %+v != baseline %+v", node.name, st.Authority, baselineState.Authority)
		}
		if !reflect.DeepEqual(st.Devices, baselineState.Devices) {
			t.Fatalf("%s Devices differ from baseline:\ngot=%+v\nwant=%+v", node.name, st.Devices, baselineState.Devices)
		}
		if !reflect.DeepEqual(st.ReviewInbox, baselineState.ReviewInbox) {
			t.Fatalf("%s ReviewInbox differs from baseline:\ngot=%+v\nwant=%+v", node.name, st.ReviewInbox, baselineState.ReviewInbox)
		}
		if !reflect.DeepEqual(st.Diagnostics, baselineState.Diagnostics) {
			t.Fatalf("%s Diagnostics differ from baseline:\ngot=%+v\nwant=%+v", node.name, st.Diagnostics, baselineState.Diagnostics)
		}
		if !reflect.DeepEqual(st.Matches, baselineState.Matches) {
			t.Fatalf("%s Matches differ from baseline", node.name)
		}
		if !reflect.DeepEqual(st, baselineState) {
			t.Fatalf("%s full TournamentState differs from baseline", node.name)
		}
	}
}

func TestPhase3AdversarialDisplayIsolationAndWhiteboardDedup(t *testing.T) {
	mainDB, mainID, mainPriv, _, courtID := openMainTestStore(t)
	hub := shsync.NewSyncHub(mainDB, mainID, mainPriv, func(_ core.DeviceID, cid core.EntityID) (any, error) {
		return map[string]string{"public": "ok", "court": string(cid)}, nil
	}, nil)
	addr, err := hub.Start("127.0.0.1:0", false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hub.Stop() }()

	// 1. Pair a Display station -> MUST NOT receive PackBytes, MUST get 200 on /sync/display,
	//    and MUST get 403 Forbidden on /sync/exchange AND /sync/ktpack!
	code, _ := hub.PairCode()
	ctx := context.Background()
	ps, err := shsync.StartLANPairing(ctx, addr, code, "Wall TV", core.RoleDisplay)
	if err != nil {
		t.Fatal(err)
	}
	// Wrong SAS MUST be refused!
	if _, err := hub.ApprovePairing(ps.PairID, "000-000", core.RoleDisplay, "", "HT"); err == nil {
		t.Fatal("expected wrong 6-digit SAS to be rejected")
	}
	if _, err := hub.ApprovePairing(ps.PairID, ps.SAS, core.RoleDisplay, "", "HT"); err != nil {
		t.Fatal(err)
	}
	resp, err := ps.PollApproval(ctx)
	if err != nil || resp.Status != "approved" {
		t.Fatalf("display PollApproval = %+v, %v", resp, err)
	}
	if len(resp.PackBytes) != 0 {
		t.Fatal("display station received private PackBytes on approval!")
	}
	dispPriv := ed25519.NewKeyFromSeed(ps.StationSeed)
	dispCert, err := shsync.NewStationCertificate(ps.StationDevice, dispPriv)
	if err != nil {
		t.Fatal(err)
	}
	dispHTTP := shsync.NewPinnedMTLSClient(dispCert, func() []ed25519.PublicKey {
		return []ed25519.PublicKey{resp.MainPub}
	}, 5*time.Second)

	if _, err := shsync.FetchRemoteDisplay(ctx, dispHTTP, addr, courtID); err != nil {
		t.Fatalf("display /sync/display failed: %v", err)
	}
	// Display attempting /sync/ktpack -> 403!
	rPack, err := dispHTTP.Get("https://" + addr + "/sync/ktpack")
	if err != nil {
		t.Fatal(err)
	}
	_ = rPack.Body.Close()
	if rPack.StatusCode != http.StatusForbidden {
		t.Fatalf("display /sync/ktpack status = %d, want 403 Forbidden", rPack.StatusCode)
	}
	// Display attempting /sync/exchange -> 403!
	rExch, err := dispHTTP.Post("https://"+addr+"/sync/exchange", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = rExch.Body.Close()
	if rExch.StatusCode != http.StatusForbidden {
		t.Fatalf("display /sync/exchange status = %d, want 403 Forbidden", rExch.StatusCode)
	}

	// 2. Whiteboard Attach-Later via session.Service: attach twice -> idempotent dedup!
	svc, err := session.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	mainSess, err := svc.Create("m1", "Main Taikai")
	if err != nil {
		t.Fatal(err)
	}
	wbSess, err := svc.CreateWithOptions("wb1", session.CreateOptions{Name: "Fallback Court", Mode: "whiteboard"})
	if err != nil {
		t.Fatal(err)
	}
	wbSess, err = svc.Start(wbSess.ID, "wb-s1", "Sato", "Tanaka")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Paper(wbSess.ID, "wb-f1", wbSess.Active.ID, "red", "KB", &core.BoutScore{RedIppon: 2}, nil); err != nil {
		t.Fatal(err)
	}

	rep1, err := svc.AttachWhiteboard(mainSess.ID, wbSess.ID, "att-1", "HT", "Fallback Bouts")
	if err != nil {
		t.Fatalf("AttachWhiteboard 1: %v", err)
	}
	if rep1.AdoptedBouts != 1 || rep1.SkippedExisting != 0 {
		t.Fatalf("rep1 = %+v, want 1 adopted, 0 skipped", rep1)
	}
	// Second attach MUST skip already-adopted bout!
	rep2, err := svc.AttachWhiteboard(mainSess.ID, wbSess.ID, "att-2", "HT", "Fallback Bouts")
	if err != nil {
		t.Fatalf("AttachWhiteboard 2: %v", err)
	}
	if rep2.AdoptedBouts != 0 || rep2.SkippedExisting != 1 {
		t.Fatalf("rep2 = %+v, want 0 adopted, 1 skipped", rep2)
	}
	// Verify RemoveSession cleans up cleanly.
	if err := svc.RemoveSession(wbSess.ID); err != nil {
		t.Fatalf("RemoveSession: %v", err)
	}
}
