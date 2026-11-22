package store

import (
	"bytes"
	"crypto/ed25519"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/kevin-buckham/shinpanda/internal/core"
)

func keyFor(n byte) (ed25519.PublicKey, ed25519.PrivateKey) {
	priv := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{n}, ed25519.SeedSize))
	return priv.Public().(ed25519.PublicKey), priv
}

func TestWriterConcurrentRetryAndRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "live.db")
	s := openStoreAt(t, path)
	pub, priv := keyFor(1)
	if err := s.Bootstrap("main", pub); err != nil {
		t.Fatal(err)
	}
	if err := s.ActivateWriter("main", pub); err != nil {
		t.Fatal(err)
	}
	draft := tournamentDraft()
	other := openStoreAt(t, path)
	var wg sync.WaitGroup
	for _, db := range []*Store{s, other, s, other} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e, err := db.Write("main", priv, "ticket", draft, 1)
			if err != nil || e.ID.Seq != 1 {
				t.Errorf("write %v, %v", e.ID, err)
			}
		}()
	}
	wg.Wait()
	if t.Failed() {
		t.FailNow()
	}
	if err := other.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openStoreAt(t, path)
	replayed, err := s.Write("main", priv, "ticket", draft, 999)
	if err != nil || replayed.ID.Seq != 1 || replayed.WallTime != 1 {
		t.Fatalf("restarted retry %v %v", replayed, err)
	}
	changed := draft
	changed.Operator = "CD"
	if _, err := s.Write("main", priv, "ticket", changed, 2); !errors.Is(err, ErrRequestConflict) {
		t.Fatalf("changed retry: %v", err)
	}
	copyPath := filepath.Join(t.TempDir(), "spare.db")
	if err := s.Backup(copyPath); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Write("main", priv, "after-backup", EventDraft{Type: core.Note, Payload: "original live writer"}, 2); err != nil {
		t.Fatal(err)
	}
	snapshot, err := os.ReadFile(copyPath) // #nosec G304 -- Snapshot created inside this test’s private temporary directory.
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(snapshot, priv.Seed()) {
		t.Fatal("backup contains private signing material")
	}
	spare := openStoreAt(t, copyPath)
	main, keys, err := spare.PublicTrust()
	if err != nil || main != "main" || !bytes.Equal(keys["main"], pub) {
		t.Fatalf("public trust %q %v %v", main, keys, err)
	}
	log, diagnostics, err := spare.RestoreLog(nil)
	if err != nil || len(diagnostics) != 0 || log.Len() != 1 {
		t.Fatalf("backup replay diagnostics=%v err=%v", diagnostics, err)
	}
	if err := spare.ActivateWriter("renamed-old-writer", pub); err == nil {
		t.Fatal("reused old public key under a new identity")
	}
	if err := spare.ActivateWriter("main", pub); err == nil {
		t.Fatal("activated old writer on spare")
	}
	if _, err := spare.Write("main", priv, "fork", draft, 3); err == nil {
		t.Fatal("resumed old writer on spare")
	}
	newPub, newPriv := keyFor(2)
	if err := spare.ActivateWriter("replacement", newPub); err != nil {
		t.Fatal(err)
	}
	e, err := spare.Write("replacement", newPriv, "ticket", draft, 3)
	if err != nil || e.ID.Device != "main" {
		t.Fatalf("recovery retry %v %v", e.ID, err)
	}
	if _, err := spare.Write("replacement", newPriv, "unauthorized", EventDraft{Type: core.CourtDefined, Payload: core.Court{ID: "00000000-0000-4000-8000-000000000003", Name: "Court A", DeviceID: "replacement"}}, 3); err == nil {
		t.Fatal("acknowledged unauthorized local court definition")
	}
	e, err = spare.Write("replacement", newPriv, "new-ticket", EventDraft{Type: core.Note, Payload: "paper note"}, 3)
	if err != nil || e.ID.Device != "replacement" || e.ID.Seq != 1 {
		t.Fatalf("fresh writer %v %v", e.ID, err)
	}
}

func TestWriteFailureLeavesSequenceClockAndRequestAvailable(t *testing.T) {
	s := openTestStore(t)
	pub, key := keyFor(3)
	if err := s.Bootstrap("main", pub); err != nil {
		t.Fatal(err)
	}
	if err := s.ActivateWriter("main", pub); err != nil {
		t.Fatal(err)
	}
	draft := tournamentDraft()
	if _, err := s.db.Exec("CREATE TRIGGER fail_receipt BEFORE INSERT ON requests BEGIN SELECT RAISE(ABORT,'simulated failure'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Write("main", key, "note", draft, 100); err == nil {
		t.Fatal("acknowledged interrupted write")
	}
	requireEvents(t, s)
	if _, err := s.db.Exec("DROP TRIGGER fail_receipt"); err != nil {
		t.Fatal(err)
	}
	event, err := s.Write("main", key, "note", draft, 5)
	if err != nil || event.ID.Seq != 1 || event.HLC.Wall != 5 {
		t.Fatalf("retry %v %v", event, err)
	}
}

func TestMigrateVersionOneLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	uri, err := databaseURI(path)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(schemaV1); err != nil {
		t.Fatal(err)
	}
	pub, private := keyFor(5)
	author := core.NewAuthor("old", private, 0, core.NewClock(core.HLC{}))
	old, err := author.New(core.Note, "note", "AB", nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO events(device,seq,hlc_wall,hlc_logical,wall_time,operator,type,payload,sig) VALUES(?,?,?,?,?,?,?,?,?)", old.ID.Device, old.ID.Seq, old.HLC.Wall, old.HLC.Logical, old.WallTime, old.Operator, old.Type, []byte(old.Payload), old.Sig); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	migrated := openStoreAt(t, path)
	requireEvents(t, migrated, old)
	if err := migrated.Bootstrap("old", pub); err != nil {
		t.Fatal(err)
	}
	if err := migrated.ActivateWriter("old", pub); err == nil {
		t.Fatal("resumed legacy identity with unknown high-water mark")
	}
	log, diagnostics, err := migrated.RestoreLog(nil)
	if err != nil || len(diagnostics) != 0 || log.Len() != 1 {
		t.Fatalf("legacy diagnostics=%v err=%v", diagnostics, err)
	}
}

// A designated backup holds its private key offline. Its detached authorization
// lets a newly provisioned writer take over without continuing either sequence.
func TestRecoveryPromotesFreshWriterFromPublicSnapshot(t *testing.T) {
	live := openTestStore(t)
	mainPub, mainPriv := keyFor(11)
	backupPub, backupPriv := keyFor(12)
	freshPub, freshPriv := keyFor(13)
	if err := live.Bootstrap("desk", mainPub); err != nil {
		t.Fatal(err)
	}
	if err := live.ActivateWriter("desk", mainPub); err != nil {
		t.Fatal(err)
	}
	if err := live.Enroll("backup", backupPub); err != nil {
		t.Fatal(err)
	}
	id := core.EntityID("00000000-0000-4000-8000-000000000001")
	genesis, err := live.Write("desk", mainPriv, "create", EventDraft{Type: core.TournamentCreated, Payload: core.Tournament{ID: id, Name: "Practice"}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := live.Write("desk", mainPriv, "designate", EventDraft{Type: core.BackupMainDesignated, Payload: core.BackupDesignation{Previous: genesis.ID, Backup: "backup"}}, 2)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "spare.db")
	if err := live.Backup(path); err != nil {
		t.Fatal(err)
	}
	spare := openStoreAt(t, path)
	if err := spare.ActivateWriter("fresh", freshPub); err != nil {
		t.Fatal(err)
	}
	handoff := core.MainHandoff{Previous: grant.ID, Successor: "fresh", AuthorizedBy: "backup"}
	if err := handoff.Authorize(id, freshPub, backupPriv); err != nil {
		t.Fatal(err)
	}
	meta := &core.Attribution{Actor: core.PersonReference{UserID: "operator-23"}}
	promoted, err := spare.Write("fresh", freshPriv, "promote", EventDraft{Type: core.MainChanged, Payload: handoff, Operator: "AB", Attribution: meta}, 3)
	if err != nil {
		t.Fatal(err)
	}
	log, diagnostics, err := spare.RestoreLog(nil)
	if err != nil || len(diagnostics) != 0 {
		t.Fatalf("restore %v %v", diagnostics, err)
	}
	saved := log.Ordered()[2]
	if !saved.SameContent(promoted) || saved.Attribution == nil || saved.Attribution.Actor.UserID != "operator-23" {
		t.Fatalf("lost signed attribution: %+v", saved)
	}
	state := core.FoldTournament(log, "desk")
	if state.Authority.Main != "fresh" || state.Tournament.ID != id {
		t.Fatalf("lost authority history: %+v", state)
	}
}

func tournamentDraft() EventDraft {
	return EventDraft{Type: core.TournamentCreated, Payload: core.Tournament{ID: "00000000-0000-4000-8000-000000000001", Name: "Practice"}, Operator: "AB"}
}

func TestReconcilePostBackupReceipt(t *testing.T) {
	live := openTestStore(t)
	pub, key := keyFor(21)
	if err := live.Bootstrap("main", pub); err != nil {
		t.Fatal(err)
	}
	if err := live.ActivateWriter("main", pub); err != nil {
		t.Fatal(err)
	}
	if _, err := live.Write("main", key, "create", tournamentDraft(), 1); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "spare.db")
	if err := live.Backup(path); err != nil {
		t.Fatal(err)
	}
	draft := EventDraft{Type: core.Note, Payload: "post-snapshot action", Operator: "AB"}
	original, err := live.Write("main", key, "later", draft, 2)
	if err != nil {
		t.Fatal(err)
	}
	spare := openStoreAt(t, path)
	freshPub, freshKey := keyFor(22)
	if err := spare.ActivateWriter("fresh", freshPub); err != nil {
		t.Fatal(err)
	}
	if _, err := spare.Append(original); err != nil {
		t.Fatal(err)
	}
	got, err := spare.Write("fresh", freshKey, "later", draft, 3)
	if err != nil || !got.SameContent(original) {
		t.Fatalf("reconciled retry got %v, want %v, err=%v", got.ID, original.ID, err)
	}
	draft.Operator = "CD"
	if _, err := spare.Write("fresh", freshKey, "later", draft, 4); !errors.Is(err, ErrRequestConflict) {
		t.Fatalf("conflicting imported intent: %v", err)
	}
	events, err := spare.Events()
	if err != nil || len(events) != 2 {
		t.Fatalf("stored %d events, want 2, err=%v", len(events), err)
	}
}

func TestUnappliedImportedReceiptCannotClaimAnAction(t *testing.T) {
	s := openTestStore(t)
	pub, mainKey := keyFor(31)
	if err := s.Bootstrap("main", pub); err != nil {
		t.Fatal(err)
	}
	if err := s.ActivateWriter("main", pub); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Write("main", mainKey, "create", tournamentDraft(), 1); err != nil {
		t.Fatal(err)
	}
	remotePub, remoteKey := keyFor(32)
	if err := s.Enroll("remote", remotePub); err != nil {
		t.Fatal(err)
	}
	for i, fixture := range []struct {
		device core.DeviceID
		kind   core.EventType
	}{{"unknown", core.Note}, {"main", core.Note}, {"remote", core.CourtDefined}} {
		e := core.Event{ID: core.EventID{Device: fixture.device, Seq: 10}, HLC: core.HLC{Wall: 3}, WallTime: 3, Type: fixture.kind, Payload: []byte(`{"id":"00000000-0000-4000-8000-000000000003","name":"Court A","device_id":"remote"}`), Request: &core.RequestReceipt{ID: fmt.Sprintf("claim-%d", i)}}
		e = core.Sign(e, remoteKey)
		if _, err := s.Append(e); err != nil {
			t.Fatal(err)
		}
		got, err := s.Write("main", mainKey, e.Request.ID, EventDraft{Type: core.Note, Payload: "operator note"}, 8)
		if err != nil || got.ID == e.ID || got.Type != core.Note {
			t.Fatalf("%s claimed an unapplied request: %v %v", fixture.device, got.ID, err)
		}
	}
}
