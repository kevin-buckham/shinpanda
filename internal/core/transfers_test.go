package core

import (
	"crypto/ed25519"
	"crypto/rand"
	"reflect"
	"testing"
)

func mustTestKey(t *testing.T) (DeviceID, ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}
	return DerivedDeviceID(pub), pub, priv
}

type transferHarness struct {
	t       *testing.T
	log     *Log
	keys    KeyRing
	mainID  DeviceID
	mainPub ed25519.PublicKey
	mainKey ed25519.PrivateKey
	devA    DeviceID
	keyA    ed25519.PrivateKey
	devB    DeviceID
	keyB    ed25519.PrivateKey
	authors map[DeviceID]*Author
	walls   map[DeviceID]int64
	tID     EntityID
	courtA  EntityID
	courtB  EntityID
	divID   EntityID
	stageID EntityID
	redID   EntityID
	whiteID EntityID
	match1  EntityID
	match2  EntityID
}

func newTransferHarness(t *testing.T) *transferHarness {
	t.Helper()
	mainID, mainPub, mainKey := mustTestKey(t)
	devA, pubA, keyA := mustTestKey(t)
	devB, pubB, keyB := mustTestKey(t)
	keys := KeyRing{mainID: mainPub, devA: pubA, devB: pubB}

	h := &transferHarness{
		t:       t,
		log:     NewLog(keys),
		keys:    keys,
		mainID:  mainID,
		mainPub: mainPub,
		mainKey: mainKey,
		devA:    devA,
		keyA:    keyA,
		devB:    devB,
		keyB:    keyB,
		authors: map[DeviceID]*Author{
			mainID: NewAuthor(mainID, mainKey, 0, NewClock(HLC{})),
			devA:   NewAuthor(devA, keyA, 0, NewClock(HLC{})),
			devB:   NewAuthor(devB, keyB, 0, NewClock(HLC{})),
		},
		walls:   map[DeviceID]int64{mainID: 1700000000000, devA: 1700000000000, devB: 1700000000000},
		tID:     "10000000-0000-4000-8000-000000000001",
		courtA:  "10000000-0000-4000-8000-000000000010",
		courtB:  "10000000-0000-4000-8000-000000000011",
		divID:   "10000000-0000-4000-8000-000000000020",
		stageID: "10000000-0000-4000-8000-000000000021",
		redID:   "10000000-0000-4000-8000-000000000030",
		whiteID: "10000000-0000-4000-8000-000000000031",
		match1:  "10000000-0000-4000-8000-000000000041",
		match2:  "10000000-0000-4000-8000-000000000042",
	}

	h.emit(mainID, "M", TournamentCreated, Tournament{
		ID:              h.tID,
		Name:            "Transfer Gate Taikai",
		ProtocolVersion: 2,
	}, 0)
	h.emit(mainID, "M", DeviceEnrolled, DeviceEnrollmentPayload{
		DeviceID:  mainID,
		PublicKey: mainPub,
		Name:      "Head Table",
		Role:      RoleMain,
	}, 0)
	h.emit(mainID, "M", DeviceEnrolled, DeviceEnrollmentPayload{
		DeviceID:  devA,
		PublicKey: pubA,
		Name:      "Court A Laptop",
		Role:      RoleCourt,
	}, 0)
	h.emit(mainID, "M", DeviceEnrolled, DeviceEnrollmentPayload{
		DeviceID:  devB,
		PublicKey: pubB,
		Name:      "Court B Laptop",
		Role:      RoleCourt,
	}, 0)
	h.emit(mainID, "M", CourtDefined, Court{ID: h.courtA, Name: "Court A", DeviceID: devA}, 0)
	h.emit(mainID, "M", CourtDefined, Court{ID: h.courtB, Name: "Court B", DeviceID: devB}, 0)
	h.emit(mainID, "M", DivisionDefined, Division{ID: h.divID, Name: "Adults", CourtID: h.courtA}, 0)
	h.emit(mainID, "M", CompetitorRegistered, Competitor{ID: h.redID, DivisionGroup: "Adults", Name: Name{Full: "Red Fighter", Nafuda: "RED"}}, 0)
	h.emit(mainID, "M", CompetitorRegistered, Competitor{ID: h.whiteID, DivisionGroup: "Adults", Name: Name{Full: "White Fighter", Nafuda: "WHT"}}, 0)
	h.emit(mainID, "M", StageDefined, Stage{ID: h.stageID, DivisionID: h.divID, Name: "Main", Kind: FreeMatches, CompetitorIDs: []EntityID{h.redID, h.whiteID}}, 0)
	h.emit(mainID, "M", MatchDefined, MatchDefinition{ID: h.match1, StageID: h.stageID, CourtID: h.courtA, Round: 1, MatchCode: "A-1", RedID: h.redID, WhiteID: h.whiteID}, 0)
	h.emit(mainID, "M", MatchDefined, MatchDefinition{ID: h.match2, StageID: h.stageID, CourtID: h.courtA, Round: 1, MatchCode: "A-2", RedID: h.whiteID, WhiteID: h.redID}, 0)
	if st := h.state(); len(st.Diagnostics) > 0 {
		t.Fatalf("unexpected setup diagnostics: %+v", st.Diagnostics)
	}
	return h
}

func (h *transferHarness) sign(dev DeviceID, op string, typ EventType, payload any, wallOverride int64) Event {
	h.t.Helper()
	wall := wallOverride
	if wall == 0 {
		h.walls[dev] += 100
		wall = h.walls[dev]
	}
	e, err := h.authors[dev].New(typ, payload, op, nil, wall)
	if err != nil {
		h.t.Fatalf("author %s: %v", typ, err)
	}
	return e
}

func (h *transferHarness) emit(dev DeviceID, op string, typ EventType, payload any, wallOverride int64) Event {
	h.t.Helper()
	e := h.sign(dev, op, typ, payload, wallOverride)
	if _, err := h.log.Add(e); err != nil {
		h.t.Fatalf("add %s: %v", typ, err)
	}
	for other, a := range h.authors {
		if other != dev {
			_ = a.clock.Observe(e.HLC, e.HLC.Wall)
		}
		if e.HLC.Wall > h.walls[other] {
			h.walls[other] = e.HLC.Wall
		}
	}
	return e
}

func (h *transferHarness) state() TournamentState {
	return FoldTournament(h.log, h.mainID)
}

func TestOwnershipTransferABAProtection(t *testing.T) {
	h := newTransferHarness(t)
	st0 := h.state()
	assignA := st0.Courts[h.courtA].AssignmentEvent
	assignB := st0.Courts[h.courtB].AssignmentEvent

	// Move match1: Court A -> Court B (gen 1)
	tr1 := EntityID("20000000-0000-4000-8000-000000000001")
	req1 := h.emit(h.mainID, "M", OwnershipTransferRequested, OwnershipTransferRequest{
		TransferID:  tr1,
		MatchIDs:    []EntityID{h.match1},
		FromCourtID: h.courtA,
		ToCourtID:   h.courtB,
	}, 0)
	ack1 := h.emit(h.devA, "A", OwnershipTransferAcked, OwnershipTransferAck{
		TransferID:       tr1,
		RequestEvent:     req1.ID,
		FromCourtID:      h.courtA,
		ToCourtID:        h.courtB,
		AcceptedMatchIDs: []EntityID{h.match1},
		Assignment:       assignA,
	}, 0)

	st1 := h.state()
	if st1.Matches[h.match1].CourtID != h.courtB || st1.Matches[h.match1].OwnerGeneration != ack1.ID {
		t.Fatalf("after A->B: court=%s gen=%v want %s / %v", st1.Matches[h.match1].CourtID, st1.Matches[h.match1].OwnerGeneration, h.courtB, ack1.ID)
	}

	// Move match1 back: Court B -> Court A (gen 2) — same court devices as initial!
	tr2 := EntityID("20000000-0000-4000-8000-000000000002")
	req2 := h.emit(h.mainID, "M", OwnershipTransferRequested, OwnershipTransferRequest{
		TransferID:          tr2,
		MatchIDs:            []EntityID{h.match1},
		FromCourtID:         h.courtB,
		ToCourtID:           h.courtA,
		ExpectedGenerations: map[EntityID]EventID{h.match1: ack1.ID},
	}, 0)
	ack2 := h.emit(h.devB, "B", OwnershipTransferAcked, OwnershipTransferAck{
		TransferID:       tr2,
		RequestEvent:     req2.ID,
		FromCourtID:      h.courtB,
		ToCourtID:        h.courtA,
		AcceptedMatchIDs: []EntityID{h.match1},
		Assignment:       assignB,
	}, 0)

	st2 := h.state()
	if st2.Matches[h.match1].CourtID != h.courtA || st2.Matches[h.match1].OwnerGeneration != ack2.ID {
		t.Fatalf("after B->A: court=%s gen=%v want %s / %v", st2.Matches[h.match1].CourtID, st2.Matches[h.match1].OwnerGeneration, h.courtA, ack2.ID)
	}

	// Stale Court A event from generation 0 (empty OwnerGeneration, even with current assignA!) MUST be rejected & routed to ReviewInbox!
	h.emit(h.devA, "A", MatchStarted, map[string]any{
		"match_id":   h.match1,
		"red_id":     h.redID,
		"white_id":   h.whiteID,
		"assignment": assignA,
	}, 0)
	st3 := h.state()
	if st3.Matches[h.match1].Started {
		t.Fatalf("stale generation-0 MatchStarted on A->B->A match MUST be rejected")
	}
	if len(st3.ReviewInbox) == 0 {
		t.Fatalf("expected stale generation-0 event in ReviewInbox")
	}

	// Fresh Court A event carrying current OwnerGeneration (ack2.ID) MUST succeed!
	h.emit(h.devA, "A", MatchStarted, map[string]any{
		"match_id":         h.match1,
		"red_id":           h.redID,
		"white_id":         h.whiteID,
		"assignment":       assignA,
		"owner_generation": ack2.ID,
	}, 0)
	st4 := h.state()
	if !st4.Matches[h.match1].Started {
		t.Fatalf("valid generation-2 MatchStarted on A->B->A match should succeed; diagnostics=%v", st4.Diagnostics)
	}
}

func TestOwnershipForcedEarlierHLCAndOrderConvergence(t *testing.T) {
	// Test offline result with HLC earlier, equal, and later than Main's OwnershipForced,
	// imported in opposite delivery orders. Offline result MUST never beat Force and MUST
	// route to ReviewInbox while all nodes converge to identical canonical state!
	for _, tc := range []struct {
		name         string
		offlineDelta int64
	}{
		{"earlier_hlc", -5000},
		{"equal_hlc", 0},
		{"later_hlc", +5000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newTransferHarness(t)
			st0 := h.state()
			assignA := st0.Courts[h.courtA].AssignmentEvent
			assignB := st0.Courts[h.courtB].AssignmentEvent

			// Record pre-force events on devA that Main HAS seen (seq 1..2)
			preStart := h.emit(h.devA, "A", MatchStarted, map[string]any{
				"match_id":   h.match1,
				"red_id":     h.redID,
				"white_id":   h.whiteID,
				"assignment": assignA,
			}, 1700000005000)
			prePoint := h.emit(h.devA, "A", PointAwarded, map[string]any{
				"match_id":      h.match1,
				"competitor_id": h.redID,
				"target":        "men",
				"red_id":        h.redID,
				"white_id":      h.whiteID,
				"assignment":    assignA,
			}, 1700000005100)
			throughSeq := prePoint.ID.Seq // Main saw seq 1..2

			forceWall := int64(1700000010000)
			// Offline Court A confirms match1 at seq 3 with earlier/equal/later HLC!
			offlineAuthor := NewAuthor(h.devA, h.keyA, throughSeq, NewClock(HLC{Wall: forceWall + tc.offlineDelta - 1000}))
			offlineResult, err := offlineAuthor.New(MatchEnded, map[string]any{
				"match_id":   h.match1,
				"red_id":     h.redID,
				"white_id":   h.whiteID,
				"assignment": assignA,
				"outcome":    RecordedOutcome{Kind: OutcomePoints, Winner: h.redID},
				"score":      &BoutScore{RedIppon: 2, WhiteIppon: 0},
			}, "A", nil, forceWall+tc.offlineDelta)
			if err != nil {
				t.Fatalf("offline author: %v", err)
			}

			// Main forces match1 off offline Court A to Court B with ThroughSeq=2
			forceEvt := h.sign(h.mainID, "M", OwnershipForced, OwnershipForce{
				MatchIDs:     []EntityID{h.match1},
				FromCourtID:  h.courtA,
				ToCourtID:    h.courtB,
				SourceDevice: h.devA,
				ThroughSeq:   throughSeq,
				Note:         "Court A laptop lost power",
			}, forceWall)

			// Court B resumes the interrupted bout (preserving Red's Men!) and awards White two points + confirms White win!
			bPoint1 := h.sign(h.devB, "B", PointAwarded, map[string]any{
				"match_id":         h.match1,
				"competitor_id":    h.whiteID,
				"target":           "kote",
				"red_id":           h.redID,
				"white_id":         h.whiteID,
				"assignment":       assignB,
				"owner_generation": forceEvt.ID,
			}, forceWall+10000)
			bPoint2 := h.sign(h.devB, "B", PointAwarded, map[string]any{
				"match_id":         h.match1,
				"competitor_id":    h.whiteID,
				"target":           "do",
				"red_id":           h.redID,
				"white_id":         h.whiteID,
				"assignment":       assignB,
				"owner_generation": forceEvt.ID,
			}, forceWall+10100)
			bEnd := h.sign(h.devB, "B", MatchEnded, map[string]any{
				"match_id":         h.match1,
				"red_id":           h.redID,
				"white_id":         h.whiteID,
				"assignment":       assignB,
				"owner_generation": forceEvt.ID,
				"outcome":          RecordedOutcome{Kind: OutcomePoints, Winner: h.whiteID},
			}, forceWall+10200)

			// Check intermediate forced takeover state before Court B finishes
			midLog := NewLog(h.keys)
			for _, e := range h.log.Ordered() {
				_, _ = midLog.Add(e)
			}
			_, _ = midLog.Add(forceEvt)
			midState := FoldTournament(midLog, h.mainID)
			midMatch := midState.Matches[h.match1]
			if midMatch.CourtID != h.courtB || !midMatch.Started || !midMatch.InterruptedTakeover || midMatch.InterruptedFromCourt != h.courtA {
				t.Fatalf("forced live takeover did not preserve live state: %+v", midMatch)
			}
			if r, _ := midMatch.LiveScore.Totals(); len(midMatch.Scorecard) != 1 || r != 1 || preStart.ID != midMatch.StartEvent {
				t.Fatalf("forced live takeover lost pre-force scorecard: len=%d live=%+v", len(midMatch.Scorecard), midMatch.LiveScore)
			}

			// Replay in opposite delivery orders: (force first, offline last) vs (offline first, force last)
			baseEvents := h.log.Ordered()
			orders := [][]Event{
				{forceEvt, bPoint1, bPoint2, bEnd, offlineResult},
				{offlineResult, bEnd, bPoint2, bPoint1, forceEvt},
			}
			var baseline TournamentState
			for i, tail := range orders {
				l := NewLog(h.keys)
				for _, e := range baseEvents {
					if _, err := l.Add(e); err != nil {
						t.Fatalf("base add: %v", err)
					}
				}
				for _, e := range tail {
					if _, err := l.Add(e); err != nil {
						t.Fatalf("tail add: %v", err)
					}
				}
				st := FoldTournament(l, h.mainID)
				m := st.Matches[h.match1]
				if m.Result == nil || m.Result.Winner != h.whiteID {
					t.Fatalf("order %d: expected Court B winner %s, got %+v (diag=%v)", i, h.whiteID, m.Result, st.Diagnostics)
				}
				if r, w := m.Score.Totals(); r != 1 || w != 2 {
					t.Fatalf("order %d: expected preserved pre-force 1-2 score, got %+v", i, m.Score)
				}
				if m.InterruptedTakeover {
					t.Fatalf("order %d: InterruptedTakeover should clear after confirmed result", i)
				}
				foundOfflineInInbox := false
				for _, item := range st.ReviewInbox {
					if item.EventID == offlineResult.ID {
						foundOfflineInInbox = true
					}
				}
				if !foundOfflineInInbox {
					t.Fatalf("order %d: offline result %v missing from ReviewInbox", i, offlineResult.ID)
				}
				if i == 0 {
					baseline = st
				} else if !reflect.DeepEqual(st, baseline) {
					t.Fatalf("order %d diverged from baseline canonical state", i)
				}
			}
		})
	}
}

func TestTransferPartialAckAndValidation(t *testing.T) {
	h := newTransferHarness(t)
	st0 := h.state()
	assignA := st0.Courts[h.courtA].AssignmentEvent

	// Start match1 on Court A so only match2 is eligible for auto-ack!
	h.emit(h.devA, "A", MatchStarted, map[string]any{
		"match_id":   h.match1,
		"red_id":     h.redID,
		"white_id":   h.whiteID,
		"assignment": assignA,
	}, 0)

	trID := EntityID("20000000-0000-4000-8000-000000000009")
	req := h.emit(h.mainID, "M", OwnershipTransferRequested, OwnershipTransferRequest{
		TransferID:  trID,
		MatchIDs:    []EntityID{h.match1, h.match2},
		FromCourtID: h.courtA,
		ToCourtID:   h.courtB,
	}, 0)

	// Ack accepts match2 and declines match1 as already_started
	ack := h.emit(h.devA, "A", OwnershipTransferAcked, OwnershipTransferAck{
		TransferID:       trID,
		RequestEvent:     req.ID,
		FromCourtID:      h.courtA,
		ToCourtID:        h.courtB,
		AcceptedMatchIDs: []EntityID{h.match2},
		DeclinedMatchIDs: map[EntityID]string{h.match1: "already_started"},
		Assignment:       assignA,
	}, 0)

	st := h.state()
	if st.Matches[h.match1].CourtID != h.courtA {
		t.Fatalf("started match1 must stay on Court A")
	}
	if st.Matches[h.match2].CourtID != h.courtB || st.Matches[h.match2].OwnerGeneration != ack.ID {
		t.Fatalf("unstarted match2 should move to Court B with generation %v", ack.ID)
	}
	tr := st.PendingTransfers[trID]
	if !tr.Closed || tr.MatchStatuses[h.match2] != "accepted" || tr.MatchStatuses[h.match1] != "declined" {
		t.Fatalf("unexpected transfer status: %+v", tr)
	}
}

func TestAnnouncementsAndSpiritAwardsMainOnly(t *testing.T) {
	h := newTransferHarness(t)
	annID := EntityID("30000000-0000-4000-8000-000000000001")

	// Non-Main cannot publish announcements or Spirit awards
	h.emit(h.devA, "A", AnnouncementPublished, AnnouncementPayload{
		ID: annID, Text: "Unauthorized", Active: true,
	}, 0)
	h.emit(h.devA, "A", SpiritAwardRecorded, SpiritAwardPayload{
		DivisionID: h.divID, CompetitorID: h.redID, SelectedBy: "Sensei",
	}, 0)
	st := h.state()
	if len(st.Announcements) != 0 || len(st.SpiritAwards) != 0 {
		t.Fatalf("non-main should not set announcements or spirit awards")
	}

	// Main publishes announcement and records Spirit award
	h.emit(h.mainID, "M", AnnouncementPublished, AnnouncementPayload{
		ID: annID, Text: "Lunch break until 1:00 PM", Active: true,
	}, 0)
	h.emit(h.mainID, "M", SpiritAwardRecorded, SpiritAwardPayload{
		DivisionID: h.divID, CompetitorID: h.redID, SelectedBy: "Shunin Tanaka", Note: "Great kiai",
	}, 0)
	st = h.state()
	if !st.Announcements[annID].Active || st.Announcements[annID].Text != "Lunch break until 1:00 PM" {
		t.Fatalf("announcement not active: %+v", st.Announcements[annID])
	}
	if st.SpiritAwards[h.divID].CompetitorID != h.redID || st.SpiritAwards[h.divID].SelectedBy != "Shunin Tanaka" {
		t.Fatalf("spirit award not recorded: %+v", st.SpiritAwards[h.divID])
	}

	// Main clears both
	h.emit(h.mainID, "M", AnnouncementPublished, AnnouncementPayload{
		ID: annID, Active: false,
	}, 0)
	h.emit(h.mainID, "M", SpiritAwardRecorded, SpiritAwardPayload{
		DivisionID: h.divID, CompetitorID: "",
	}, 0)
	st = h.state()
	if st.Announcements[annID].Active {
		t.Fatalf("announcement should be inactive after clear")
	}
	if _, exists := st.SpiritAwards[h.divID]; exists {
		t.Fatalf("spirit award should be removed after clear")
	}
}

func TestDelayedAckCannotDefeatForcedTransfer(t *testing.T) {
	h := newTransferHarness(t)
	devC, pubC, _ := mustTestKey(t)
	courtC := EntityID("10000000-0000-4000-8000-000000000012")
	h.log.Trust(devC, pubC)
	h.keys[devC] = pubC
	h.emit(h.mainID, "M", DeviceEnrolled, DeviceEnrollmentPayload{
		DeviceID: devC, PublicKey: pubC, Name: "Court C Laptop", Role: RoleCourt,
	}, 0)
	h.emit(h.mainID, "M", CourtDefined, Court{ID: courtC, Name: "Court C", DeviceID: devC}, 0)

	st0 := h.state()
	assignA := st0.Courts[h.courtA].AssignmentEvent

	// Request moving match1 from Court A -> Court C.
	trToC := EntityID("20000000-0000-4000-8000-000000000055")
	reqToC := h.emit(h.mainID, "M", OwnershipTransferRequested, OwnershipTransferRequest{
		TransferID:  trToC,
		MatchIDs:    []EntityID{h.match1},
		FromCourtID: h.courtA,
		ToCourtID:   courtC,
	}, 1700000005000)

	// Court A was offline at seq 0 (ThroughSeq=0). With a slow clock (earlier HLC than Main's Force!),
	// offline Court A emits OwnershipTransferAcked moving match1 to Court C at seq 1!
	offlineA := NewAuthor(h.devA, h.keyA, 0, NewClock(HLC{Wall: 1700000006000}))
	delayedAck, err := offlineA.New(OwnershipTransferAcked, OwnershipTransferAck{
		TransferID:       trToC,
		RequestEvent:     reqToC.ID,
		FromCourtID:      h.courtA,
		ToCourtID:        courtC,
		AcceptedMatchIDs: []EntityID{h.match1},
		Assignment:       assignA,
	}, "A", nil, 1700000007000)
	if err != nil {
		t.Fatal(err)
	}

	// Main forces match1 from Court A -> Court B (with ThroughSeq=0, later HLC 1700000010000),
	// AND test a linked forced move on the SAME transfer (trToC) when Court A emits a delayed ack!
	forceToB := h.sign(h.mainID, "M", OwnershipForced, OwnershipForce{
		TransferID:   trToC,
		MatchIDs:     []EntityID{h.match1},
		FromCourtID:  h.courtA,
		ToCourtID:    courtC,
		SourceDevice: h.devA,
		ThroughSeq:   0,
		Note:         "Court A offline; force pending transfer",
	}, 1700000010000)
	_ = forceToB

	// First verify unlinked competing destination (Court A -> Court B) beats delayed ack to Court C:
	forceCompeting := h.sign(h.mainID, "M", OwnershipForced, OwnershipForce{
		MatchIDs:     []EntityID{h.match1},
		FromCourtID:  h.courtA,
		ToCourtID:    h.courtB,
		SourceDevice: h.devA,
		ThroughSeq:   0,
		Note:         "Court A offline; reroute to Court B",
	}, 1700000010000)

	base := h.log.Ordered()
	orders := [][]Event{
		{forceCompeting, delayedAck},
		{delayedAck, forceCompeting},
	}
	var baseline TournamentState
	for i, tail := range orders {
		l := NewLog(h.keys)
		for _, e := range base {
			_, _ = l.Add(e)
		}
		for _, e := range tail {
			_, _ = l.Add(e)
		}
		st := FoldTournament(l, h.mainID)
		if st.Matches[h.match1].CourtID != h.courtB || st.Matches[h.match1].OwnerGeneration != forceCompeting.ID {
			t.Fatalf("order %d: delayed ack beat force! court=%s gen=%v want %s / %v", i, st.Matches[h.match1].CourtID, st.Matches[h.match1].OwnerGeneration, h.courtB, forceCompeting.ID)
		}
		if len(st.ReviewInbox) == 0 {
			t.Fatalf("order %d: expected superseded ack in ReviewInbox", i)
		}
		if i == 0 {
			baseline = st
		} else if !reflect.DeepEqual(st, baseline) {
			t.Fatalf("order %d diverged from baseline", i)
		}
	}

	// Second verify LINKED force (TransferID=trToC) beats delayed ack on the same trToC in both orders!
	linkedOrders := [][]Event{
		{forceToB, delayedAck},
		{delayedAck, forceToB},
	}
	for i, tail := range linkedOrders {
		l := NewLog(h.keys)
		for _, e := range base {
			_, _ = l.Add(e)
		}
		for _, e := range tail {
			_, _ = l.Add(e)
		}
		st := FoldTournament(l, h.mainID)
		if st.Matches[h.match1].CourtID != courtC || st.Matches[h.match1].OwnerGeneration != forceToB.ID {
			t.Fatalf("linked order %d: delayed ack defeated linked force! court=%s gen=%v want %s / %v", i, st.Matches[h.match1].CourtID, st.Matches[h.match1].OwnerGeneration, courtC, forceToB.ID)
		}
		if tr := st.PendingTransfers[trToC]; !tr.Closed || tr.ResolutionKind != "forced" {
			t.Fatalf("linked order %d: transfer must close as forced, got %+v", i, tr)
		}
	}

	// Third verify malformed non-empty TransferID is rejected!
	malformed := h.sign(h.mainID, "M", OwnershipForced, OwnershipForce{
		TransferID:   EntityID("not-a-uuid"),
		MatchIDs:     []EntityID{h.match1},
		FromCourtID:  h.courtA,
		ToCourtID:    h.courtB,
		SourceDevice: h.devA,
		ThroughSeq:   0,
	}, 1700000010500)
	lMal := NewLog(h.keys)
	for _, e := range base {
		_, _ = lMal.Add(e)
	}
	_, _ = lMal.Add(malformed)
	stMal := FoldTournament(lMal, h.mainID)
	if stMal.Matches[h.match1].CourtID != h.courtA {
		t.Fatalf("malformed non-empty TransferID must be rejected, got court=%s", stMal.Matches[h.match1].CourtID)
	}
}

func TestRejectedForceInstallsNoCutoffAndOccupiedDestBlocked(t *testing.T) {
	h := newTransferHarness(t)
	st0 := h.state()
	assignA := st0.Courts[h.courtA].AssignmentEvent
	assignB := st0.Courts[h.courtB].AssignmentEvent

	// Invalid force referencing an unknown TransferID MUST fail AND leave ZERO cutoff on Court A!
	bogusTransfer := EntityID("99999999-9999-4999-8999-999999999999")
	h.emit(h.mainID, "M", OwnershipForced, OwnershipForce{
		TransferID:   bogusTransfer,
		MatchIDs:     []EntityID{h.match1},
		FromCourtID:  h.courtA,
		ToCourtID:    h.courtB,
		SourceDevice: h.devA,
		ThroughSeq:   0,
	}, 1700000005000)

	// Court A must STILL be able to start match1 cleanly (no phantom cutoff from rejected force)!
	h.emit(h.devA, "A", MatchStarted, map[string]any{
		"match_id":   h.match1,
		"red_id":     h.redID,
		"white_id":   h.whiteID,
		"assignment": assignA,
	}, 1700000006000)
	st1 := h.state()
	if !st1.Matches[h.match1].Started || st1.Matches[h.match1].CourtID != h.courtA {
		t.Fatalf("rejected force must not install a cutoff or move match1: %+v", st1.Matches[h.match1])
	}

	// Move match2 to Court B and start it on Court B so Court B is now occupied by a live bout.
	tr2 := EntityID("20000000-0000-4000-8000-000000000088")
	req2 := h.emit(h.mainID, "M", OwnershipTransferRequested, OwnershipTransferRequest{
		TransferID: tr2, MatchIDs: []EntityID{h.match2}, FromCourtID: h.courtA, ToCourtID: h.courtB,
	}, 1700000007000)
	ack2 := h.emit(h.devA, "A", OwnershipTransferAcked, OwnershipTransferAck{
		TransferID: tr2, RequestEvent: req2.ID, FromCourtID: h.courtA, ToCourtID: h.courtB,
		AcceptedMatchIDs: []EntityID{h.match2}, Assignment: assignA,
	}, 1700000007500)
	h.emit(h.devB, "B", MatchStarted, map[string]any{
		"match_id": h.match2, "red_id": h.whiteID, "white_id": h.redID,
		"assignment": assignB, "owner_generation": ack2.ID,
	}, 1700000008000)

	// Attempting to force live started match1 onto ALREADY-OCCUPIED Court B MUST be rejected!
	h.emit(h.mainID, "M", OwnershipForced, OwnershipForce{
		MatchIDs: []EntityID{h.match1}, FromCourtID: h.courtA, ToCourtID: h.courtB,
		SourceDevice: h.devA, ThroughSeq: 2,
	}, 1700000009000)
	st2 := h.state()
	if st2.Matches[h.match1].CourtID != h.courtA {
		t.Fatalf("forced live takeover onto occupied Court B must be rejected; got court=%s", st2.Matches[h.match1].CourtID)
	}

	// Now Court B finishes match2, Court A records a seen point (seq 3), and Main
	// retries OwnershipForced with ThroughSeq=3 while Court A also produces an
	// unseen earlier-HLC offline MatchEnded at seq 4! The valid retry (ThroughSeq=3)
	// MUST keep its cutoff (not be discarded by the earlier rejected ThroughSeq=2 force)!
	h.emit(h.devB, "B", MatchEnded, map[string]any{
		"match_id": h.match2, "red_id": h.whiteID, "white_id": h.redID,
		"assignment": assignB, "owner_generation": ack2.ID,
		"outcome": RecordedOutcome{Kind: OutcomePoints, Winner: h.whiteID},
		"score":   &BoutScore{RedIppon: 2},
	}, 1700000010000)
	pt := h.emit(h.devA, "A", PointAwarded, map[string]any{
		"match_id": h.match1, "competitor_id": h.redID, "target": "men",
		"red_id": h.redID, "white_id": h.whiteID, "assignment": assignA,
	}, 1700000011000)
	offlineEnd := h.sign(h.devA, "A", MatchEnded, map[string]any{
		"match_id": h.match1, "red_id": h.redID, "white_id": h.whiteID,
		"assignment": assignA,
		"outcome":    RecordedOutcome{Kind: OutcomePoints, Winner: h.redID},
		"score":      &BoutScore{RedIppon: 2},
	}, 1700000012000)
	h.emit(h.mainID, "M", OwnershipForced, OwnershipForce{
		MatchIDs: []EntityID{h.match1}, FromCourtID: h.courtA, ToCourtID: h.courtB,
		SourceDevice: h.devA, ThroughSeq: pt.ID.Seq,
	}, 1700000013000)
	if _, err := h.log.Add(offlineEnd); err != nil {
		t.Fatal(err)
	}
	st3 := h.state()
	if st3.Matches[h.match1].CourtID != h.courtB {
		t.Fatalf("valid retry force (ThroughSeq=%d) was defeated by earlier-HLC offline result: court=%s result=%+v diag=%v", pt.ID.Seq, st3.Matches[h.match1].CourtID, st3.Matches[h.match1].Result, st3.Diagnostics)
	}
}
