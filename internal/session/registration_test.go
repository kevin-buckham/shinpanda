package session

import "testing"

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
