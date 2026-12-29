package main

import (
	"testing"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/session"
	shsync "github.com/kevin-buckham/shinpanda/internal/sync"
)

func TestMultiCourtDisplayDivisionFocusIsolation(t *testing.T) {
	svc, err := session.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = svc.Close() }()

	v, err := svc.CreateWithOptions("req-c", session.CreateOptions{Name: "Multi Focus", Mode: "club"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	sid := v.ID
	_, err = svc.Prepare(sid, "register", "r1", "", session.PreparationCommand{
		Group: "Juniors",
		People: []session.RegistrationPerson{
			{Name: "Kenji Sato"},
			{Name: "Hana Mori"},
		},
	})
	if err != nil {
		t.Fatalf("reg juniors: %v", err)
	}
	_, err = svc.Prepare(sid, "register", "r2", "", session.PreparationCommand{
		Group: "Adults",
		People: []session.RegistrationPerson{
			{Name: "Akira Watanabe"},
			{Name: "Sora Takahashi"},
		},
	})
	if err != nil {
		t.Fatalf("reg adults: %v", err)
	}
	if _, err := svc.Prepare(sid, "prepare", "p1", "", session.PreparationCommand{Group: "Juniors", Format: "round-robin"}); err != nil {
		t.Fatalf("draw juniors: %v", err)
	}
	v, err = svc.Prepare(sid, "prepare", "p2", "", session.PreparationCommand{Group: "Adults", Format: "single"})
	if err != nil {
		t.Fatalf("draw adults: %v", err)
	}

	ov, err := svc.AddCourt(sid, "c-b", "Court B", "HT")
	if err != nil {
		t.Fatalf("add court B: %v", err)
	}
	var courtAID, courtBID core.EntityID
	for _, c := range ov.Courts {
		if c.Name == "Court A" {
			courtAID = c.CourtID
		} else if c.Name == "Court B" {
			courtBID = c.CourtID
		}
	}
	// Move the Adults bout to Court B.
	var adultBoutID core.EntityID
	for _, q := range v.Queue {
		if q.Group == "Adults" {
			adultBoutID = q.ID
			break
		}
	}
	if _, err := svc.RequestMatchTransfer(sid, "mv-1", "HT", courtAID, courtBID, []core.EntityID{adultBoutID}, "", ""); err != nil {
		t.Fatalf("move adults to B: %v", err)
	}
	// Set tournament-wide ActiveDivision to Juniors (simulating legacy single-court setting).
	var juniorsDivID core.EntityID
	for _, a := range v.Activities {
		if a.Group == "Juniors" {
			juniorsDivID = a.ID
		}
	}
	v, err = svc.Prepare(sid, "active-division", "ad-1", "", session.PreparationCommand{ActiveDivision: string(juniorsDivID)})
	if err != nil {
		t.Fatalf("active-division: %v", err)
	}

	fresh := map[core.EntityID]session.CourtFreshnessSnapshot{
		courtAID: {Status: "local", LastSeenAt: 1},
		courtBID: {Status: "online", LastSeenAt: 1},
	}

	// Court B display with no per-court division focus must NOT inherit Court A/tournament Juniors focus.
	dtoB := projectPublicDisplayWithScope(v, string(courtBID), "score", fresh, nil)
	if dtoB.ActiveDivisionName != "" {
		t.Fatalf("Court B should not inherit tournament-wide Juniors focus in multi-court mode; got %q", dtoB.ActiveDivisionName)
	}
	if len(dtoB.ReportingOrder) != 1 || dtoB.ReportingOrder[0].Group != "Adults" {
		t.Fatalf("Court B reporting order = %+v, want 1 Adults bout", dtoB.ReportingOrder)
	}

	// Paired Court A TV with explicit per-court Division="Juniors" DOES focus Juniors!
	assignedA := &shsync.DisplayAssignment{
		DisplayID: "tv-a",
		Name:      "Court A TV",
		Config:    shsync.DisplayConfig{Layout: "score", CourtID: courtAID, Division: "Juniors", Style: "modern", LeftSide: "red", ScreenMode: "live"},
	}
	dtoA := projectPublicDisplayWithScope(v, "", "", fresh, assignedA)
	if dtoA.ActiveDivisionName != "Juniors" {
		t.Fatalf("Court A paired TV ActiveDivisionName = %q, want Juniors", dtoA.ActiveDivisionName)
	}
	if len(dtoA.ReportingOrder) != 1 || dtoA.ReportingOrder[0].Group != "Juniors" {
		t.Fatalf("Court A reporting order = %+v, want 1 Juniors bout", dtoA.ReportingOrder)
	}

	// Local Brackets & Pools TV receiving a court focus query param must NOT drop other divisions!
	dtoBracket := projectPublicDisplayWithScope(v, string(courtAID), "bracket", fresh, nil, "Juniors")
	if len(dtoBracket.Divisions) != 2 {
		t.Fatalf("local bracket TV should keep all 2 divisions despite court focus query, got %d", len(dtoBracket.Divisions))
	}

	// Readiness fallback: focusing Court B on Juniors (which has 0 ready bouts on Court B)
	// must fall back cleanly to Court B's ready Adults bout, matching Desk behavior!
	dtoBFallback := projectPublicDisplayWithScope(v, string(courtBID), "score", fresh, nil, "Juniors")
	if len(dtoBFallback.ReportingOrder) != 1 || dtoBFallback.ReportingOrder[0].Group != "Adults" {
		t.Fatalf("Court B fallback reporting order = %+v, want 1 Adults bout", dtoBFallback.ReportingOrder)
	}
}
