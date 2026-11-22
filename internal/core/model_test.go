package core

import (
	"encoding/json"
	"testing"
)

func TestEntityIdentity(t *testing.T) {
	for _, id := range []EntityID{"", "not-an-id", "00000000-0000-0000-0000-000000000000", "ABCDEF00-0000-0000-0000-000000000001"} {
		if id.Valid() {
			t.Errorf("accepted %q", id)
		}
	}
	if !EntityID("00000000-0000-4000-8000-000000000001").Valid() {
		t.Fatal("valid UUID refused")
	}
}

func TestPoolRulesChangePreservesDivisionBoutRules(t *testing.T) {
	const division EntityID = "00000000-0000-4000-8000-000000000001"
	seconds := 60
	s := TournamentState{Divisions: map[EntityID]Division{
		division: {ID: division, Rules: RuleOverride{DurationSeconds: &seconds}},
	}}
	event := Event{Type: DivisionRulesChanged, Payload: json.RawMessage(
		`{"division_id":"00000000-0000-4000-8000-000000000001","pool_rules":{"draw_points":0}}`)}
	if err := s.structure(event); err != nil {
		t.Fatal(err)
	}
	d := s.Divisions[division]
	if d.Rules.DurationSeconds == nil || *d.Rules.DurationSeconds != 60 || d.PoolRules.DrawPoints == nil || *d.PoolRules.DrawPoints != 0 {
		t.Fatalf("division after changing draw points = %+v", d)
	}
}

func TestClubProjectionScopesHistory(t *testing.T) {
	private, pub := logTestKey(1)
	log := NewLog(KeyRing{"main": pub})
	author := NewAuthor("main", private, 0, NewClock(HLC{}))
	add := func(typ EventType, payload any) {
		t.Helper()
		e, err := author.New(typ, payload, "", nil, 12)
		if err != nil {
			t.Fatal(err)
		}
		requireLogAdd(t, log, e, Added)
	}
	club := EntityID("00000000-0000-4000-8000-000000000001")
	member := EntityID("00000000-0000-4000-8000-000000000002")
	session := EntityID("00000000-0000-4000-8000-000000000003")
	add(ClubCreated, Club{ID: club, Name: "Club"})
	add(ClubMemberDefined, ClubMember{ID: member, Name: Name{Full: "玲", Nafuda: "玲"}, Level: "new"})
	add(ClubSessionLinked, ClubSession{TournamentID: session})
	add(CompetitorRegistered, Competitor{ID: member})
	state := FoldClub(log, "main")
	if state.Members[member].Name.Full != "玲" || len(state.Sessions) != 1 || len(state.Diagnostics) != 1 {
		t.Fatalf("%+v", state)
	}
}

func TestPoolCourtAndParticipants(t *testing.T) {
	const (
		stageID EntityID = "00000000-0000-4000-8000-000000000001"
		poolID  EntityID = "00000000-0000-4000-8000-000000000002"
		red     EntityID = "00000000-0000-4000-8000-000000000003"
		white   EntityID = "00000000-0000-4000-8000-000000000004"
		other   EntityID = "00000000-0000-4000-8000-000000000005"
		court   EntityID = "00000000-0000-4000-8000-000000000006"
		matchID EntityID = "00000000-0000-4000-8000-000000000007"
	)
	s := TournamentState{Stages: map[EntityID]Stage{stageID: {ID: stageID, Kind: RoundRobin}}, Courts: map[EntityID]Court{court: {ID: court}}, Competitors: map[EntityID]Competitor{red: {ID: red}, white: {ID: white}, other: {ID: other}}, Pools: map[EntityID]Pool{}, Matches: map[EntityID]Match{}}
	apply := func(typ EventType, p any) error {
		b, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		return s.structure(Event{Type: typ, Payload: b})
	}
	if err := apply(PoolDefined, Pool{ID: poolID, StageID: stageID, CourtID: court, CompetitorIDs: []EntityID{red, white}}); err != nil {
		t.Fatal(err)
	}
	m := MatchDefinition{ID: matchID, StageID: stageID, PoolID: poolID, RedID: red, WhiteID: other}
	if err := apply(MatchDefined, m); err == nil {
		t.Fatal("accepted player from outside pool")
	}
	m.WhiteID = white
	if err := apply(MatchDefined, m); err != nil || s.Matches[matchID].CourtID != court {
		t.Fatalf("match missing pool court: %+v, %v", s.Matches, err)
	}
}

func TestVoidRestoresLiveScore(t *testing.T) {
	const (
		matchID EntityID = "00000000-0000-4000-8000-000000000007"
		court   EntityID = "00000000-0000-4000-8000-000000000006"
		red     EntityID = "00000000-0000-4000-8000-000000000003"
		white   EntityID = "00000000-0000-4000-8000-000000000004"
	)
	for _, live := range []bool{false, true} {
		s := TournamentState{Courts: map[EntityID]Court{court: {ID: court, DeviceID: "owner"}}, Matches: map[EntityID]Match{matchID: {ID: matchID, CourtID: court, RedID: red, WhiteID: white}}}
		seq := uint64(0)
		act := func(author DeviceID, typ EventType, p any, target *EventID) error {
			seq++
			b, err := json.Marshal(p)
			if err != nil {
				t.Fatal(err)
			}
			return s.matchEvent(Event{ID: EventID{author, seq}, Type: typ, Payload: b, Supersedes: target}, "main")
		}
		if live {
			if err := act("owner", PointAwarded, ScoreAction{MatchID: matchID, CompetitorID: white}, nil); err != nil {
				t.Fatal(err)
			}
		}
		payload := ResultPayload{MatchID: matchID, Score: &BoutScore{RedIppon: 2}, Outcome: RecordedOutcome{Kind: OutcomePoints}}
		if err := act("foreign", MatchEnded, payload, nil); err == nil {
			t.Fatal("non-owner recorded a result")
		}
		if err := act("owner", MatchEnded, payload, nil); err != nil {
			t.Fatal(err)
		}
		result := s.Matches[matchID].ResultEvent
		stale := EventID{"owner", 99}
		if err := act("main", ResultVoided, MatchRef{matchID}, &stale); err == nil {
			t.Fatal("stale correction accepted")
		}
		if err := act("main", ResultVoided, MatchRef{matchID}, &result); err != nil {
			t.Fatal(err)
		}
		score := s.Matches[matchID].Score
		if score.RedIppon != 0 || live != (score.WhiteIppon == 1) {
			t.Fatalf("void retained incorrect score %+v", score)
		}
	}
}

func TestRosterAndStructureAuthority(t *testing.T) {
	const (
		court EntityID = "00000000-0000-4000-8000-000000000001"
		red   EntityID = "00000000-0000-4000-8000-000000000002"
	)
	s := TournamentState{Tournament: Tournament{ID: court}, Courts: map[EntityID]Court{court: {ID: court, DeviceID: "owner"}}, Competitors: map[EntityID]Competitor{red: {ID: red, Name: Name{Full: "X", Nafuda: "Y"}}}}
	history := fieldHistory{}
	seq := uint64(0)
	apply := func(author DeviceID, typ EventType, p any) error {
		seq++
		b, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		return s.apply(Event{ID: EventID{author, seq}, Type: typ, Payload: b, HLC: HLC{Wall: 100}}, "main", history)
	}
	spoof := Court{ID: court, Name: "Replacement", DeviceID: "other"}
	for _, device := range []DeviceID{"other", "owner", "main"} {
		if err := apply(device, CourtDefined, spoof); err == nil {
			t.Fatalf("%s redefined existing court", device)
		}
	}
	rank := "new rank"
	if err := apply("owner", CompetitorEdited, CompetitorPatch{CompetitorID: red, Rank: &rank}); err == nil {
		t.Fatal("court changed rank")
	}
	if err := apply("owner", CompetitorWithdrawn, CompetitorRef{red}); err == nil {
		t.Fatal("court withdrew player")
	}
	full, nafuda, final := "玲 花", "花", "苑 花"
	for _, step := range []struct {
		by    DeviceID
		patch CompetitorPatch
	}{
		{"owner", CompetitorPatch{CompetitorID: red, Full: &full}},
		{"main", CompetitorPatch{CompetitorID: red, Nafuda: &nafuda}},
		{"main", CompetitorPatch{CompetitorID: red, Full: &final}},
	} {
		if err := apply(step.by, CompetitorEdited, step.patch); err != nil {
			t.Fatal(err)
		}
	}
	if got := s.Competitors[red].Name; got.Full != final || got.Nafuda != nafuda || len(s.Diagnostics) != 1 {
		t.Fatalf("name %+v; warnings %+v", got, s.Diagnostics)
	}
}

func TestRuleSnapshotAtStartOrFinalEntry(t *testing.T) {
	const (
		stage     EntityID = "00000000-0000-4000-8000-000000000001"
		division  EntityID = "00000000-0000-4000-8000-000000000002"
		court     EntityID = "00000000-0000-4000-8000-000000000003"
		started   EntityID = "00000000-0000-4000-8000-000000000004"
		unstarted EntityID = "00000000-0000-4000-8000-000000000005"
		red       EntityID = "00000000-0000-4000-8000-000000000006"
		white     EntityID = "00000000-0000-4000-8000-000000000007"
	)
	s := TournamentState{Tournament: Tournament{ID: division}, Divisions: map[EntityID]Division{division: {ID: division}}, Courts: map[EntityID]Court{court: {ID: court, DeviceID: "owner"}}, Stages: map[EntityID]Stage{stage: {ID: stage, DivisionID: division}}, Matches: map[EntityID]Match{}}
	for _, id := range []EntityID{started, unstarted} {
		s.Matches[id] = Match{ID: id, Round: 1, StageID: stage, CourtID: court, RedID: red, WhiteID: white}
	}
	seq := uint64(0)
	apply := func(device DeviceID, typ EventType, p any, supersedes *EventID) error {
		seq++
		b, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		return s.apply(Event{ID: EventID{device, seq}, Type: typ, Payload: b, Supersedes: supersedes}, "main", nil)
	}
	if err := apply("owner", MatchStarted, MatchRef{started}, nil); err != nil {
		t.Fatal(err)
	}
	old := s.Matches[started].Rules.DurationSeconds
	newLength := old + 60
	if err := apply("main", StageRulesChanged, StageRuleChange{StageID: stage, Round: 1, Rules: RuleOverride{DurationSeconds: &newLength}}, nil); err != nil {
		t.Fatal(err)
	}
	for _, id := range []EntityID{started, unstarted} {
		if err := apply("owner", MatchEnded, ResultPayload{MatchID: id, Score: &BoutScore{RedIppon: 1}, Outcome: RecordedOutcome{Kind: OutcomePoints}}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if s.Matches[started].Rules.DurationSeconds != old || s.Matches[unstarted].Rules.DurationSeconds != newLength {
		t.Fatal("match rules did not follow start time")
	}
	target := s.Matches[started].ResultEvent
	if err := apply("main", ResultVoided, MatchRef{unstarted}, &target); err == nil {
		t.Fatal("cross-match correction applied")
	}
}

func TestTournamentOfficialRecordDefaultsToPaper(t *testing.T) {
	for _, tc := range []struct {
		setting string
		want    RecordOfAuthority
		invalid bool
	}{
		{"", PaperRecord, false}, {"paper", PaperRecord, false}, {"electronic", ElectronicRecord, false}, {"unknown", "", true},
	} {
		var s TournamentState
		p, err := json.Marshal(Tournament{ID: "00000000-0000-4000-8000-000000000001", Name: "Open", OfficialRecord: RecordOfAuthority(tc.setting)})
		if err != nil {
			t.Fatal(err)
		}
		err = s.structure(Event{Type: TournamentCreated, Payload: p})
		if (err != nil) != tc.invalid || s.Tournament.OfficialRecord != tc.want {
			t.Fatalf("setting %q yielded %q, %v", tc.setting, s.Tournament.OfficialRecord, err)
		}
	}
}
