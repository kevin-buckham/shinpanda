package startupcheck

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRehearsal(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new", "data")
	r := Check(dir)
	if !r.Reopened || len(r.ScoreWrites) != 2 || len(r.WriteSyncSamples) == 0 {
		t.Fatalf("incomplete rehearsal: %+v", r)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("scratch cleanup: %v, %v", entries, err)
	}
}

func TestRehearsalBudget(t *testing.T) {
	dir := t.TempDir()
	r := check(dir, time.Now().Add(-time.Second))
	if r.Reopened || len(r.ScoreWrites) != 0 || len(r.Warnings) == 0 {
		t.Fatalf("expired rehearsal: %+v", r)
	}
}

func TestInvalidFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "session.db")
	if err := os.WriteFile(dir, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	r := Check(dir)
	if r.Reopened || len(r.Warnings) == 0 {
		t.Fatalf("invalid folder: %+v", r)
	}
	contents, err := os.ReadFile(dir) // #nosec G304 -- dir is the file created by this test.
	if err != nil || string(contents) != "existing" {
		t.Fatalf("changed user's file: %q, %v", contents, err)
	}
}
