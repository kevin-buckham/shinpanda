package session

import (
	"reflect"
	"testing"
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
