package session

import "testing"

func TestDivisionFormatSurvivesRegistrationAndReopen(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.Create("start", "Saturday")
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		action, request string
		command         PreparationCommand
	}{
		{"division", "initial-duration", PreparationCommand{Group: "Adults", Minutes: 4}},
		{"division-format", "format", PreparationCommand{Group: "Adults", Format: "single"}},
		{"register", "roster", PreparationCommand{Group: "Adults", Names: []string{"Fir", "Pine", "Cedar"}}},
		{"division", "new-duration", PreparationCommand{Group: "Adults", Minutes: 5}},
	} {
		v, err = s.Prepare(v.ID, step.action, step.request, "", step.command)
		if err != nil {
			t.Fatal(err)
		}
		if step.action == "division-format" && v.Divisions[1].Minutes != 4 {
			t.Fatal("format edit reset the bout length")
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	v, err = s.Get(v.ID)
	if err != nil {
		t.Fatal(err)
	}
	d := v.Divisions[1]
	if d.Format != "single" || d.Minutes != 5 || len(v.Activities) != 0 || len(v.Roster) != 3 {
		t.Fatalf("reopened division: %+v, activities %d, roster %d", d, len(v.Activities), len(v.Roster))
	}
}
