package store_test

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"flag"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/kevin-buckham/shinpanda/internal/sim"
)

// Keep the original signed events for compatibility testing as the simulator evolves.
// Regenerate deliberately with the command in the Phase 1d plan.
var updateTournamentRecording = flag.Bool("update-tournament-recording", false, "replace the Phase 1d tournament fixture")

const recordingSeed = 42

func loadRecordedTournament(t *testing.T) sim.Recording {
	t.Helper()
	path := filepath.Join("testdata", "phase1d-300.json.gz")
	if *updateTournamentRecording {
		generated, err := sim.Generate(recordingSeed)
		if err != nil {
			t.Fatal(err)
		}
		generated.SigningKeys = nil
		var compressed bytes.Buffer
		archive := gzip.NewWriter(&compressed)
		if err := json.NewEncoder(archive).Encode(generated); err != nil {
			t.Fatal(err)
		}
		if err := archive.Close(); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, compressed.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	// Read through EOF to verify the gzip checksum, including after the JSON value.
	raw, err := io.ReadAll(archive)
	if err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	var recorded sim.Recording
	if err := json.Unmarshal(raw, &recorded); err != nil {
		t.Fatal(err)
	}
	return recorded
}
