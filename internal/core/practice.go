package core

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// PracticeTiming holds the organizer's one-court budget in whole minutes.
type PracticeTiming struct {
	Minutes    int `json:"minutes"`
	Change     int `json:"change"`
	Setup      int `json:"setup"`
	Rotations  int `json:"rotations"`
	Delays     int `json:"delays"`
	Discussion int `json:"discussion"`
	Budget     int `json:"budget"`
}

// ClubTiming returns the saved session budget or the one-court practice defaults.
func (s TournamentState) ClubTiming() PracticeTiming {
	if s.PracticeTiming != nil {
		return *s.PracticeTiming
	}
	return PracticeTiming{Minutes: 2, Change: 1, Setup: 15, Rotations: 10, Delays: 10, Discussion: 10, Budget: 120}
}

// PracticeEntry identifies the person independently of the editable display name.
type PracticeEntry struct {
	ID     EntityID `json:"id"`
	Name   string   `json:"name"`
	Group  string   `json:"group"`
	Dojo   string   `json:"dojo"`
	DojoID EntityID `json:"dojoID,omitempty"`
	Status string   `json:"status"`
}

// PracticeRoster records one atomic paste or attributed roster edit.
type PracticeRoster struct {
	New     bool            `json:"new"`
	Entries []PracticeEntry `json:"entries"`
}

// PracticeActivity freezes the entrant IDs and court at the time the draw was accepted.
type PracticeActivity struct {
	ID        EntityID   `json:"id"`
	CourtID   EntityID   `json:"courtID"`
	Group     string     `json:"group"`
	Format    string     `json:"format"`
	Entrants  []EntityID `json:"entrants"`
	WhiteLine []EntityID `json:"whiteLine,omitempty"`
}

func (s *TournamentState) practiceEvent(e Event) error {
	//exhaustive:ignore
	switch e.Type {
	case PracticeAbsenceApplied:
		return s.applyAbsence(e)
	case PracticePoolRanked:
		p, err := decode[PracticePoolPlacement](e)
		if err != nil {
			return err
		}
		return s.recordPoolPlacement(e, p)
	case PracticeTimingChanged:
		t, err := decode[PracticeTiming](e)
		if err != nil {
			return err
		}
		if min(t.Minutes, t.Budget) < 1 || min(t.Change, t.Setup, t.Rotations, t.Delays, t.Discussion) < 0 || max(t.Minutes, t.Budget, t.Change, t.Setup, t.Rotations, t.Delays, t.Discussion) > 1440 {
			return errors.New("enter valid timing in minutes")
		}
		s.PracticeTiming = &t
		duration := t.Minutes * 60
		for id, d := range s.Divisions {
			d.Rules.DurationSeconds = &duration
			s.Divisions[id] = d
		}
	case PracticeActivityPrepared:
		a, err := decode[PracticeActivity](e)
		if err != nil {
			return err
		}
		return s.preparePractice(a)
	case PracticeRosterChanged:
		p, err := decode[PracticeRoster](e)
		if err != nil {
			return err
		}
		return s.changePracticeRoster(p)
	default:
		return errors.New("unrecognized practice edit")
	}
	return nil
}

func (s *TournamentState) changePracticeRoster(p PracticeRoster) error {
	if len(p.Entries) == 0 {
		return errors.New("enter at least one name")
	}
	seen := map[EntityID]bool{}
	dojos := map[EntityID]string{}
	for _, r := range p.Entries {
		_, exists := s.Competitors[r.ID]
		if !r.ID.Valid() || seen[r.ID] || exists == p.New || strings.TrimSpace(r.Name) == "" || strings.TrimSpace(r.Group) == "" {
			return errors.New("invalid or duplicate roster entry")
		}
		if r.Status != "ready" && r.Status != "waiting" && r.Status != "withdrawn" {
			return errors.New("choose an attendance status")
		}
		if (r.Dojo == "") != (r.DojoID == "") || (r.Dojo != "" && (!r.DojoID.Valid() || (s.Dojos[r.DojoID].ID != "" && s.Dojos[r.DojoID].Name != r.Dojo) || (dojos[r.DojoID] != "" && dojos[r.DojoID] != r.Dojo))) {
			return errors.New("invalid dojo")
		}
		dojos[r.DojoID] = r.Dojo
		seen[r.ID] = true
	}
	for _, r := range p.Entries {
		c := s.Competitors[r.ID]
		if p.New {
			c.PracticeOrder = len(s.Competitors) + 1
		}
		c.ID = r.ID
		if c.Name.Nafuda == "" || c.Name.Nafuda == c.Name.Full {
			c.Name.Nafuda = r.Name
		}
		c.Name.Full = r.Name
		c.PracticeGroup = r.Group
		c.NotReady = r.Status == "waiting"
		c.Withdrawn = r.Status == "withdrawn"
		c.DojoID = r.DojoID
		if r.DojoID != "" {
			s.Dojos[r.DojoID] = Dojo{ID: r.DojoID, Name: r.Dojo}
		}
		s.Competitors[c.ID] = c
	}
	return nil
}

func (s *TournamentState) preparePractice(a PracticeActivity) error {
	if !a.ID.Valid() || strings.TrimSpace(a.Group) == "" || s.Divisions[a.ID].ID != "" || s.Courts[a.CourtID].ID == "" {
		return errors.New("invalid activity or court")
	}
	if len(a.Entrants) < 2 || (a.Format != "team" && !s.validRoster(a.Entrants)) {
		return errors.New("activity needs registered entrants")
	}
	for _, id := range append(slices.Clone(a.Entrants), a.WhiteLine...) {
		if s.Competitors[id].ID == "" || s.Competitors[id].Withdrawn {
			return errors.New("withdrawn entrant in activity")
		}
	}
	for _, old := range s.PracticeActivities {
		if a.Group == old.Group {
			return errors.New("this group already has a prepared draw")
		}
	}
	kind := Elimination
	switch a.Format {
	case "round-robin":
		kind = RoundRobin
	case "single", "opening-split":
	case "team":
		kind = TeamActivity
		if len(a.Entrants) != 5 || len(a.WhiteLine) != 5 {
			return errors.New("select five players per side")
		}
		for _, w := range a.WhiteLine {
			if slices.Contains(a.Entrants, w) {
				return errors.New("a competitor can appear on only one side of an encounter")
			}
		}
	default:
		return errors.New("unknown practice format")
	}
	if a.Format != "team" && len(a.WhiteLine) > 0 {
		return errors.New("unexpected team lineup")
	}
	// Generate new entities in isolation so a colliding ID cannot partially publish a draw.
	tmp := TournamentState{Stages: map[EntityID]Stage{}, Pools: map[EntityID]Pool{}, Matches: map[EntityID]Match{}, Schedule: map[EntityID]ScheduledMatch{}}
	stage := drawEntityID(a.ID, "main", 0, 0)
	tmp.Stages[stage] = Stage{ID: stage, DivisionID: a.ID, Name: a.Group, Kind: kind, CompetitorIDs: slices.Clone(a.Entrants)}
	pool := func(id EntityID, field []EntityID) EntityID {
		p := Pool{ID: drawEntityID(id, "pool", 0, 0), StageID: id, CourtID: a.CourtID, CompetitorIDs: field}
		tmp.Pools[p.ID] = p
		for _, m := range poolDrawMatches(p) {
			tmp.setMatch(m)
		}
		return p.ID
	}
	add := func(id EntityID, round, pos int, red, white ScheduleSlot) EntityID {
		mid := drawEntityID(id, "match", round, pos)
		tmp.Schedule[mid] = ScheduledMatch{ScheduledMatchDefinition: ScheduledMatchDefinition{ID: mid, StageID: id, CourtID: a.CourtID, Round: round, Position: pos, Red: red, White: white}}
		return mid
	}
	ladder := func(id EntityID, round int, field []ScheduleSlot) {
		if len(field) < 2 {
			return
		}
		seeds := seedPositions(len(field))
		slots := make([]ScheduleSlot, len(seeds))
		for i, n := range seeds {
			if n <= len(field) {
				slots[i] = field[n-1]
			}
		}
		for len(slots) > 1 {
			next := make([]ScheduleSlot, len(slots)/2)
			for i := range next {
				r, w := slots[2*i], slots[2*i+1]
				switch {
				case r == (ScheduleSlot{}):
					next[i] = w
				case w == (ScheduleSlot{}):
					next[i] = r
				default:
					next[i] = ScheduleSlot{WinnerOf: add(id, round, i+1, r, w)}
				}
			}
			slots = next
			round++
		}
	}
	var direct []ScheduleSlot
	for _, id := range a.Entrants {
		direct = append(direct, ScheduleSlot{CompetitorID: id})
	}
	switch a.Format {
	case "round-robin":
		pool(stage, a.Entrants)
	case "single":
		for _, m := range eliminationDraw(stage, a.CourtID, a.Entrants) {
			tmp.Schedule[m.ID] = ScheduledMatch{ScheduledMatchDefinition: m}
		}
	case "team":
		st := tmp.Stages[stage]
		st.CompetitorIDs = append(st.CompetitorIDs, a.WhiteLine...)
		tmp.Stages[stage] = st
		for i, id := range a.WhiteLine {
			add(stage, 1, i+1, direct[i], ScheduleSlot{CompetitorID: id})
		}
	case "opening-split":
		cons := drawEntityID(a.ID, "consolation", 0, 0)
		tmp.Stages[cons] = Stage{ID: cons, DivisionID: a.ID, Name: "Consolation", Kind: Elimination, ConsolationOf: stage}
		var upper, lower []ScheduleSlot
		paired := len(direct)
		if paired%2 == 1 {
			paired -= 3
		}
		for i := 0; i < paired; i += 2 {
			id := add(stage, 1, i/2+1, direct[i], direct[i+1])
			upper = append(upper, ScheduleSlot{WinnerOf: id})
			lower = append(lower, ScheduleSlot{FirstLossOf: id})
		}
		if paired < len(direct) {
			id := drawEntityID(a.ID, "opening-pool", 0, 0)
			tmp.Stages[id] = Stage{ID: id, DivisionID: a.ID, Name: "Opening pool", Kind: RoundRobin, Rules: RuleOverride{Tie: &TiePolicy{AllowHikiwake: true, AfterEncho: OutcomeHikiwake}}, CompetitorIDs: a.Entrants[paired:]}
			pid := pool(id, a.Entrants[paired:])
			upper = append(upper, ScheduleSlot{PoolID: pid, Rank: 1})
			for _, rank := range []int{2, 3} {
				lower = append(lower, ScheduleSlot{PoolID: pid, Rank: rank})
			}
		}
		ladder(cons, 1, lower)
		ladder(stage, 2, upper)
	}
	for id := range tmp.Stages {
		if s.Stages[id].ID != "" {
			return fmt.Errorf("stage %s already exists", id)
		}
	}
	for id := range tmp.Pools {
		if s.Pools[id].ID != "" {
			return fmt.Errorf("pool %s already exists", id)
		}
	}
	for id := range tmp.Schedule {
		if s.matchIDUsed(id) {
			return errors.New("bout already exists")
		}
	}
	for id := range tmp.Matches {
		if s.matchIDUsed(id) {
			return errors.New("bout already exists")
		}
	}
	sec := s.ClubTiming().Minutes * 60
	div := Division{ID: a.ID, Name: a.Group, CourtID: a.CourtID, Rules: RuleOverride{DurationSeconds: &sec}}
	if a.Format == "round-robin" || a.Format == "team" {
		div.Rules.Tie = &TiePolicy{AllowHikiwake: true, AfterEncho: OutcomeHikiwake}
	}
	s.Divisions[a.ID] = div
	for id, st := range tmp.Stages {
		s.Stages[id] = st
	}
	for id, p := range tmp.Pools {
		s.Pools[id] = p
	}
	for id, m := range tmp.Schedule {
		s.Schedule[id] = m
	}
	for _, m := range tmp.Matches {
		s.setMatch(m)
	}
	s.PracticeActivities = append(s.PracticeActivities, a)
	s.refreshSchedule(EventID{})
	return nil
}
