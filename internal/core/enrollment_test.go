package core_test

import (
	"bytes"
	"crypto/ed25519"
	"slices"
	"testing"

	"github.com/kevin-buckham/shinpanda/internal/core"
)

func genKey(seed byte) (ed25519.PrivateKey, ed25519.PublicKey) {
	priv := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{seed}, ed25519.SeedSize))
	return priv, priv.Public().(ed25519.PublicKey)
}

func setupPhase3Tournament(t *testing.T) (
	log *core.Log,
	mainID core.DeviceID, mainPriv ed25519.PrivateKey, mainAuthor *core.Author,
	courtID, divID, stageID, matchID, redID, whiteID core.EntityID,
) {
	t.Helper()
	mainPriv, mainPub := genKey(1)
	mainID = core.DerivedDeviceID(mainPub)
	log = core.NewLog(core.KeyRing{mainID: mainPub})
	mainAuthor = core.NewAuthor(mainID, mainPriv, 0, core.NewClock(core.HLC{}))

	tourneyID := core.EntityID("11111111-1111-1111-1111-111111111111")
	courtID = core.EntityID("22222222-2222-2222-2222-222222222222")
	divID = core.EntityID("33333333-3333-3333-3333-333333333333")
	stageID = core.EntityID("44444444-4444-4444-4444-444444444444")
	matchID = core.EntityID("55555555-5555-5555-5555-555555555555")
	redID = core.EntityID("66666666-6666-6666-6666-666666666666")
	whiteID = core.EntityID("77777777-7777-7777-7777-777777777777")

	mustAdd := func(typ core.EventType, payload any, ts int64) core.Event {
		e, err := mainAuthor.New(typ, payload, "HT", nil, ts)
		if err != nil {
			t.Fatalf("author %s: %v", typ, err)
		}
		if _, err := log.Add(e); err != nil {
			t.Fatalf("add %s: %v", typ, err)
		}
		return e
	}

	mustAdd(core.TournamentCreated, core.Tournament{
		ID:              tourneyID,
		Name:            "Phase 3 Test Taikai",
		ProtocolVersion: 2,
	}, 1000)
	mustAdd(core.CourtDefined, core.Court{ID: courtID, Name: "Court A", DeviceID: mainID}, 1001)
	mustAdd(core.CompetitorRegistered, core.Competitor{ID: redID, Name: core.Name{Full: "Aka Senshu", Nafuda: "Aka"}}, 1002)
	mustAdd(core.CompetitorRegistered, core.Competitor{ID: whiteID, Name: core.Name{Full: "Shiro Senshu", Nafuda: "Shiro"}}, 1003)
	mustAdd(core.DivisionDefined, core.Division{ID: divID, Name: "Open", CourtID: courtID}, 1004)
	mustAdd(core.StageDefined, core.Stage{ID: stageID, DivisionID: divID, Name: "Matches", Kind: core.FreeMatches}, 1005)
	mustAdd(core.MatchDefined, core.MatchDefinition{ID: matchID, StageID: stageID, CourtID: courtID, RedID: redID, WhiteID: whiteID}, 1006)
	return
}

func TestPhase3ABAAndCutoffPreventStaleMarks(t *testing.T) {
	log, mainID, _, mainAuthor, courtID, _, _, matchID, redID, whiteID := setupPhase3Tournament(t)
	l1Priv, l1Pub := genKey(11)
	l2Priv, l2Pub := genKey(12)
	l1ID := core.DerivedDeviceID(l1Pub)
	l2ID := core.DerivedDeviceID(l2Pub)
	log.Trust(l1ID, l1Pub)
	log.Trust(l2ID, l2Pub)

	addMain := func(typ core.EventType, payload any, ts int64) core.Event {
		e, err := mainAuthor.New(typ, payload, "HT", nil, ts)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := log.Add(e); err != nil {
			t.Fatal(err)
		}
		return e
	}

	addMain(core.DeviceEnrolled, core.DeviceEnrollmentPayload{DeviceID: l1ID, PublicKey: l1Pub, Name: "Court A Laptop 1", Role: core.RoleCourt}, 1010)
	addMain(core.DeviceEnrolled, core.DeviceEnrollmentPayload{DeviceID: l2ID, PublicKey: l2Pub, Name: "Court A Laptop 2", Role: core.RoleCourt}, 1011)

	state := core.FoldTournament(log, mainID)
	assign1 := addMain(core.CourtDeviceChanged, core.CourtReassignment{
		CourtID:            courtID,
		Previous:           mainID,
		Device:             l1ID,
		ExpectedAssignment: state.Courts[courtID].AssignmentEvent,
	}, 1012).ID

	// L1 scores seq 1 (synced) and seq 2 (offline delayed result with OLD HLC) and seq 3 (delayed with FAST HLC).
	l1Author := core.NewAuthor(l1ID, l1Priv, 0, core.NewClock(core.HLC{Wall: 1020}))
	st1 := core.FoldTournament(log, mainID)
	startPayload, err := st1.PrepareMatchPayload(core.MatchStarted, core.MatchRef{MatchID: matchID}, "L1", nil)
	if err != nil {
		t.Fatal(err)
	}
	l1Start, _ := l1Author.New(core.MatchStarted, startPayload, "L1", nil, 1021)
	if _, err := log.Add(l1Start); err != nil {
		t.Fatal(err)
	}
	// L1 offline result authored BEFORE handoff with slow clock (1022) — never synced before Main hands court to L2!
	l1ResPayload, err := st1.PrepareMatchPayload(core.MatchEnded, core.ResultPayload{
		MatchID: matchID,
		Score:   &core.BoutScore{RedIppon: 2},
		Outcome: core.RecordedOutcome{Kind: core.OutcomePoints, Winner: redID},
	}, "L1", nil)
	if err != nil {
		t.Fatal(err)
	}
	l1DelayedSlow, _ := l1Author.New(core.MatchEnded, l1ResPayload, "L1", nil, 1022)

	// Main hands Court A from L1 -> L2 with ThroughSeq: 1.
	assign2 := addMain(core.CourtDeviceChanged, core.CourtReassignment{
		CourtID:            courtID,
		Previous:           l1ID,
		Device:             l2ID,
		ExpectedAssignment: assign1,
		ThroughSeq:         1,
	}, 1030).ID

	// L2 enters White win from paper under assign2.
	l2Author := core.NewAuthor(l2ID, l2Priv, 0, core.NewClock(core.HLC{Wall: 1035}))
	st2 := core.FoldTournament(log, mainID)
	l2ResPayload, err := st2.PrepareMatchPayload(core.MatchEnded, core.ResultPayload{
		MatchID: matchID,
		Score:   &core.BoutScore{WhiteIppon: 2},
		Outcome: core.RecordedOutcome{Kind: core.OutcomePoints, Winner: whiteID},
	}, "L2", nil)
	if err != nil {
		t.Fatal(err)
	}
	l2Res, _ := l2Author.New(core.MatchEnded, l2ResPayload, "L2", nil, 1036)
	if _, err := log.Add(l2Res); err != nil {
		t.Fatal(err)
	}

	// Main hands Court A BACK to L1 (L1 -> L2 -> L1 ABA!).
	addMain(core.CourtDeviceChanged, core.CourtReassignment{
		CourtID:            courtID,
		Previous:           l2ID,
		Device:             l1ID,
		ExpectedAssignment: assign2,
		ThroughSeq:         1,
	}, 1040)

	// L1's old delayed slow-clock result AND an ABA fast-clock event carrying assign1 arrive later!
	l1DelayedFast, _ := l1Author.New(core.PointAwarded, l1ResPayload, "L1", nil, 1050)
	if _, err := log.Add(l1DelayedSlow); err != nil {
		t.Fatal(err)
	}
	if _, err := log.Add(l1DelayedFast); err != nil {
		t.Fatal(err)
	}

	final := core.FoldTournament(log, mainID)
	got := final.Matches[matchID]
	if got.Result == nil || got.Result.Winner != whiteID {
		t.Fatalf("match winner = %+v, want White (%s); L1 delayed mark must not overwrite L2", got.Result, whiteID)
	}
	if len(final.ReviewInbox) < 2 {
		t.Fatalf("ReviewInbox = %+v, want both delayed L1 events captured for Main review", final.ReviewInbox)
	}
}

func TestPhase3StandbyPromotionSlowClockAndRevokedRecoveryRefused(t *testing.T) {
	log, mainID, _, mainAuthor, courtID, _, _, matchID, redID, _ := setupPhase3Tournament(t)
	stPriv, stPub := genKey(21)
	revPriv, revPub := genKey(22)
	recPriv, recPub := genKey(23)
	stID := core.DerivedDeviceID(stPub)
	revID := core.DerivedDeviceID(revPub)
	recID := core.DerivedDeviceID(recPub)
	log.Trust(stID, stPub)
	log.Trust(revID, revPub)
	log.Trust(recID, recPub)

	addMain := func(typ core.EventType, payload any, ts int64) core.Event {
		e, err := mainAuthor.New(typ, payload, "HT", nil, ts)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := log.Add(e); err != nil {
			t.Fatal(err)
		}
		return e
	}

	addMain(core.DeviceEnrolled, core.DeviceEnrollmentPayload{DeviceID: stID, PublicKey: stPub, Name: "Standby", Role: core.RoleStandby}, 1010)
	addMain(core.DeviceEnrolled, core.DeviceEnrollmentPayload{DeviceID: revID, PublicKey: revPub, Name: "Old Standby", Role: core.RoleStandby}, 1011)
	addMain(core.DeviceEnrolled, core.DeviceEnrollmentPayload{DeviceID: recID, PublicKey: recPub, Name: "Recovery", Role: core.RoleSpare}, 1012)

	// Designate revID, then revoke revID!
	st0 := core.FoldTournament(log, mainID)
	revDesig := addMain(core.BackupMainDesignated, core.BackupDesignation{Previous: st0.Authority.Revision, Backup: revID}, 1013)
	addMain(core.DeviceEnrolled, core.DeviceEnrollmentPayload{DeviceID: revID, Revoked: true, ThroughSeq: 1}, 1014)

	// Revoked standby tries to promote recID using a detached recovery proof -> MUST BE REFUSED!
	handoffRevoked := core.MainHandoff{
		Previous:     revDesig.ID,
		Designation:  revDesig.ID,
		Successor:    recID,
		AuthorizedBy: revID,
	}
	if err := handoffRevoked.Authorize(st0.Tournament.ID, recPub, revPriv); err != nil {
		t.Fatal(err)
	}
	recAuthor := core.NewAuthor(recID, recPriv, 0, core.NewClock(core.HLC{Wall: 1015}))
	revPromoEvt, _ := recAuthor.New(core.MainChanged, handoffRevoked, "RC", nil, 1016)
	if _, err := log.Add(revPromoEvt); err != nil {
		t.Fatal(err)
	}
	if afterRev := core.FoldTournament(log, mainID); afterRev.Authority.Main != mainID {
		t.Fatalf("revoked standby recovery succeeded: Main = %s, want %s", afterRev.Authority.Main, mainID)
	}

	// Now Main designates stID as Standby at seq N, then gets partitioned with a SLOW clock.
	st1 := core.FoldTournament(log, mainID)
	stDesig := addMain(core.BackupMainDesignated, core.BackupDesignation{Previous: st1.Authority.Revision, Backup: stID}, 1020)
	cutoffSeq := stDesig.ID.Seq

	// Partitioned Old Main writes a structural division AND tries to replace Standby at slow clock (1025-1026),
	// AND also scores its own Court A match (which it still owns as Court A!).
	oldMainDiv := addMain(core.DivisionDefined, core.Division{ID: core.EntityID("88888888-8888-8888-8888-888888888888"), Name: "Ghost Div", CourtID: courtID}, 1025)
	_ = oldMainDiv
	stCur := core.FoldTournament(log, mainID)
	courtPayload, err := stCur.PrepareMatchPayload(core.MatchEnded, core.ResultPayload{
		MatchID: matchID,
		Score:   &core.BoutScore{RedIppon: 2},
		Outcome: core.RecordedOutcome{Kind: core.OutcomePoints, Winner: redID},
	}, "HT", nil)
	if err != nil {
		t.Fatal(err)
	}
	addMain(core.MatchEnded, courtPayload, 1026)

	// Standby promotes at HLC 1050 citing stDesig + ThroughSeq = cutoffSeq!
	stAuthor := core.NewAuthor(stID, stPriv, 0, core.NewClock(core.HLC{Wall: 1050}))
	promoEvt, _ := stAuthor.New(core.MainChanged, core.MainHandoff{
		Previous:    stDesig.ID,
		Designation: stDesig.ID,
		Successor:   stID,
		ThroughSeq:  cutoffSeq,
	}, "SB", nil, 1051)
	if _, err := log.Add(promoEvt); err != nil {
		t.Fatal(err)
	}

	final := core.FoldTournament(log, mainID)
	if final.Authority.Main != stID {
		t.Fatalf("Authority.Main = %s, want Standby %s", final.Authority.Main, stID)
	}
	if _, exists := final.Divisions[core.EntityID("88888888-8888-8888-8888-888888888888")]; exists {
		t.Fatal("partitioned old Main's post-cutoff DivisionDefined should have been cut off")
	}
	// Old Main STILL owns Court A, so its Court A match result MUST still apply!
	if final.Matches[matchID].Result == nil || final.Matches[matchID].Result.Winner != redID {
		t.Fatalf("old Main's own Court A scoring should still be allowed after Main authority moved; got %+v", final.Matches[matchID].Result)
	}
}

func TestPhase3InviteClaimSingleUseAndResultAdoptionDedup(t *testing.T) {
	log, mainID, _, mainAuthor, courtID, _, _, matchID, redID, _ := setupPhase3Tournament(t)
	invPriv, invPub := genKey(31)
	lap1Priv, lap1Pub := genKey(32)
	lap2Priv, lap2Pub := genKey(33)
	lap1ID := core.DerivedDeviceID(lap1Pub)
	lap2ID := core.DerivedDeviceID(lap2Pub)
	log.Trust(lap1ID, lap1Pub)
	log.Trust(lap2ID, lap2Pub)

	st0 := core.FoldTournament(log, mainID)
	inviteID := core.EntityID("99999999-9999-9999-9999-999999999999")
	invEvt, _ := mainAuthor.New(core.DeviceInviteIssued, core.DeviceInvite{
		InviteID:           inviteID,
		InviteKey:          invPub,
		Name:               "Court A Station",
		Role:               core.RoleCourt,
		AssignCourtID:      courtID,
		ExpectedAssignment: st0.Courts[courtID].AssignmentEvent,
	}, "HT", nil, 1020)
	log.Add(invEvt)

	// Laptop 1 claims invite -> succeeds and becomes Court A owner.
	proof1, err := core.SignInviteClaim(st0.Tournament.ID, inviteID, lap1ID, lap1Pub, invPriv)
	if err != nil {
		t.Fatal(err)
	}
	lap1Author := core.NewAuthor(lap1ID, lap1Priv, 0, core.NewClock(core.HLC{Wall: 1025}))
	claim1, _ := lap1Author.New(core.DeviceInviteClaimed, core.DeviceInviteClaim{
		InviteID: inviteID, DeviceID: lap1ID, PublicKey: lap1Pub, Name: "Court A (Lap1)", InviteProof: proof1,
	}, "L1", nil, 1026)
	log.Add(claim1)

	// Laptop 2 opens the SAME enrollment file -> rejected & flagged in ReviewInbox!
	proof2, err := core.SignInviteClaim(st0.Tournament.ID, inviteID, lap2ID, lap2Pub, invPriv)
	if err != nil {
		t.Fatal(err)
	}
	lap2Author := core.NewAuthor(lap2ID, lap2Priv, 0, core.NewClock(core.HLC{Wall: 1028}))
	claim2, _ := lap2Author.New(core.DeviceInviteClaimed, core.DeviceInviteClaim{
		InviteID: inviteID, DeviceID: lap2ID, PublicKey: lap2Pub, Name: "Court A (Lap2)", InviteProof: proof2,
	}, "L2", nil, 1029)
	log.Add(claim2)

	st := core.FoldTournament(log, mainID)
	if st.Courts[courtID].DeviceID != lap1ID {
		t.Fatalf("Court A owner = %s, want %s", st.Courts[courtID].DeviceID, lap1ID)
	}
	if _, enrolled := st.Devices[lap2ID]; enrolled {
		t.Fatal("duplicate invite claimant lap2 should not be enrolled")
	}
	if len(st.ReviewInbox) == 0 {
		t.Fatal("duplicate invite claim should be flagged in ReviewInbox")
	}

	// Main adopts a Whiteboard result twice -> first succeeds, second deduplicated/rejected,
	// then ResultCorrected supersedes it cleanly.
	wbTourney := core.EntityID("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa")
	wbEvent := core.EventID{Device: "wb-laptop", Seq: 7}
	adopt1, _ := mainAuthor.New(core.ResultAdopted, core.ResultAdoption{
		MatchID:            matchID,
		SourceTournamentID: wbTourney,
		SourceEventID:      wbEvent,
		Score:              &core.BoutScore{RedIppon: 2},
		Outcome:            core.RecordedOutcome{Kind: core.OutcomePoints, Winner: redID},
		Note:               "Attached from Whiteboard",
	}, "HT", nil, 1040)
	adopt2, _ := mainAuthor.New(core.ResultAdopted, core.ResultAdoption{
		MatchID:            matchID,
		SourceTournamentID: wbTourney,
		SourceEventID:      wbEvent,
		Score:              &core.BoutScore{RedIppon: 2},
		Outcome:            core.RecordedOutcome{Kind: core.OutcomePoints, Winner: redID},
	}, "HT", nil, 1041)
	log.Add(adopt1)
	log.Add(adopt2)

	stAfterAdopt := core.FoldTournament(log, mainID)
	if stAfterAdopt.Matches[matchID].Result == nil || stAfterAdopt.Matches[matchID].ResultSource != "whiteboard" {
		t.Fatalf("adopted result = %+v", stAfterAdopt.Matches[matchID])
	}
	// Supersede adopted result with ResultCorrected.
	resEvent := stAfterAdopt.Matches[matchID].ResultEvent
	corrPayload, err := stAfterAdopt.PrepareMatchPayload(core.ResultCorrected, core.ResultPayload{
		MatchID: matchID,
		Score:   &core.BoutScore{RedIppon: 2, WhiteIppon: 1},
		Outcome: core.RecordedOutcome{Kind: core.OutcomePoints, Winner: redID},
		Note:    "Paper sheet showed White kote",
	}, "HT", &resEvent)
	if err != nil {
		t.Fatal(err)
	}
	corrEvt, _ := mainAuthor.New(core.ResultCorrected, corrPayload, "HT", &resEvent, 1042)
	log.Add(corrEvt)

	stFinal := core.FoldTournament(log, mainID)
	if stFinal.Matches[matchID].Score.WhiteIppon != 1 || len(stFinal.Matches[matchID].Corrections) != 2 {
		t.Fatalf("corrected adopted match = %+v, corrections = %+v", stFinal.Matches[matchID].Score, stFinal.Matches[matchID].Corrections)
	}
}

func TestSyncStateDetectsEqualVectorFork(t *testing.T) {
	priv, pub := genKey(41)
	dev := core.DerivedDeviceID(pub)
	keys := core.KeyRing{dev: pub}
	logA := core.NewLog(keys)
	logB := core.NewLog(keys)

	a1 := core.NewAuthor(dev, priv, 0, core.NewClock(core.HLC{}))
	a2 := core.NewAuthor(dev, priv, 0, core.NewClock(core.HLC{}))
	e1, _ := a1.New(core.Note, "branch A", "AA", nil, 100)
	e2, _ := a2.New(core.Note, "branch B", "AA", nil, 100)
	logA.Add(e1)
	logB.Add(e2)

	stateB := logB.SyncState()
	if got := core.DetectForks(logA, stateB); !slices.Equal(got, []core.DeviceID{dev}) {
		t.Fatalf("DetectForks = %v, want [%s]", got, dev)
	}
}
