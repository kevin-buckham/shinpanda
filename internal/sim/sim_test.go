package sim

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/kevin-buckham/shinpanda/internal/core"
)

func TestRecordingIsSeeded(t *testing.T) {
	scenario := Scenario{Entrants: 16, Courts: 2, PoolsPerCourt: 2}
	first, err := scenario.Generate(7)
	if err != nil {
		t.Fatal(err)
	}
	second, err := scenario.Generate(7)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first.Events, second.Events) {
		t.Fatal("same seed produced different signed events")
	}
	other, err := scenario.Generate(8)
	if err != nil {
		t.Fatal(err)
	}
	draws := func(r Recording) []uint64 {
		var seeds []uint64
		for _, e := range r.Events {
			if e.Type == core.PoolsDrawn {
				var draw core.DrawDefinition
				if err := json.Unmarshal(e.Payload, &draw); err != nil {
					t.Fatal(err)
				}
				seeds = append(seeds, draw.Seed)
			}
		}
		return seeds
	}
	if reflect.DeepEqual(draws(first), draws(other)) {
		t.Fatal("seed did not affect the recording")
	}
}

func TestPracticeKeysOmitted(t *testing.T) {
	r, err := (Scenario{4, 1, 2}).Generate(1)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(encoded, []byte("SigningKeys")) {
		t.Fatal("serialized private identities")
	}
}

func TestInvalidDimensions(t *testing.T) {
	for _, scenario := range []Scenario{{}, {3, 1, 2}, {16, 0, 2}, {16, 2, 0}, {16, 2, 8}, {8, 1, 1}} {
		if _, err := scenario.Generate(1); err == nil {
			t.Errorf("accepted invalid scenario %+v", scenario)
		}
	}
}

func TestIrregularQualifiers(t *testing.T) {
	for _, tc := range []struct {
		scenario     Scenario
		byes, fought int
	}{
		{Scenario{18, 3, 1}, 1, 2},
		{Scenario{27, 3, 3}, 7, 8},
		{Scenario{22, 11, 1}, 5, 10},
	} {
		r, err := tc.scenario.Generate(3)
		if err != nil {
			t.Fatalf("%+v: %v", tc.scenario, err)
		}
		log := core.NewLog(r.Keys)
		if n, errs := log.Merge(r.Events); n != len(r.Events) || len(errs) > 0 {
			t.Fatalf("accepted %d events: %v", n, errs)
		}
		state := core.FoldTournament(log, r.Main)
		var byes, fought int
		for id, pair := range state.Schedule {
			if pair.StageID != r.Elimination {
				continue
			}
			if pair.RedBye || pair.WhiteBye {
				byes++
				if pair.Round != 1 || pair.RedBye == pair.WhiteBye || state.Matches[id].ID != "" {
					t.Fatalf("bye recorded as an actual or empty bout: %+v", pair)
				}
			} else {
				fought++
				if state.Matches[id].Result == nil {
					t.Fatalf("unplayed bout: %+v", pair)
				}
			}
		}
		if len(state.Diagnostics) != 0 || byes != tc.byes || fought != tc.fought || state.Matches[r.Final].Result == nil {
			t.Fatalf("%+v: %d byes, %d played, diagnostics %v", tc.scenario, byes, fought, state.Diagnostics)
		}
	}
}

// Extended rosters and courts cross ordinal ranges used by the original
// scenario. Each entity must still have its own stable identity.
func TestExtendedIdentityDomains(t *testing.T) {
	r := recorder{namespace: "test"}
	seen := map[core.EntityID]bool{}
	for _, domain := range []idDomain{competitorIDs, courtDeviceIDs, courtIDs, poolDivisionIDs, poolStageIDs, eliminationBoutIDs} {
		for i := range 1024 {
			id := r.indexedID(domain, i)
			if seen[id] || !id.Valid() {
				t.Fatalf("%s[%d] has duplicate or invalid ID %s", domain.name, i, id)
			}
			seen[id] = true
		}
	}
}
