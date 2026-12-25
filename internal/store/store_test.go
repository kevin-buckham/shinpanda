package store

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/kevin-buckham/shinpanda/internal/core"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	return openStoreAt(t, filepath.Join(t.TempDir(), "log #%.db"))
}

func openStoreAt(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func testEvent(device core.DeviceID, sequence uint64, wall int64, logical uint32) core.Event {
	return core.Event{
		ID:       core.EventID{Device: device, Seq: sequence},
		HLC:      core.HLC{Wall: wall, Logical: logical},
		WallTime: wall - 100,
		Operator: "AB",
		Type:     core.Note,
		Payload:  []byte(`{"text":"Practice"}`),
		Sig:      []byte{1, 2, 3},
	}
}

func requireEvents(t *testing.T, s *Store, want ...core.Event) {
	t.Helper()
	got, err := s.Events()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("got %d events, want %d", len(got), len(want))
	}
	for i := range want {
		if !got[i].SameContent(want[i]) {
			t.Errorf("event %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestOpenUsesWAL(t *testing.T) {
	s := openTestStore(t)
	var journal string
	var schema, sync int
	for _, q := range []struct {
		name string
		dest any
	}{
		{"journal_mode", &journal},
		{"user_version", &schema},
		{"synchronous", &sync},
	} {
		if err := s.db.QueryRow("PRAGMA " + q.name).Scan(q.dest); err != nil {
			t.Fatal(err)
		}
	}
	if journal != "wal" || schema != 6 || sync != 2 {
		t.Fatalf("got journal=%s version=%d synchronous=%d", journal, schema, sync)
	}
}

func TestAppendRoundTrip(t *testing.T) {
	s := openTestStore(t)
	e := testEvent("club/court-a", 2, 1000, 0)
	e.Supersedes = &core.EventID{Device: e.ID.Device, Seq: 1}
	if inserted, err := s.Append(e); err != nil || !inserted {
		t.Fatalf("Append() = %t, %v", inserted, err)
	}
	requireEvents(t, s, e)
}

func TestAppendIdempotent(t *testing.T) {
	s := openTestStore(t)
	e := testEvent("court-a", 1, 1000, 0)
	e.Payload, e.Sig = nil, nil
	for _, want := range []bool{true, false} {
		if inserted, err := s.Append(e); err != nil || inserted != want {
			t.Fatalf("Append() = %t, %v, want %t, nil", inserted, err, want)
		}
		e.Payload = []byte(" null ")
	}
	requireEvents(t, s, e)
}

func TestAppendConflict(t *testing.T) {
	s := openTestStore(t)
	e := testEvent("court-a", 1, 1000, 0)
	if _, err := s.Append(e); err != nil {
		t.Fatal(err)
	}
	conflicting := e
	conflicting.Payload = []byte("null")
	if inserted, err := s.Append(conflicting); inserted || !errors.Is(err, core.ErrIDConflict) {
		t.Fatalf("Append() = %t, %v", inserted, err)
	}
	requireEvents(t, s, e)
}

func TestAppendBatchAtomic(t *testing.T) {
	s := openTestStore(t)
	e := testEvent("court-a", 1, 1000, 0)
	if _, err := s.Append(e); err != nil {
		t.Fatal(err)
	}
	conflicting := e
	conflicting.HLC.Logical++
	batch := []core.Event{testEvent("court-a", 2, 1000, 1), conflicting, testEvent("court-a", 3, 1000, 2)}
	if inserted, err := s.AppendBatch(batch); inserted != 0 || !errors.Is(err, core.ErrIDConflict) {
		t.Fatalf("AppendBatch() = %d, %v", inserted, err)
	}
	requireEvents(t, s, e)
}

func TestAppendBatchRejectsInvalidIDs(t *testing.T) {
	for _, id := range []core.EventID{{Device: "", Seq: 1}, {Device: "court-a", Seq: 0}, {Device: "court-a", Seq: 1 << 63}} {
		s := openTestStore(t)
		e := testEvent("court-a", 1, 1000, 0)
		invalid := testEvent("court-a", 2, 1000, 1)
		invalid.Supersedes = &id
		if inserted, err := s.AppendBatch([]core.Event{e, invalid}); inserted != 0 || err == nil {
			t.Fatalf("AppendBatch() for invalid supersedes %v = %d, %v", id, inserted, err)
		}
		invalid.ID, invalid.Supersedes = id, nil
		if inserted, err := s.Append(invalid); inserted || err == nil {
			t.Fatalf("Append() for invalid ID %v = %t, %v", id, inserted, err)
		}
		requireEvents(t, s)
	}
}

func TestEventsOrdered(t *testing.T) {
	s := openTestStore(t)
	first := testEvent("court-a", 8, 999, 9)
	second := testEvent("court-b", 3, 1000, 0)
	third := testEvent("court-a", 1, 1000, 1)
	fourth := testEvent("court-a", 2, 1000, 1)
	fifth := testEvent("court-b", 4, 1000, 1)
	input := []core.Event{fourth, fifth, first, third, second, first}
	if inserted, err := s.AppendBatch(input); inserted != 5 || err != nil {
		t.Fatalf("AppendBatch() = %d, %v", inserted, err)
	}
	requireEvents(t, s, first, second, third, fourth, fifth)
}

func TestReopenPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	e := testEvent("court-a", 1, 1000, 0)
	if _, err := s.Append(e); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := reopened.Close(); err != nil {
			t.Error(err)
		}
	})
	requireEvents(t, reopened, e)
}

func TestLastSeqAndMaxHLC(t *testing.T) {
	s := openTestStore(t)
	empty, err := s.MaxHLC()
	if err != nil || empty != (core.HLC{}) {
		t.Fatalf("empty MaxHLC() = %v, %v", empty, err)
	}
	events := []core.Event{
		testEvent("court-a", 1, -1002, 0),
		testEvent("court-a", 3, -1001, 0),
		testEvent("court-b", 1, -1000, 2),
		testEvent("court-a", 2, -1000, 1),
	}
	if _, err := s.AppendBatch(events); err != nil {
		t.Fatal(err)
	}
	for device, want := range map[core.DeviceID]uint64{"court-a": 3, "court-b": 1, "unknown": 0} {
		if got, err := s.LastSeq(device); err != nil || got != want {
			t.Fatalf("LastSeq(%q) = %d, %v, want %d", device, got, err, want)
		}
	}
	if got, err := s.MaxHLC(); err != nil || got != events[2].HLC {
		t.Fatalf("MaxHLC() = %v, %v, want %v", got, err, events[2].HLC)
	}
}

func TestBackup(t *testing.T) {
	source := filepath.Join(t.TempDir(), "log #%.db")
	s := openStoreAt(t, source)
	e := testEvent("court-a", 1, 1000, 0)
	if _, err := s.Append(e); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "backup #'%.db")
	empty := filepath.Join(t.TempDir(), "empty.db")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"", empty, source} {
		if err := s.Backup(path); err == nil {
			t.Fatalf("Backup(%q) succeeded", path)
		}
	}
	if err := s.Backup(dest); err != nil {
		t.Fatal(err)
	}
	backup, err := Open(dest)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := backup.Close(); err != nil {
			t.Error(err)
		}
	})
	requireEvents(t, backup, e)
	if err := s.Backup(dest); err == nil {
		t.Fatal("backup overwrote existing database")
	}
	requireEvents(t, backup, e)
}

func TestOpenRejectsUnsupportedVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.db")
	s := openStoreAt(t, path)
	if _, err := s.db.Exec("PRAGMA user_version = 9"); err != nil {
		t.Fatal(err)
	}
	if reopened, err := Open(path); err == nil {
		if err := reopened.Close(); err != nil {
			t.Error(err)
		}
		t.Fatal("Open accepted unsupported schema version")
	}
}

func TestDatabaseURI(t *testing.T) {
	uri, err := databaseURI(filepath.Join(t.TempDir(), "literal%?#.db"))
	if err != nil {
		t.Fatal(err)
	}
	if got := uri.Query()["_pragma"]; !reflect.DeepEqual(got, []string{"busy_timeout(5000)", "journal_mode(WAL)", "synchronous(FULL)"}) {
		t.Fatalf("unexpected SQLite pragmas: %v", got)
	}
}

func TestConcurrentAppendAndBatch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.db")
	a, b := openStoreAt(t, path), openStoreAt(t, path)
	e := testEvent("court-a", 1, 1000, 0)
	next := testEvent("court-a", 2, 1000, 1)

	type result struct {
		inserted int
		err      error
	}
	start := make(chan struct{})
	out := make(chan result, 2)
	go func() {
		<-start
		added, err := a.Append(e)
		res := result{err: err}
		if added {
			res.inserted = 1
		}
		out <- res
	}()
	go func() {
		<-start
		added, err := b.AppendBatch([]core.Event{e, next})
		out <- result{inserted: added, err: err}
	}()
	close(start)
	inserted := 0
	for range 2 {
		res := <-out
		if res.err != nil {
			t.Error(res.err)
		}
		inserted += res.inserted
	}
	if inserted != 2 {
		t.Fatalf("concurrent calls reported %d insertions, want 2", inserted)
	}
	requireEvents(t, a, e, next)
}

func TestBackupRemovesFailedDestination(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "log.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	dest := filepath.Join(dir, "backup.db")
	if err := s.Backup(dest); err == nil {
		t.Fatal("backup on closed store succeeded")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("failed backup left entries %v, err %v", entries, err)
	}
}

func TestBackupPublishesOnlyCompletedSnapshot(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "backup.db")
	const contents = "completed snapshot"
	err := writeBackup(dest, func(path string) error {
		if _, err := os.Lstat(dest); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("destination visible before snapshot finished: %v", err)
		}
		return os.WriteFile(path, []byte(contents), 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(dest) // #nosec G304 -- Destination is inside t.TempDir.
	if err != nil || string(got) != contents {
		t.Fatalf("published file contains %q, error %v", got, err)
	}
	requireOnlyBackup(t, dir)
}

func TestBackupPublishCollisionKeepsDestination(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "backup.db")
	err := writeBackup(dest, func(path string) error {
		if err := os.WriteFile(path, []byte("snapshot"), 0o600); err != nil {
			return err
		}
		return os.WriteFile(dest, []byte("existing backup"), 0o600)
	})
	if err == nil {
		t.Fatal("publication replaced the destination")
	}
	got, err := os.ReadFile(dest) // #nosec G304 -- Destination is inside t.TempDir.
	if err != nil || string(got) != "existing backup" {
		t.Fatalf("existing destination contains %q, error %v", got, err)
	}
	requireOnlyBackup(t, dir)
}

func requireOnlyBackup(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "backup.db" {
		t.Fatalf("unexpected backup directory entries: %v", entries)
	}
}

func TestReadTransactionsDoNotTakeWriteLocks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.db")
	writer := openStoreAt(t, path)
	reader := openStoreAt(t, path)
	// Hold an exclusive write transaction open on writer.
	tx, err := writer.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer rollback(tx)
	if _, err := tx.Exec("UPDATE bout_projection SET revision = revision WHERE id = 1"); err != nil {
		t.Fatal(err)
	}
	// Pure reads on reader must succeed without waiting for writer's lock.
	if _, _, err := reader.PublicTrust(); err != nil {
		t.Fatalf("PublicTrust blocked by write lock: %v", err)
	}
	if _, _, err := reader.RestoreLog(nil); err != nil {
		t.Fatalf("RestoreLog blocked by write lock: %v", err)
	}
	if _, err := reader.CurrentTournament(); err != nil {
		t.Fatalf("CurrentTournament blocked by write lock: %v", err)
	}
	if _, _, err := reader.AppliedRequest("missing"); err != nil {
		t.Fatalf("AppliedRequest blocked by write lock: %v", err)
	}
}

func TestEmptyWriteBatchNoop(t *testing.T) {
	s := openStoreAt(t, filepath.Join(t.TempDir(), "log.db"))
	events, err := s.WriteBatch("main", nil, nil, 1000)
	if err != nil || len(events) != 0 {
		t.Fatalf("WriteBatch(empty) = %v, %v", events, err)
	}
}
