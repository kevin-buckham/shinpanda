package store_test

import (
	"bytes"
	"crypto/ed25519"
	"math"
	"path/filepath"
	"testing"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/store"
)

func importKey(seed byte) (ed25519.PrivateKey, ed25519.PublicKey) {
	priv := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{seed}, ed25519.SeedSize))
	return priv, priv.Public().(ed25519.PublicKey)
}

func TestImportVerifiedQuarantineDoesNotPoisonRealEventAndSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "import.db")
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	mainPriv, mainPub := importKey(1)
	courtPriv, courtPub := importKey(2)
	attackerPriv, _ := importKey(3)
	mainID := core.DerivedDeviceID(mainPub)
	courtID := core.DerivedDeviceID(courtPub)

	if err := db.Bootstrap(mainID, mainPub); err != nil {
		t.Fatal(err)
	}
	mainAuthor := core.NewAuthor(mainID, mainPriv, 0, core.NewClock(core.HLC{}))
	tourneyID := core.EntityID("11111111-1111-1111-1111-111111111111")
	created, _ := mainAuthor.New(core.TournamentCreated, core.Tournament{
		ID: tourneyID, Name: "Quarantine Test", ProtocolVersion: 2,
	}, "HT", nil, 1000)
	if _, err := db.ImportVerified([]core.Event{created}); err != nil {
		t.Fatal(err)
	}

	// Attacker sends forged (courtID, 1) with an extreme HLC BEFORE courtID is enrolled!
	forged := core.Sign(core.Event{
		ID:       core.EventID{Device: courtID, Seq: 1},
		HLC:      core.HLC{Wall: 5000000},
		WallTime: 5000000,
		Type:     core.Note,
		Payload:  []byte(`"forged"`),
	}, attackerPriv)
	maxHLCAttack := core.Sign(core.Event{
		ID:       core.EventID{Device: courtID, Seq: 2},
		HLC:      core.HLC{Wall: math.MaxInt64},
		WallTime: 1000,
		Type:     core.Note,
		Payload:  []byte(`"maxhlc"`),
	}, attackerPriv)

	rep1, err := db.ImportVerified([]core.Event{forged, maxHLCAttack})
	if err != nil {
		t.Fatal(err)
	}
	if rep1.Quarantined != 1 || rep1.Rejected != 1 {
		t.Fatalf("rep1 = %+v, want 1 quarantined + 1 rejected max-HLC", rep1)
	}
	// MaxHLC MUST NOT be polluted by quarantined events!
	if maxHLC, err := db.MaxHLC(); err != nil || maxHLC.Wall != 1000 {
		t.Fatalf("MaxHLC = %+v (err=%v), want wall=1000", maxHLC, err)
	}

	// Now real (courtID, 1) arrives BEFORE enrollment too (both live in content-addressed quarantine!).
	courtAuthor := core.NewAuthor(courtID, courtPriv, 0, core.NewClock(core.HLC{Wall: 1005}))
	realEvt, _ := courtAuthor.New(core.Note, "real court note", "CB", nil, 1010)
	rep2, err := db.ImportVerified([]core.Event{realEvt})
	if err != nil {
		t.Fatal(err)
	}
	if rep2.Quarantined != 1 {
		t.Fatalf("rep2 = %+v, want 1 quarantined", rep2)
	}

	// Now Main's DeviceEnrolled arrives -> fixed-point replay MUST enroll courtID,
	// discard forged (courtID, 1), and promote real (courtID, 1)!
	enrollEvt, _ := mainAuthor.New(core.DeviceEnrolled, core.DeviceEnrollmentPayload{
		DeviceID: courtID, PublicKey: courtPub, Name: "Court B", Role: core.RoleCourt,
	}, "HT", nil, 1002)
	rep3, err := db.ImportVerified([]core.Event{enrollEvt})
	if err != nil {
		t.Fatal(err)
	}
	if rep3.Released != 1 || rep3.Rejected != 1 || len(rep3.EnrolledDevices) != 1 || rep3.EnrolledDevices[0] != courtID {
		t.Fatalf("rep3 = %+v, want 1 released, 1 rejected forged, 1 enrolled", rep3)
	}

	// Close & reopen SQLite -> real event MUST survive cleanly!
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = store.OpenExisting(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	log, diags, err := db.RestoreLog(nil)
	if err != nil || len(diags) != 0 {
		t.Fatalf("RestoreLog: diags=%v, err=%v", diags, err)
	}
	if log.Len() != 3 {
		t.Fatalf("restored log len = %d, want 3 (created, enrolled, realEvt)", log.Len())
	}
	if q, err := db.QuarantinedEvents(); err != nil || len(q) != 0 {
		t.Fatalf("remaining quarantine = %d (err=%v), want 0", len(q), err)
	}
}

func TestProvisionStationAndForkIsolation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "station.db")
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	mainPriv, mainPub := importKey(10)
	stationPriv, stationPub := importKey(11)
	mainID := core.DerivedDeviceID(mainPub)
	stationID := core.DerivedDeviceID(stationPub)

	if err := db.ProvisionStation(mainID, mainPub, stationID, stationPub); err != nil {
		t.Fatalf("ProvisionStation: %v", err)
	}
	if active, err := db.ActiveWriter(); err != nil || active != stationID {
		t.Fatalf("ActiveWriter = %q, %v; want %q", active, err, stationID)
	}

	// Import Main's tournament creation + enrollment + conflicting event in one batch.
	mainAuthor := core.NewAuthor(mainID, mainPriv, 0, core.NewClock(core.HLC{}))
	created, _ := mainAuthor.New(core.TournamentCreated, core.Tournament{
		ID: core.EntityID("11111111-1111-1111-1111-111111111111"), Name: "Station Test", ProtocolVersion: 2,
	}, "HT", nil, 1000)
	enrollEvt, _ := mainAuthor.New(core.DeviceEnrolled, core.DeviceEnrollmentPayload{
		DeviceID: stationID, PublicKey: stationPub, Name: "Court C", Role: core.RoleCourt,
	}, "HT", nil, 1001)
	if _, err := db.ImportVerified([]core.Event{created, enrollEvt}); err != nil {
		t.Fatal(err)
	}

	// Station can now write immediately using Store.Write!
	if _, err := db.Write(stationID, stationPriv, "req-1", store.EventDraft{
		Type: core.Note, Payload: "ready", Operator: "CC",
	}, 1005); err != nil {
		t.Fatalf("station Write after ProvisionStation failed: %v", err)
	}

	// Import a forked event (same device/seq as created, different content),
	// a subsequent event from that SAME forked device (MUST be isolated!),
	// AND a valid event from a non-forked device (MUST still commit!).
	otherPriv, otherPub := importKey(12)
	otherID := core.DerivedDeviceID(otherPub)
	if err := db.Enroll(otherID, otherPub); err != nil {
		t.Fatal(err)
	}
	otherAuthor := core.NewAuthor(otherID, otherPriv, 0, core.NewClock(core.HLC{Wall: 1005}))
	validOther, _ := otherAuthor.New(core.Note, "non-forked device commits", "OT", nil, 1012)

	forkedCreated := core.Sign(core.Event{
		ID: created.ID, HLC: core.HLC{Wall: 1000}, WallTime: 1000, Type: core.Note, Payload: []byte(`"forked"`),
	}, mainPriv)
	subsequentFromForkedMain, _ := mainAuthor.New(core.Note, "must be isolated", "HT", nil, 1010)
	rep, err := db.ImportVerified([]core.Event{forkedCreated, subsequentFromForkedMain, validOther})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Inserted != 1 || rep.Rejected != 1 || len(rep.Forks) != 1 {
		t.Fatalf("rep = %+v, want 1 inserted (non-forked), 1 rejected (isolated forked branch), 1 fork", rep)
	}
	forks, err := db.Forks()
	if err != nil || len(forks) != 1 {
		t.Fatalf("db.Forks() = %+v, %v; want 1", forks, err)
	}
}
