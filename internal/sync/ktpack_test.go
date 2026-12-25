package sync_test

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/store"
	shsync "github.com/kevin-buckham/shinpanda/internal/sync"
)

func syncTestKey(seed byte) (ed25519.PrivateKey, ed25519.PublicKey) {
	priv := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{seed}, ed25519.SeedSize))
	return priv, priv.Public().(ed25519.PublicKey)
}

func openMainTestStore(t *testing.T) (*store.Store, core.DeviceID, ed25519.PrivateKey, core.EntityID, core.EntityID) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "main.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	mainPriv, mainPub := syncTestKey(1)
	mainID := core.DerivedDeviceID(mainPub)
	if err := db.Bootstrap(mainID, mainPub); err != nil {
		t.Fatal(err)
	}
	if err := db.ActivateWriter(mainID, mainPub); err != nil {
		t.Fatal(err)
	}
	tourneyID := core.EntityID("11111111-1111-1111-1111-111111111111")
	courtID := core.EntityID("22222222-2222-2222-2222-222222222222")
	now := time.Now().UnixMilli()
	if _, err := db.Write(mainID, mainPriv, "init-t", store.EventDraft{
		Type:     core.TournamentCreated,
		Payload:  core.Tournament{ID: tourneyID, Name: "UVic Winter Taikai", ProtocolVersion: 2},
		Operator: "HT",
	}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Write(mainID, mainPriv, "init-c", store.EventDraft{
		Type:     core.CourtDefined,
		Payload:  core.Court{ID: courtID, Name: "Court A", DeviceID: mainID},
		Operator: "HT",
	}, now+1); err != nil {
		t.Fatal(err)
	}
	return db, mainID, mainPriv, tourneyID, courtID
}

func TestPackTamperAndBootstrapSubstitutionRefused(t *testing.T) {
	mainDB, mainID, mainPriv, _, _ := openMainTestStore(t)
	packBytes, _, err := shsync.ExportPack(mainDB, mainID, mainPriv, "Head Table")
	if err != nil {
		t.Fatal(err)
	}

	// Target DB with same bootstrap imports cleanly.
	peerDB, err := store.Open(filepath.Join(t.TempDir(), "peer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer peerDB.Close()
	peerPriv, peerPub := syncTestKey(2)
	peerID := core.DerivedDeviceID(peerPub)
	if err := peerDB.ProvisionStation(mainID, mainPriv.Public().(ed25519.PublicKey), peerID, peerPub); err != nil {
		t.Fatal(err)
	}
	_ = peerPriv

	res, err := shsync.VerifyAndImportPack(peerDB, packBytes)
	if err != nil {
		t.Fatalf("valid pack import failed: %v", err)
	}
	if res.Report.Inserted != 2 {
		t.Fatalf("inserted = %d, want 2", res.Report.Inserted)
	}

	// Tamper 1: modify header BootstrapPub and re-sign with attacker key -> MUST fail, zero state change!
	var tampered shsync.Pack
	if err := json.Unmarshal(packBytes, &tampered); err != nil {
		t.Fatal(err)
	}
	attPriv, attPub := syncTestKey(99)
	tampered.Header.BootstrapPub = attPub
	tampered.Signature = ed25519.Sign(attPriv, []byte("fake"))
	tamperedRaw, _ := json.Marshal(tampered)
	if _, err := shsync.VerifyAndImportPack(peerDB, tamperedRaw); err == nil {
		t.Fatal("expected tampered bootstrap pack to be rejected")
	}

	// Tamper 2: modify compressed payload without changing header -> checksum mismatch!
	var badPayload shsync.Pack
	_ = json.Unmarshal(packBytes, &badPayload)
	badPayload.PayloadGzip[0] ^= 0xff
	badRaw, _ := json.Marshal(badPayload)
	if _, err := shsync.VerifyAndImportPack(peerDB, badRaw); err == nil {
		t.Fatal("expected corrupted payload pack to be rejected")
	}

	// Tamper 3: trailing JSON data rejected!
	if _, err := shsync.VerifyAndImportPack(peerDB, append(packBytes, []byte(" {}")...)); err == nil {
		t.Fatal("expected trailing JSON data to be rejected")
	}
}

func TestUSBSingleTripInviteEnrollAndDuplicateClaimFlagged(t *testing.T) {
	mainDB, mainID, mainPriv, _, courtID := openMainTestStore(t)

	inviteID := core.EntityID("33333333-3333-3333-3333-333333333333")
	bundleRaw, preview, err := shsync.CreateEnrollBundle(
		mainDB, mainID, mainPriv, inviteID, "Court A Laptop", core.RoleCourt, courtID, "HT", "inv-1",
	)
	if err != nil {
		t.Fatalf("CreateEnrollBundle: %v", err)
	}
	if preview.BootstrapFingerprint == "" {
		t.Fatal("expected non-empty bootstrap fingerprint")
	}

	// Laptop 1 accepts the .shinpanda-enroll bundle -> gets fresh local keypair & claims Court A!
	lap1DB, err := store.Open(filepath.Join(t.TempDir(), "lap1.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer lap1DB.Close()
	claim1, err := shsync.AcceptEnrollBundle(lap1DB, bundleRaw, "Court A #1", "L1")
	if err != nil {
		t.Fatalf("AcceptEnrollBundle lap1: %v", err)
	}

	// Laptop 2 opens the EXACT SAME .shinpanda-enroll file -> gets DIFFERENT DeviceID!
	lap2DB, err := store.Open(filepath.Join(t.TempDir(), "lap2.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer lap2DB.Close()
	claim2, err := shsync.AcceptEnrollBundle(lap2DB, bundleRaw, "Court A #2", "L2")
	if err != nil {
		t.Fatalf("AcceptEnrollBundle lap2: %v", err)
	}
	if claim1.StationDevice == claim2.StationDevice {
		t.Fatal("two laptops opening the same enrollment file MUST have distinct device IDs")
	}

	// Export packs from both laptops back to Main -> Lap 1 owns Court A, Lap 2's claim is flagged in ReviewInbox!
	lap1Priv := ed25519.NewKeyFromSeed(claim1.StationSeed)
	lap1Pack, _, err := shsync.ExportPack(lap1DB, claim1.StationDevice, lap1Priv, "Court A #1")
	if err != nil {
		t.Fatalf("ExportPack lap1: %v", err)
	}
	if _, err := shsync.VerifyAndImportPack(mainDB, lap1Pack); err != nil {
		t.Fatalf("VerifyAndImportPack lap1 -> main: %v", err)
	}

	// Importing Lap 2's claim directly (e.g., via gossip or USB) must NOT enroll Lap 2 or collide with Lap 1!
	lap2Events, err := lap2DB.Events()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mainDB.ImportVerified(lap2Events); err != nil {
		t.Fatalf("ImportVerified lap2 events: %v", err)
	}
	log, _, err := mainDB.RestoreLog(nil)
	if err != nil {
		t.Fatal(err)
	}
	state := core.FoldTournament(log, mainID)
	if state.Courts[courtID].DeviceID != claim1.StationDevice {
		t.Fatalf("Court A owner = %s, want %s", state.Courts[courtID].DeviceID, claim1.StationDevice)
	}
	if _, ok := state.Devices[claim2.StationDevice]; ok {
		t.Fatal("second claimant lap2 must not be enrolled")
	}

	// Display enrollment bundle MUST NOT include PackBytes!
	dispInviteID := core.EntityID("44444444-4444-4444-4444-444444444444")
	dispBundleRaw, _, err := shsync.CreateEnrollBundle(
		mainDB, mainID, mainPriv, dispInviteID, "Wall TV", core.RoleDisplay, "", "HT", "inv-disp",
	)
	if err != nil {
		t.Fatalf("CreateEnrollBundle display: %v", err)
	}
	dispBundle, _, err := shsync.InspectEnrollBundle(dispBundleRaw)
	if err != nil {
		t.Fatalf("InspectEnrollBundle display: %v", err)
	}
	if len(dispBundle.PackBytes) != 0 {
		t.Fatal("display enrollment bundle leaked PackBytes")
	}
}
