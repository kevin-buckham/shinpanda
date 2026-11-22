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
	draws := func(r Recording) [][]byte {
		var payloads [][]byte
		for _, e := range r.Events {
			if e.Type == core.PoolsDrawn {
				payloads = append(payloads, e.Payload)
			}
		}
		return payloads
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
	for _, scenario := range []Scenario{{}, {3, 1, 2}, {16, 0, 2}, {16, 2, 0}, {16, 1, 3}, {16, 2, 8}, {8, 1, 1}} {
		if _, err := scenario.Generate(1); err == nil {
			t.Errorf("accepted invalid scenario %+v", scenario)
		}
	}
}
