package session

import (
	"github.com/kevin-buckham/shinpanda/internal/core"
	"strings"
	"testing"
)

func TestSettingsAndDivisionClockSurviveReopen(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.Create("first", "Initial session")
	if err != nil {
		t.Fatal(err)
	}
	id := v.ID
	apply := func(action, req string, c PreparationCommand) {
		t.Helper()
		v, err = s.Prepare(id, action, req, "Weekend practice", c)
		if err != nil {
			t.Fatal(err)
		}
	}
	apply("division", "division", PreparationCommand{Group: "Senior kyu", Minutes: 4})
	apply("register", "roster", PreparationCommand{Group: "Senior kyu", Names: []string{"Sun", "Star"}})
	apply("prepare", "draw", PreparationCommand{Group: "Senior kyu", Format: "single"})
	timing := v.Timing
	timing.Minutes = 3
	apply("settings", "settings", PreparationCommand{Date: "2026-12-12", Court: "West gym", Timing: timing})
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
	list, err := s.List()
	if err != nil || len(list) != 1 || list[0].Name != "Weekend practice" || list[0].Court != "West gym" || list[0].Date != "2026-12-12" {
		t.Fatalf("summary %v, %v", list, err)
	}
	v, err = s.Get(id)
	if err != nil || len(v.Divisions) != 3 || v.Divisions[2].Minutes != 4 || v.Timing != timing {
		t.Fatalf("settings %v, %v", v, err)
	}
	q := v.Queue[0]
	v, err = s.StartScheduled(id, "start", string(q.ID), string(q.RedID), string(q.WhiteID))
	if err != nil || v.Active.Match.Rules.DurationSeconds != 240 {
		t.Fatalf("active %v, %v", v.Active, err)
	}
	apply("division", "next-duration", PreparationCommand{Group: "Senior kyu", Minutes: 1})
	if got := v.Active.Match.Rules.DurationSeconds; got != 240 {
		t.Fatalf("active snapshot duration changed: %d", got)
	}

}

func TestDivisionNamesCannotCollide(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	v, err := s.Create("session", "Desk")
	if err != nil {
		t.Fatal(err)
	}
	cmd := PreparationCommand{Group: "Kyu", Minutes: 3}
	if _, err = s.Prepare(v.ID, "add-division", "new", "", cmd); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Prepare(v.ID, "add-division", "new", "", cmd); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Kyu", "kyu", "JUNIORS", "Team 1", "team 2"} {
		if _, err = s.Prepare(v.ID, "add-division", "duplicate/"+name, "", PreparationCommand{Group: name}); err == nil {
			t.Fatalf("accepted %s", name)
		}
	}
}

func TestConcurrentSettingsEdits(t *testing.T) {
	dir := t.TempDir()
	open := func() *Service {
		t.Helper()
		s, err := Open(dir)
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
	a, b := open(), open()
	v, err := a.Create("first", "Original")
	if err != nil {
		t.Fatal(err)
	}
	expected := core.PracticeSettingsSnapshot{Name: v.Name, Date: v.Date, Court: v.Court, Timing: v.Timing}
	edit := PreparationCommand{ExpectedSettings: &expected, Date: v.Date, Court: "West", Timing: v.Timing}
	if _, err = a.Prepare(v.ID, "settings", "first-edit", "Renamed", edit); err != nil {
		t.Fatal(err)
	}
	if _, err = a.Prepare(v.ID, "settings", "first-edit", "Renamed", edit); err != nil {
		t.Fatal(err)
	}
	edit.Court = "East"
	if _, err = b.Prepare(v.ID, "settings", "stale-edit", "Original", edit); err == nil || !strings.Contains(err.Error(), "reopen") {
		t.Fatalf("stale write: %v", err)
	}
	after, err := b.Get(v.ID)
	if err != nil || after.Court != "West" || after.Name != "Renamed" {
		t.Fatalf("stale write changed settings: %v %v", after.Summary, err)
	}
}
