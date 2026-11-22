package core

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
)

func lateID(i int) EntityID { return EntityID(fmt.Sprintf("00000000-0000-4000-8000-%012d", i)) }
func lateFixture(kind StageKind) TournamentState {
	stage, court := lateID(10), lateID(11)
	s := TournamentState{Competitors: map[EntityID]Competitor{}, Stages: map[EntityID]Stage{stage: {ID: stage, Kind: kind, DivisionID: lateID(12)}}, Courts: map[EntityID]Court{court: {ID: court}}, Divisions: map[EntityID]Division{lateID(12): {ID: lateID(12), CourtID: court}}, Matches: map[EntityID]Match{}, Schedule: map[EntityID]ScheduledMatch{}, Pools: map[EntityID]Pool{}}
	for i := 1; i <= 6; i++ {
		id := lateID(i)
		s.Competitors[id] = Competitor{ID: id}
	}
	return s
}
func acceptLate(s *TournamentState, p LatePlacement) error {
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return s.placeLate(Event{ID: EventID{"main", 2}, Payload: raw})
}
func TestLatePoolPlacementAndQueue(t *testing.T) {
	s := lateFixture(RoundRobin)
	stage, id := lateID(10), lateID(6)
	for i, members := range [][]EntityID{{lateID(1), lateID(2), lateID(3)}, {lateID(4), lateID(5)}} {
		pool := lateID(20 + i)
		s.Pools[pool] = Pool{ID: pool, StageID: stage, CompetitorIDs: members}
	}
	options := s.LateOptions(stage, id)
	if len(options) < 2 || options[0].PoolID != lateID(21) {
		t.Fatalf("options %v", options)
	}
	p := LatePlacement{LateOption: options[0], NewMatchIDs: []EntityID{lateID(41), lateID(41)}}
	if acceptLate(&s, p) == nil || len(s.Matches) != 0 || len(s.Pools[lateID(21)].CompetitorIDs) != 2 {
		t.Fatal("partial invalid placement")
	}
	p.NewMatchIDs[1] = lateID(42)
	if err := acceptLate(&s, p); err != nil {
		t.Fatal(err)
	}
	if len(s.Matches) != 2 || s.Matches[lateID(42)].WhiteID != lateID(5) || len(s.LateOptions(stage, id)) != 0 {
		t.Fatal("pool pairing or duplicate insertion")
	}
	c := s.Competitors[id]
	c.ExpectedLate = true
	s.Competitors[id] = c
	old := lateID(30)
	s.Matches[old] = Match{ID: old, StageID: stage, RedID: lateID(1), WhiteID: lateID(2)}
	if got := s.StageQueue(stage); !slices.Equal(got, []EntityID{old, lateID(41), lateID(42)}) {
		t.Fatalf("queue %v", got)
	}
}
func TestLateBracketProtectsCalledDownstream(t *testing.T) {
	s := lateFixture(Elimination)
	stage, id := lateID(10), lateID(6)
	add := func(n int, red, white ScheduleSlot) {
		key := lateID(n)
		s.Schedule[key] = ScheduledMatch{ScheduledMatchDefinition: ScheduledMatchDefinition{ID: key, StageID: stage, CourtID: lateID(11), Round: 1, Red: red, White: white}}
	}
	add(20, ScheduleSlot{CompetitorID: lateID(1)}, ScheduleSlot{Bye: true})
	add(21, ScheduleSlot{WinnerOf: lateID(20)}, ScheduleSlot{CompetitorID: lateID(2)})
	options := s.LateOptions(stage, id)
	if len(options) == 0 || options[0].Kind != LateBye {
		t.Fatalf("options %v", options)
	}
	p := LatePlacement{LateOption: options[0]}
	m := s.Schedule[lateID(21)]
	m.Called = true
	s.Schedule[m.ID] = m
	if acceptLate(&s, p) == nil {
		t.Fatal("changed a called downstream bout")
	}
	m.Called = false
	s.Schedule[m.ID] = m
	if err := acceptLate(&s, p); err != nil || s.Schedule[lateID(20)].WhiteID != id {
		t.Fatalf("bye %v", err)
	}
	options = s.LateOptions(stage, lateID(5))
	p = LatePlacement{LateOption: options[0], NewMatchIDs: []EntityID{lateID(40)}}
	if p.Kind != LatePlayIn {
		t.Fatalf("play-in options %v", options)
	}
	if err := acceptLate(&s, p); err != nil {
		t.Fatal(err)
	}
	if s.Schedule[p.MatchID].Red.WinnerOf != lateID(40) || s.Schedule[lateID(40)].RedID != p.OpponentID {
		t.Fatal("play-in did not feed original slot")
	}
}

func TestLateFallbackPersistsDestination(t *testing.T) {
	for _, kind := range []LateKind{LateConsolation, LateFriendly} {
		t.Run(string(kind), func(t *testing.T) {
			s := lateFixture(Elimination)
			source, consolation, entrant := lateID(10), lateID(14), lateID(6)
			s.Stages[consolation] = Stage{ID: consolation, DivisionID: lateID(12), Kind: Elimination}
			options := s.LateOptions(source, entrant)
			if len(options) != 2 || options[0].Kind != LateConsolation || options[1].Kind != LateFriendly {
				t.Fatalf("fallback options %v", options)
			}
			p := LatePlacement{LateOption: options[0], DestinationID: consolation}
			if kind == LateFriendly {
				p.LateOption = options[1]
				p.DestinationID = lateID(15)
				p.FriendlyOpponentID = lateID(1)
				p.NewMatchIDs = []EntityID{lateID(28)}
			}
			if err := acceptLate(&s, p); err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(s.Stages[p.DestinationID].CompetitorIDs, entrant) || len(s.LatePlacements) != 1 || len(s.Stages[source].CompetitorIDs) != 0 {
				t.Fatal("wrong destination roster")
			}
			if kind == LateFriendly && s.Matches[lateID(28)].StageID != p.DestinationID {
				t.Fatal("missing friendly bout")
			}
		})
	}
}
func TestExpectedLateReturnsToOrderAfterCheckIn(t *testing.T) {
	s := lateFixture(RoundRobin)
	stage, entrant := lateID(10), lateID(1)
	s.Matches[lateID(20)] = Match{ID: lateID(20), StageID: stage, Round: 1, RedID: entrant, WhiteID: lateID(2)}
	s.Matches[lateID(21)] = Match{ID: lateID(21), StageID: stage, Round: 2, RedID: lateID(3), WhiteID: lateID(4)}
	c := s.Competitors[entrant]
	c.ExpectedLate = true
	s.Competitors[entrant] = c
	if got := s.StageQueue(stage); !slices.Equal(got, []EntityID{lateID(21), lateID(20)}) {
		t.Fatalf("absent %v", got)
	}
	raw, _ := json.Marshal(CompetitorRef{CompetitorID: entrant})
	if err := s.roster(Event{Type: CheckIn, Payload: raw}, nil, "main"); err != nil {
		t.Fatal(err)
	}
	if got := s.StageQueue(stage); !slices.Equal(got, []EntityID{lateID(20), lateID(21)}) {
		t.Fatalf("present %v", got)
	}
}

func TestLateGroupPoolIsAtomic(t *testing.T) {
	s := lateFixture(RoundRobin)
	stage := lateID(10)
	group := []EntityID{lateID(1), lateID(2), lateID(3)}
	p, err := s.LateGroupPool(stage, lateID(20), group)
	if err != nil {
		t.Fatal(err)
	}
	stale := p
	stale.AdditionalCompetitors = []EntityID{lateID(2), lateID(2)}
	if err := acceptLate(&s, stale); err == nil || len(s.Matches) != 0 {
		t.Fatal("accepted invalid group")
	}
	if err := acceptLate(&s, p); err != nil {
		t.Fatal(err)
	}
	if len(s.Matches) != 3 || !slices.Equal(s.Pools[lateID(20)].CompetitorIDs, group) || len(s.StageQueue(stage)) != 3 {
		t.Fatal("group pool missing pairings")
	}
	if _, err := s.LateGroupPool(stage, lateID(21), group); err == nil {
		t.Fatal("double assigned group")
	}
}

func TestLateByeUsesAvailableFeedOpponent(t *testing.T) {
	s := lateFixture(Elimination)
	stage, pool, match := lateID(10), lateID(20), lateID(21)
	entrant, holder := lateID(6), lateID(1)
	poolStage := lateID(30)
	s.Stages[poolStage] = Stage{ID: poolStage, Kind: RoundRobin, DivisionID: lateID(12)}
	s.Pools[pool] = Pool{ID: pool, StageID: poolStage, CompetitorIDs: []EntityID{holder}}
	s.Schedule[match] = ScheduledMatch{ScheduledMatchDefinition: ScheduledMatchDefinition{ID: match, StageID: stage, Red: ScheduleSlot{PoolID: pool, Rank: 1}, White: ScheduleSlot{Bye: true}}}
	s.refreshSchedule(EventID{})
	options := s.LateOptions(stage, entrant)
	if len(options) == 0 || options[0].Kind != LateBye || options[0].OpponentID != holder {
		t.Fatalf("missing bye against resolved pool winner: %v", options)
	}
	c := s.Competitors[holder]
	c.Withdrawn = true
	s.Competitors[holder] = c
	if err := acceptLate(&s, LatePlacement{LateOption: options[0]}); err == nil {
		t.Fatal("accepted a bye proposal after the opponent withdrew")
	}
}

func TestLatePlayInSkipsUnavailableOpponent(t *testing.T) {
	s := lateFixture(Elimination)
	stage, match := lateID(10), lateID(20)
	red, white := lateID(1), lateID(2)
	s.Schedule[match] = ScheduledMatch{ScheduledMatchDefinition: ScheduledMatchDefinition{ID: match, StageID: stage, Red: ScheduleSlot{CompetitorID: red}, White: ScheduleSlot{CompetitorID: white}}}
	c := s.Competitors[red]
	c.Withdrawn = true
	s.Competitors[red] = c
	for _, o := range s.LateOptions(stage, lateID(6)) {
		if o.Kind == LatePlayIn && o.OpponentID == red {
			t.Fatal("proposed a play-in against a withdrawn competitor")
		}
	}
}
