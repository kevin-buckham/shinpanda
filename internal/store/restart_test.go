package store_test

import (
	"bytes"
	"crypto/ed25519"
	"errors"
	"math"
	"path/filepath"
	"slices"
	"testing"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/store"
)

func restartKey(seed byte) (ed25519.PrivateKey, ed25519.PublicKey) {
	private := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{seed}, ed25519.SeedSize))
	return private, private.Public().(ed25519.PublicKey)
}

func openRestartStore(t *testing.T, path string) *store.Store {
	t.Helper()
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func persistRestartEvent(t *testing.T, db *store.Store, log *core.Log, event core.Event, want core.AddResult) {
	t.Helper()
	if result, err := log.Add(event); err != nil || result != want {
		t.Fatalf("Add(%s) = %v, %v; want %v, nil", event.ID, result, err, want)
	}
	if inserted, err := db.Append(event); err != nil || !inserted {
		t.Fatalf("Append(%s) = %v, %v; want true, nil", event.ID, inserted, err)
	}
}

func TestRestartResumesSeqAndClock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "restart.db")
	db := openRestartStore(t, path)
	private, public := restartKey(1)
	keys := core.KeyRing{"local": public}
	live := core.NewLog(keys)
	author := core.NewAuthor("local", private, 0, core.NewClock(core.HLC{}))
	for i := range 5 {
		event, err := author.New(core.Note, i, "AA", nil, int64(100+i))
		if err != nil {
			t.Fatal(err)
		}
		persistRestartEvent(t, db, live, event, core.Added)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db = openRestartStore(t, path)
	restarted, diagnostics, err := db.RestoreLog(keys)
	if err != nil || len(diagnostics) != 0 {
		t.Fatalf("RestoreLog() diagnostics = %v, error = %v", diagnostics, err)
	}
	if restarted.Len() != 5 || !slices.EqualFunc(restarted.Ordered(), live.Ordered(), core.Event.SameContent) {
		t.Fatal("restored events differ from the five live events")
	}
	lastSeq, err := db.LastSeq("local")
	if err != nil {
		t.Fatal(err)
	}
	author = core.NewAuthor("local", private, lastSeq, core.NewClock(restarted.MaxHLC()))
	next, err := author.New(core.Note, "resumed", "AA", nil, 50)
	if err != nil {
		t.Fatal(err)
	}
	if next.ID.Seq != 6 || next.HLC.Compare(live.MaxHLC()) <= 0 || next.WallTime != 50 {
		t.Fatalf("next = %s with HLC %v and wall time %d after %v", next.ID, next.HLC, next.WallTime, live.MaxHLC())
	}
	persistRestartEvent(t, db, restarted, next, core.Added)
}

func TestRestartRetainsFailedEnrollmentAndIgnoresQuarantineClock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "quarantine.db")
	db := openRestartStore(t, path)
	localPrivate, localPublic := restartKey(1)
	remotePrivate, remotePublic := restartKey(2)
	localKeys := core.KeyRing{"local": localPublic}
	live := core.NewLog(localKeys)
	author := core.NewAuthor("local", localPrivate, 0, core.NewClock(core.HLC{}))
	local, err := author.New(core.Note, "local", "AA", nil, 100)
	if err != nil {
		t.Fatal(err)
	}
	persistRestartEvent(t, db, live, local, core.Added)

	forged := core.Sign(core.Event{
		ID:   core.EventID{Device: "remote", Seq: 1},
		HLC:  core.HLC{Wall: math.MaxInt64, Logical: math.MaxUint32},
		Type: core.Note,
	}, localPrivate)
	persistRestartEvent(t, db, live, forged, core.Quarantined)
	valid := core.Sign(core.Event{
		ID:   core.EventID{Device: "remote", Seq: 2},
		HLC:  core.HLC{Wall: 200},
		Type: core.Note,
	}, remotePrivate)
	persistRestartEvent(t, db, live, valid, core.Quarantined)
	if released, errs := live.Trust("remote", remotePublic); released != 1 || len(errs) != 1 || !errors.Is(errs[0], core.ErrBadSignature) {
		t.Fatalf("Trust() = %d, %v; want one release and one bad signature", released, errs)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db = openRestartStore(t, path)
	keys := core.KeyRing{"local": localPublic, "remote": remotePublic}
	restarted, diagnostics, err := db.RestoreLog(keys)
	if err != nil || len(diagnostics) != 1 || !errors.Is(diagnostics[0], core.ErrBadSignature) {
		t.Fatalf("RestoreLog() diagnostics = %v, error = %v; want one bad signature, nil error", diagnostics, err)
	}
	if !slices.EqualFunc(restarted.Ordered(), live.Ordered(), core.Event.SameContent) {
		t.Fatal("restored accepted events differ from the live log")
	}
	if !slices.EqualFunc(restarted.Quarantined(), live.Quarantined(), core.Event.SameContent) {
		t.Fatal("restored quarantine differs from the live log")
	}

	legitimate := core.Sign(core.Event{ID: forged.ID, HLC: core.HLC{Wall: 150}, Type: core.Note}, remotePrivate)
	for name, log := range map[string]*core.Log{"live": live, "restarted": restarted} {
		if result, err := log.Add(forged); result != core.Duplicate || err != nil {
			t.Fatalf("%s Add(original) = %v, %v; want duplicate", name, result, err)
		}
		if _, err := log.Add(legitimate); !errors.Is(err, core.ErrIDConflict) {
			t.Fatalf("%s Add(replacement) error = %v; want ErrIDConflict", name, err)
		}
	}
	if got := restarted.MaxHLC(); got != valid.HLC {
		t.Fatalf("restored MaxHLC() = %v; want trusted %v", got, valid.HLC)
	}
	lastSeq, err := db.LastSeq("local")
	if err != nil {
		t.Fatal(err)
	}
	author = core.NewAuthor("local", localPrivate, lastSeq, core.NewClock(restarted.MaxHLC()))
	next, err := author.New(core.Note, "resumed", "AA", nil, 50)
	if err != nil {
		t.Fatal(err)
	}
	if next.ID.Seq != 2 || next.HLC != (core.HLC{Wall: 200, Logical: 1}) {
		t.Fatalf("next = %s with HLC %v; want local/2 with HLC {200 1}", next.ID, next.HLC)
	}
	persistRestartEvent(t, db, restarted, next, core.Added)
}

func TestRestartReportsFatalReadFailure(t *testing.T) {
	db := openRestartStore(t, filepath.Join(t.TempDir(), "closed.db"))
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if log, diagnostics, err := db.RestoreLog(nil); log != nil || len(diagnostics) != 0 || err == nil {
		t.Fatalf("RestoreLog(closed) = %v, %v, %v; want nil log and fatal error", log, diagnostics, err)
	}
}
