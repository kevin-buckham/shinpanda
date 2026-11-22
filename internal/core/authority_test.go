package core

import (
	"crypto/ed25519"
	"testing"
)

func TestMainRecoveryAndCourtReplacement(t *testing.T) {
	keys := KeyRing{}
	authors := map[DeviceID]*Author{}
	priv := map[DeviceID]ed25519.PrivateKey{}
	for i, dev := range []DeviceID{"original", "spare", "fresh", "court"} {
		key, pub := logTestKey(byte(i + 1))
		keys[dev] = pub
		priv[dev] = key
		authors[dev] = NewAuthor(dev, key, 0, NewClock(HLC{}))
	}
	log := NewLog(keys)
	add := func(dev DeviceID, typ EventType, p any) EventID {
		t.Helper()
		e, err := authors[dev].New(typ, p, "", nil, int64(log.Len()+1))
		if err != nil {
			t.Fatal(err)
		}
		requireLogAdd(t, log, e, Added)
		return e.ID
	}
	id := EntityID("00000000-0000-4000-8000-000000000001")
	court := EntityID("00000000-0000-4000-8000-000000000002")
	genesis := add("original", TournamentCreated, Tournament{ID: id, Name: "Practice"})
	add("original", CourtDefined, Court{ID: court, Name: "A", DeviceID: "original"})
	grant := add("original", BackupMainDesignated, BackupDesignation{Previous: genesis, Backup: "spare"})
	handoff := MainHandoff{Previous: grant, Successor: "fresh", AuthorizedBy: "spare"}
	if err := handoff.Authorize(id, keys["fresh"], priv["spare"]); err != nil {
		t.Fatal(err)
	}
	forged := handoff
	forged.Proof = nil
	add("fresh", MainChanged, forged)
	add("fresh", MainChanged, handoff)
	add("original", CourtDeviceChanged, CourtReassignment{CourtID: court, Previous: "original", Device: "court"})
	add("fresh", CourtDeviceChanged, CourtReassignment{CourtID: court, Previous: "original", Device: "court"})
	add("fresh", MainChanged, handoff)
	s := FoldTournament(log, "original")
	if s.Tournament.ID != id || s.Authority.Main != "fresh" || s.Courts[court].DeviceID != "court" || len(s.Diagnostics) != 3 {
		t.Fatalf("recovered state: %+v", s)
	}
}

func TestAttributedEventsKeepInitialsAndBindMetadata(t *testing.T) {
	key, pub := logTestKey(1)
	a := NewAuthor("desk", key, 0, NewClock(HLC{}))
	meta := &Attribution{Actor: PersonReference{UserID: "club-user-7", DisplayName: "Rei", Issuer: "https://accounts.google.com", Subject: "example-42"}, Approvals: []ApprovalReference{{Person: PersonReference{UserID: "supervisor"}, Method: "webauthn", EvidenceRef: "receipt-17"}}}
	e, err := a.NewAttributed(Note, "paper checked", "RB", nil, 12, meta)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(e, pub); err != nil || e.Operator != "RB" {
		t.Fatalf("signature %v, operator %s", err, e.Operator)
	}
	log := NewLog(KeyRing{"desk": pub})
	requireLogAdd(t, log, e, Added)
	meta.Actor.UserID = "changed"
	e.Attribution.Approvals[0].EvidenceRef = "changed"
	if Verify(e, pub) == nil {
		t.Fatal("changed receipt verified")
	}
	saved := log.Ordered()[0]
	if saved.Attribution.Actor.UserID != "club-user-7" || saved.Attribution.Approvals[0].EvidenceRef != "receipt-17" {
		t.Fatalf("lost attribution %+v", saved)
	}
	saved.Attribution.Actor.Subject = "other"
	if Verify(log.Ordered()[0], pub) != nil {
		t.Fatal("reader mutated accepted event")
	}
}

func TestReplayDeduplicatesAppliedRequests(t *testing.T) {
	key, pub := logTestKey(1)
	other, otherPub := logTestKey(2)
	log := NewLog(KeyRing{"main": pub, "court": otherPub})
	a := NewAuthor("main", key, 0, NewClock(HLC{}))
	b := NewAuthor("court", other, 0, NewClock(HLC{}))
	p := Tournament{ID: "00000000-0000-4000-8000-000000000001", Name: "Practice"}
	first, err := b.New(TournamentCreated, p, "", nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	r := RequestReceipt{ID: "create", Digest: [32]byte{42}}
	first.Request = &r
	requireLogAdd(t, log, Sign(first, other), Added)
	var applied EventID
	for i := range 3 {
		e, err := a.New(TournamentCreated, p, "", nil, int64(i+2))
		if err != nil {
			t.Fatal(err)
		}
		e.Request = &RequestReceipt{ID: r.ID, Digest: r.Digest}
		if i == 0 {
			applied = e.ID
		}
		if i == 2 {
			e.Request.Digest[0]++
		}
		requireLogAdd(t, log, Sign(e, key), Added)
	}
	got, ok := AppliedRequest(log, "main", r.ID)
	if !ok || got.ID != applied {
		t.Fatal("unauthorized or duplicate request displaced the applied creation")
	}
	state := FoldTournament(log, "main")
	if state.Tournament.ID != p.ID || len(state.Diagnostics) != 2 {
		t.Fatalf("request diagnostics %+v", state.Diagnostics)
	}
}

func TestMainCannotTransferToUnenrolledWriter(t *testing.T) {
	key, pub := logTestKey(1)
	log := NewLog(KeyRing{"desk": pub})
	a := NewAuthor("desk", key, 0, NewClock(HLC{}))
	e, err := a.New(TournamentCreated, Tournament{ID: "00000000-0000-4000-8000-000000000001", Name: "Practice"}, "", nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	requireLogAdd(t, log, e, Added)
	proposed, err := a.New(MainChanged, MainHandoff{Previous: e.ID, Successor: "typo"}, "", nil, 2)
	if err != nil {
		t.Fatal(err)
	}
	if err := AdmitTournamentEvent(log, "desk", proposed); err == nil {
		t.Fatal("accepted unenrolled successor")
	}
}
