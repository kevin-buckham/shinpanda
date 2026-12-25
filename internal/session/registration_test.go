package session

import (
	"reflect"
	"testing"

	"github.com/kevin-buckham/shinpanda/internal/core"
)

func TestRegistrationKeepsDisplayOrderAndOptionalParts(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	v, err := s.Create("create", "Practice")
	if err != nil {
		t.Fatal(err)
	}
	family, given := "Aster", "Reed"
	v, err = s.Prepare(v.ID, "register", "add", "", PreparationCommand{Names: []string{"Aster, Reed"}, Family: &family, Given: &given, Group: "Adults"})
	if err != nil {
		t.Fatal(err)
	}
	p := v.Roster[0]
	if p.Family == nil || *p.Family != family {
		t.Fatalf("registered family name = %v", p.Family)
	}
	empty := ""
	v, err = s.Prepare(v.ID, "edit", "edit", p.Name, PreparationCommand{EntrantID: p.ID, Family: &empty, Status: "waiting", Group: "Adults"})
	if err != nil {
		t.Fatal(err)
	}
	after := v.Roster[0]
	if after.ID != p.ID || after.Name != "Aster, Reed" || after.Given == nil || *after.Given != given || (after.Family != nil && *after.Family != "") {
		t.Fatalf("updated entry = %+v", after)
	}
}

func TestRegistrationBatchPersistsReviewedRows(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.Create("create", "Practice")
	if err != nil {
		t.Fatal(err)
	}
	id := v.ID
	a, b := "River", "Ash"
	group := "Adults"
	batch := PreparationCommand{Group: group, People: []RegistrationPerson{
		{Name: "River Ash", Given: &a, Family: &b},
		{Name: "River Ash", Given: &b, Family: &a},
		{Name: "Sol"},
	}}
	for _, invalid := range []PreparationCommand{
		{Group: group, People: batch.People, Names: []string{"Elm"}},
		{Group: group, People: batch.People, Family: &a},
		{Group: group, People: []RegistrationPerson{{Name: "Elm"}, {Name: " "}}},
	} {
		if _, err := s.Prepare(id, "register", "batch", "", invalid); err == nil {
			t.Fatal("accepted invalid batch")
		}
	}
	if _, err := s.Prepare(id, "register", "batch", "Elm", batch); err == nil {
		t.Fatal("accepted conflicting name")
	}
	v, err = s.Prepare(id, "register", "batch", "", batch)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	}()
	retry, err := s.Prepare(id, "register", "batch", "", batch)
	if err != nil {
		t.Fatal(err)
	}
	if len(retry.Roster) != 3 || !reflect.DeepEqual(v.Roster, retry.Roster) {
		t.Fatalf("retried roster = %+v", retry.Roster)
	}
	part := func(value *string) string {
		if value == nil {
			return ""
		}
		return *value
	}
	for i, want := range batch.People {
		got := retry.Roster[i]
		if got.Name != want.Name || part(got.Given) != part(want.Given) || part(got.Family) != part(want.Family) {
			t.Fatalf("row %d = %+v", i, got)
		}
	}
}

func TestRegistrationBatchMultiDojoAndDivision(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	v, err := s.Create("create", "Regional Taikai")
	if err != nil {
		t.Fatal(err)
	}
	batch := PreparationCommand{
		Group: "Adults",
		Dojo:  "UVIC",
		People: []RegistrationPerson{
			{Name: "田中 健太", Dojo: "UVIC", Group: "juniors"}, // matches canonical "Juniors"
			{Name: "Owen Reid", Dojo: "SFU", Group: "Adults"},
			{Name: "Hannah Park", Dojo: "VKC", Group: "Kyu Open"}, // creates new division
			{Name: "Maya Chen", Dojo: "uvic"},                     // case-insensitive match to "UVIC", fallback Group
		},
	}
	got, err := s.Prepare(v.ID, "register", "csv-1", "", batch)
	if err != nil {
		t.Fatalf("multi-division register failed: %v", err)
	}
	if len(got.Roster) != 4 {
		t.Fatalf("expected 4 entrants, got %d", len(got.Roster))
	}
	want := []struct {
		name, dojo, group string
	}{
		{"田中 健太", "UVIC", "Juniors"},
		{"Owen Reid", "SFU", "Adults"},
		{"Hannah Park", "VKC", "Kyu Open"},
		{"Maya Chen", "UVIC", "Adults"},
	}
	for i, w := range want {
		r := got.Roster[i]
		if r.Name != w.name || r.Dojo != w.dojo || r.Group != w.group {
			t.Fatalf("row %d = {%q, %q, %q}, want %+v", i, r.Name, r.Dojo, r.Group, w)
		}
	}
	// Verify idempotent retry returns identical roster.
	retry, err := s.Prepare(v.ID, "register", "csv-1", "", batch)
	if err != nil {
		t.Fatalf("retry failed: %v", err)
	}
	if !reflect.DeepEqual(got.Roster, retry.Roster) {
		t.Fatalf("retry roster mismatch: %+v vs %+v", retry.Roster, got.Roster)
	}
	// Editing a competitor's dojo to "uvic" must deterministically reuse existing "UVIC" dojo ID.
	edited, err := s.Prepare(v.ID, "edit", "edit-dojo-case", "Owen Reid", PreparationCommand{
		EntrantID: got.Roster[1].ID,
		Group:     "Adults",
		Dojo:      "uvic",
		Status:    "ready",
	})
	if err != nil {
		t.Fatalf("edit dojo failed: %v", err)
	}
	if edited.Roster[1].Dojo != "UVIC" || edited.Roster[1].DojoID != got.Roster[0].DojoID {
		t.Fatalf("expected edit to reuse canonical UVIC dojo ID %q, got %+v", got.Roster[0].DojoID, edited.Roster[1])
	}
	// Deterministic exact-match preference when two spellings already exist in state.
	st := core.TournamentState{
		Dojos: map[core.EntityID]core.Dojo{
			"d-a": {ID: "d-a", Name: "uvic"},
			"d-b": {ID: "d-b", Name: "UVIC"},
		},
	}
	if name, id, ok := resolveExistingDojo(st, "UVIC"); !ok || name != "UVIC" || id != "d-b" {
		t.Fatalf("exact match failed: ok=%v name=%q id=%q", ok, name, id)
	}
	if name, id, ok := resolveExistingDojo(st, "Uvic"); !ok || name != "uvic" || id != "d-a" {
		t.Fatalf("deterministic case-insensitive tie-break failed: ok=%v name=%q id=%q", ok, name, id)
	}
	// Reserved team name in row group must be rejected.
	if _, err := s.Prepare(v.ID, "register", "csv-bad", "", PreparationCommand{
		People: []RegistrationPerson{{Name: "Bad", Group: "Team 1"}},
	}); err == nil {
		t.Fatal("expected Team 1 division in batch to be rejected")
	}
}
