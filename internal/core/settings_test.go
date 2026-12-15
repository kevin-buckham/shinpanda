package core

import (
	"crypto/ed25519"
	"crypto/rand"
	"reflect"
	"testing"
)

func newTestKey(t *testing.T) (ed25519.PrivateKey, ed25519.PublicKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return priv, pub
}

func TestOpeningSplitPlanProducesThirteenBouts(t *testing.T) {
	s := FoldTournament(NewLog(nil), "main")
	court := DrawEntityID("", "court", 0, 0)
	div := DrawEntityID(court, "division", 0, 0)
	s.Tournament.ID = court
	s.Courts[court] = Court{ID: court, DeviceID: "main"}
	s.Divisions[div] = Division{ID: div, Name: "Adults", CourtID: court}
	ids := make([]EntityID, 10)
	for i := range ids {
		ids[i] = DrawEntityID(court, "entrant", 0, i)
		s.Competitors[ids[i]] = Competitor{ID: ids[i], Name: Name{Full: "P", Nafuda: "P"}}
	}
	plan := OpeningSplitPlan(div, court, "Adults", "Consolation", "Opening pool", ids)
	for _, st := range plan.Stages {
		s.Stages[st.ID] = st
	}
	for _, p := range plan.Pools {
		s.Pools[p.ID] = p
	}
	for _, m := range plan.Matches {
		s.Matches[m.ID] = Match{ID: m.ID, StageID: m.StageID, PoolID: m.PoolID, CourtID: m.CourtID, Round: m.Round, RedID: m.RedID, WhiteID: m.WhiteID}
	}
	for _, sm := range plan.Schedule {
		s.Schedule[sm.ID] = ScheduledMatch{ScheduledMatchDefinition: sm}
	}
	s.refreshSchedule(EventID{})

	rows := s.DivisionReportingOrder(div)
	if len(rows) != 13 {
		t.Fatalf("expected 13 bouts, got %d", len(rows))
	}
	for i := range 5 {
		if !rows[i].ReadyToCall {
			t.Fatalf("opening bout %d blocked", i)
		}
	}
	if s.Stages[rows[5].StageID].ConsolationOf == "" {
		t.Fatal("opening losers missing from reporting order")
	}
}

func TestTournamentSettingsPreserveFormalDivisionOverrides(t *testing.T) {
	formalSeconds := 300
	s := TournamentState{
		Tournament: Tournament{ID: "00000000-0000-4000-8000-000000000001", Name: "Initial"},
		Divisions: map[EntityID]Division{
			"formal": {ID: "formal", Rules: RuleOverride{DurationSeconds: &formalSeconds}},
			"club":   {ID: "club"},
		},
		Stages: map[EntityID]Stage{
			"s-formal": {ID: "s-formal", DivisionID: "formal", Kind: Elimination},
			"s-club":   {ID: "s-club", DivisionID: "club", Kind: Elimination},
		},
		Courts: map[EntityID]Court{"court": {ID: "court", Name: "Court A"}},
	}
	e := Event{Type: TournamentSettingsChanged, Payload: []byte(`{"name":"Weekend","date":"2026-11-23","timing":{"minutes":3,"budget":60}}`)}
	if err := s.applyTournamentSettings(e); err != nil {
		t.Fatal(err)
	}
	if got := s.effectiveBoutRules(Match{StageID: "s-formal"}).DurationSeconds; got != 300 {
		t.Fatalf("formal duration = %d, want 300", got)
	}
	if got := s.effectiveBoutRules(Match{StageID: "s-club"}).DurationSeconds; got != 180 {
		t.Fatalf("club duration = %d, want 180", got)
	}
}

func TestTournamentSnapshotDeepCopiesAndPreservesHiddenFlags(t *testing.T) {
	mainKey, mainPub := newTestKey(t)
	log := NewLog(KeyRing{"main": mainPub})
	author := NewAuthor("main", mainKey, 0, NewClock(HLC{}))
	add := func(typ EventType, payload any) {
		t.Helper()
		e, err := author.New(typ, payload, "KB", nil, 1000)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := log.Add(e); err != nil {
			t.Fatal(err)
		}
	}
	tid := EntityID("00000000-0000-4000-8000-000000000001")
	cid := EntityID("00000000-0000-4000-8000-000000000002")
	did := EntityID("00000000-0000-4000-8000-000000000003")
	pid := EntityID("00000000-0000-4000-8000-000000000004")
	timing := DefaultTimingBudget()
	add(TournamentCreated, Tournament{ID: tid, Name: "Club", Timing: &timing})
	add(CourtDefined, Court{ID: cid, Name: "Court A", DeviceID: "main"})
	add(DivisionDefined, Division{ID: did, Name: "Adults", CourtID: cid})
	add(CompetitorRegistered, Competitor{ID: pid, Name: Name{Full: "Ada", Nafuda: "Ada"}, ExternalIDs: []ExternalID{{Scheme: "ckf", Value: "1"}}})
	add(CheckIn, CompetitorRef{CompetitorID: pid})
	add(CompetitorWithdrawn, CompetitorRef{CompetitorID: pid})

	r := NewWriteReducer(log, "main")
	snap1, err := r.TournamentSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	if !snap1.Competitors[pid].Withdrawn || !snap1.Competitors[pid].CheckedIn {
		t.Fatalf("lost non-JSON flags: %+v", snap1.Competitors[pid])
	}
	// Mutate every kind of nested structure in snap1 and confirm snap2 is untouched.
	snap1.Tournament.Timing.Minutes = 99
	c := snap1.Competitors[pid]
	c.ExternalIDs[0].Value = "mutated"
	snap1.Competitors[pid] = c
	delete(snap1.Divisions, did)

	snap2, err := r.TournamentSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	if snap2.Tournament.Timing.Minutes != 2 {
		t.Fatalf("timing aliased: %+v", snap2.Tournament.Timing)
	}
	if snap2.Competitors[pid].ExternalIDs[0].Value != "1" {
		t.Fatalf("external IDs aliased: %+v", snap2.Competitors[pid].ExternalIDs)
	}
	if _, ok := snap2.Divisions[did]; !ok {
		t.Fatal("divisions map aliased")
	}
	if reflect.DeepEqual(snap1, snap2) {
		t.Fatal("snapshots should differ after mutation")
	}
}

func TestCompetitorEditedTracksLWWOnGroupAndAvailability(t *testing.T) {
	mainKey, mainPub := newTestKey(t)
	courtKey, courtPub := newTestKey(t)
	log := NewLog(KeyRing{"main": mainPub, "court": courtPub})
	mainAuthor := NewAuthor("main", mainKey, 0, NewClock(HLC{}))
	courtAuthor := NewAuthor("court", courtKey, 0, NewClock(HLC{}))
	add := func(a *Author, typ EventType, payload any, ts int64) {
		t.Helper()
		e, err := a.New(typ, payload, "KB", nil, ts)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := log.Add(e); err != nil {
			t.Fatal(err)
		}
	}
	tid := EntityID("00000000-0000-4000-8000-000000000010")
	cid := EntityID("00000000-0000-4000-8000-000000000011")
	pid := EntityID("00000000-0000-4000-8000-000000000012")
	add(mainAuthor, TournamentCreated, Tournament{ID: tid, Name: "Club"}, 1000)
	add(mainAuthor, CourtDefined, Court{ID: cid, Name: "Court A", DeviceID: "court"}, 1001)
	add(mainAuthor, CompetitorRegistered, Competitor{ID: pid, DivisionGroup: "Juniors", Name: Name{Full: "Ada", Nafuda: "Ada"}}, 1002)
	notReady := true
	groupA, groupB := "Adults", "Open"
	add(mainAuthor, CompetitorEdited, CompetitorPatch{CompetitorID: pid, DivisionGroup: &groupA, NotReady: &notReady}, 2000)
	add(courtAuthor, CompetitorEdited, CompetitorPatch{CompetitorID: pid, DivisionGroup: &groupB}, 3000)

	st := FoldTournament(log, "main")
	if st.Competitors[pid].DivisionGroup != "Open" || !st.Competitors[pid].NotReady {
		t.Fatalf("unexpected competitor state: %+v", st.Competitors[pid])
	}
	if len(st.Diagnostics) == 0 {
		t.Fatal("expected nearby cross-device edit diagnostic for division_group")
	}
}

func TestBoutScoreTotalsAndEventOrder(t *testing.T) {
	r, w := (BoutScore{RedIppon: 1, WhiteIppon: 0, RedHansoku: 3, WhiteHansoku: 2}).Totals()
	if r != 2 || w != 1 {
		t.Fatalf("Totals() = (%d, %d), want (2, 1)", r, w)
	}
	if CompareEventOrder(HLC{Wall: 100, Logical: 0}, EventID{Device: "b", Seq: 1}, HLC{Wall: 200, Logical: 0}, EventID{Device: "a", Seq: 1}) >= 0 {
		t.Fatal("expected earlier HLC to sort first regardless of device or seq")
	}
	if CompareEventOrder(HLC{Wall: 200, Logical: 0}, EventID{Device: "dev-2", Seq: 1}, HLC{Wall: 100, Logical: 0}, EventID{Device: "dev-1", Seq: 99}) <= 0 {
		t.Fatal("expected newer HLC with lower seq (restored backup) to sort after older HLC")
	}
}

func TestOpeningSplitPlanHandlesSmallFieldsWithoutPanic(t *testing.T) {
	court := DrawEntityID("", "court", 0, 0)
	div := DrawEntityID(court, "division", 0, 0)
	for _, n := range []int{0, 1, 2, 3} {
		ids := make([]EntityID, n)
		for i := range ids {
			ids[i] = DrawEntityID(court, "p", 0, i)
		}
		plan := OpeningSplitPlan(div, court, "Adults", "Consolation", "Opening pool", ids)
		if n < 2 && len(plan.Stages) != 0 {
			t.Fatalf("n=%d produced stages: %+v", n, plan.Stages)
		}
	}
}

func TestWithdrawalOnlyExcludesAffectedPoolsAndUpdatesPlayoffRevision(t *testing.T) {
	s := poolTestState("a", "b", "c")
	addPoolTestResult(s, "a", "b", "a", 1, 0)
	addPoolTestResult(s, "b", "c", "b", 1, 0)
	addPoolTestResult(s, "a", "c", "c", 0, 1)
	divID := s.Stages[s.Pools["pool"].StageID].DivisionID

	// Add an elimination stage in the same division with an unfought bout for "a".
	elimStage := EntityID("elim-stage")
	elimMatch := EntityID("elim-match")
	s.Stages[elimStage] = Stage{ID: elimStage, DivisionID: divID, Kind: Elimination, Name: "Main"}
	if s.Schedule == nil {
		s.Schedule = map[EntityID]ScheduledMatch{}
	}
	s.Schedule[elimMatch] = ScheduledMatch{
		ScheduledMatchDefinition: ScheduledMatchDefinition{
			ID: elimMatch, StageID: elimStage, Round: 1, Position: 1,
			Red: ScheduleSlot{CompetitorID: "a"}, White: ScheduleSlot{CompetitorID: "b"},
		},
		BoutParticipants: BoutParticipants{RedID: "a", WhiteID: "b"},
	}
	if s.Competitors == nil {
		s.Competitors = map[EntityID]Competitor{}
	}
	c := s.Competitors["a"]
	c.ID = "a"
	c.Withdrawn = true
	s.Competitors["a"] = c

	revBefore := s.poolRevision("pool")
	pending := s.PendingWithdrawal(divID, "a")
	if len(pending) != 1 || pending[0] != elimMatch {
		t.Fatalf("expected only elim match pending, got %v", pending)
	}
	ev := Event{ID: EventID{"main", 20}, Type: WithdrawalRevised, Payload: []byte(`{"division_id":"` + string(divID) + `","competitor_id":"a","match_ids":["elim-match"]}`)}
	if err := s.applyWithdrawalRevision(ev); err != nil {
		t.Fatal(err)
	}
	if len(s.PoolExclusions["pool"]) != 0 {
		t.Fatalf("completed pool was retroactively excluded: %v", s.PoolExclusions["pool"])
	}
	// Now verify poolRevision changes when an exclusion IS added to the pool.
	s.PoolExclusions = map[EntityID][]EntityID{"pool": {"a"}}
	if s.poolRevision("pool") == revBefore {
		t.Fatal("poolRevision did not reflect PoolExclusions")
	}
}
