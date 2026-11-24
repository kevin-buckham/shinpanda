package core

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// PracticeSettings records the organizer's session and single-court settings.
type PracticeSettings struct {
	PracticeSettingsSnapshot
	QuickDivisionID EntityID                  `json:"quickDivisionID,omitempty"`
	CourtID         EntityID                  `json:"courtID"`
	InitialDate     string                    `json:"initialDate,omitempty"`
	Expected        *PracticeSettingsSnapshot `json:"expectedSettings,omitempty"`
}

// PracticeSettingsSnapshot contains all editable settings displayed together.
type PracticeSettingsSnapshot struct {
	PracticeDisplay
	Name   string         `json:"name"`
	Date   string         `json:"date"`
	Court  string         `json:"court"`
	Timing PracticeTiming `json:"timing"`
}

// PracticeDisplay records organizer-selected presentation for the whole tournament.
// Omitted fields in historical events preserve the current preference.
type PracticeDisplay struct {
	NameOrder    string `json:"nameOrder,omitempty"`
	MarkNotation string `json:"markNotation,omitempty"`
}

// ClubDisplay returns the session's effective name order and scorecard notation.
func (s TournamentState) ClubDisplay() PracticeDisplay {
	d := s.PracticeDisplay
	if d.NameOrder == "" {
		d.NameOrder = "as-written"
	}
	if d.MarkNotation == "" {
		d.MarkNotation = "latin"
	}
	return d
}

// FormatName uses the selected order when both name parts are known.
func (d PracticeDisplay) FormatName(n Name) string {
	if n.Given != "" && n.Family != "" {
		switch d.NameOrder {
		case "given-first":
			return n.Given + " " + n.Family
		case "family-first":
			return n.Family + " " + n.Given
		}
	}
	return n.Full
}

// PracticeDivision configures an individual group before or after preparing a draw.
type PracticeDivision struct {
	Group   string `json:"group"`
	Format  string `json:"format,omitempty"` // Planned individual draw, until the draw is prepared.
	Minutes int    `json:"minutes"`          // Zero uses the session default.
}

// PracticeDivisionEdit records whether the organizer is adding a new group.
type PracticeDivisionEdit struct {
	PracticeDivision
	New bool `json:"new,omitempty"`
}

func (s TournamentState) validateDivisionName(p PracticeDivisionEdit) error {
	if strings.EqualFold(p.Group, "Team 1") || strings.EqualFold(p.Group, "Team 2") {
		return errors.New("this name is reserved for team training")
	}
	collides := func(name string) bool { return strings.EqualFold(name, p.Group) && (p.New || name != p.Group) }
	if collides("Juniors") || collides("Adults") {
		return errors.New("a division already uses this name")
	}
	for _, d := range s.PracticeDivisions {
		if collides(d.Group) {
			return errors.New("a division already uses this name")
		}
	}
	for _, c := range s.Competitors {
		if collides(c.PracticeGroup) {
			return errors.New("a division already uses this name")
		}
	}
	for _, a := range s.PracticeActivities {
		if collides(a.Group) {
			return errors.New("a division already uses this name")
		}
	}
	return nil
}

// BoutMinutes gives the effective bout duration for a practice group.
func (s TournamentState) BoutMinutes(group string) int {
	for _, d := range s.PracticeDivisions {
		if d.Group == group && d.Minutes > 0 {
			return d.Minutes
		}
	}
	return s.ClubTiming().Minutes
}

func (s *TournamentState) setDivisionMinutes(id EntityID, minutes int) {
	if d, ok := s.Divisions[id]; ok {
		seconds := minutes * 60
		d.Rules.DurationSeconds = &seconds
		s.Divisions[id] = d
	}
}

func (s *TournamentState) setPracticeTiming(t PracticeTiming, quickDivision EntityID, legacy bool) error {
	if min(t.Minutes, t.Budget) < 1 || min(t.Change, t.Setup, t.Rotations, t.Delays, t.Discussion) < 0 || max(t.Minutes, t.Budget, t.Change, t.Setup, t.Rotations, t.Delays, t.Discussion) > 1440 {
		return errors.New("enter valid timing in minutes")
	}
	previous := s.ClubTiming()
	s.PracticeTiming = &t
	if !legacy && previous.Minutes == t.Minutes {
		return nil
	}
	if legacy {
		// Historical timing events assigned a default to every division.
		for id := range s.Divisions {
			s.setDivisionMinutes(id, t.Minutes)
		}
	} else {
		s.setDivisionMinutes(quickDivision, t.Minutes)
	}
	for _, a := range s.PracticeActivities {
		s.setDivisionMinutes(a.ID, s.BoutMinutes(a.Group))
	}
	return nil
}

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
	DisplayName string   `json:"displayName,omitempty"` // Derived for session views.
	Given       *string  `json:"given,omitempty"`
	Family      *string  `json:"family,omitempty"`
	ID          EntityID `json:"id"`
	Name        string   `json:"name"`
	Group       string   `json:"group"`
	Dojo        string   `json:"dojo"`
	DojoID      EntityID `json:"dojoID,omitempty"`
	Status      string   `json:"status"`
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
		return s.setPracticeTiming(t, "", true)
	case PracticeSettingsChanged:
		p, err := decode[PracticeSettings](e)
		if err != nil {
			return err
		}
		court := s.Courts[p.CourtID]
		if _, err := time.Parse(time.DateOnly, p.Date); err != nil || strings.TrimSpace(p.Name) == "" || strings.TrimSpace(p.Court) == "" || court.ID == "" {
			return errors.New("enter a session name, date and court")
		}
		if p.Expected != nil {
			date := s.PracticeDate
			if date == "" {
				date = p.InitialDate
			}
			current := PracticeSettingsSnapshot{Name: s.Tournament.Name, Date: date, Court: court.Name, Timing: s.ClubTiming()}
			// A legacy settings form only compares the fields it displayed.
			display := s.ClubDisplay()
			if p.Expected.NameOrder != "" || p.NameOrder != "" {
				current.NameOrder = display.NameOrder
			}
			if p.Expected.MarkNotation != "" || p.MarkNotation != "" {
				current.MarkNotation = display.MarkNotation
			}
			if *p.Expected != current {
				return errors.New("settings changed in another window; reload the page and reopen Session settings")
			}
		}
		if p.NameOrder != "" && p.NameOrder != "as-written" && p.NameOrder != "given-first" && p.NameOrder != "family-first" {
			return errors.New("choose a valid name order")
		}
		if p.MarkNotation != "" && p.MarkNotation != "latin" && p.MarkNotation != "kana" {
			return errors.New("choose a valid scorecard notation")
		}
		if err := s.setPracticeTiming(p.Timing, p.QuickDivisionID, false); err != nil {
			return err
		}
		if p.NameOrder != "" {
			s.PracticeDisplay.NameOrder = p.NameOrder
		}
		if p.MarkNotation != "" {
			s.PracticeDisplay.MarkNotation = p.MarkNotation
		}
		s.Tournament.Name = p.Name
		s.PracticeDate = p.Date
		court.Name = p.Court
		s.Courts[court.ID] = court
	case PracticeDivisionChanged:
		p, err := decode[PracticeDivisionEdit](e)
		if err != nil {
			return err
		}
		if p.Group == "" || p.Group != strings.TrimSpace(p.Group) || p.Minutes < 0 || p.Minutes > 1440 {
			return errors.New("enter a division name and valid duration")
		}
		if err := s.validateDivisionName(p); err != nil {
			return err
		}
		i := slices.IndexFunc(s.PracticeDivisions, func(d PracticeDivision) bool { return d.Group == p.Group })
		division := PracticeDivision{Group: p.Group}
		if i >= 0 {
			division = s.PracticeDivisions[i]
		}
		if p.Format != "" {
			switch p.Format {
			case "round-robin", "opening-split", "single":
			default:
				return errors.New("choose an individual draw format")
			}
			if slices.ContainsFunc(s.PracticeActivities, func(a PracticeActivity) bool { return a.Group == p.Group }) {
				return errors.New("this division already has a draw")
			}
			division.Format = p.Format
		} else {
			division.Minutes = p.Minutes
		}
		if i < 0 {
			s.PracticeDivisions = append(s.PracticeDivisions, division)
		} else {
			s.PracticeDivisions[i] = division
		}
		if p.Format != "" {
			return nil
		}
		for _, a := range s.PracticeActivities {
			if a.Group == p.Group {
				s.setDivisionMinutes(a.ID, s.BoutMinutes(p.Group))
			}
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
		if r.Given != nil {
			c.Name.Given = strings.TrimSpace(*r.Given)
		}
		if r.Family != nil {
			c.Name.Family = strings.TrimSpace(*r.Family)
		}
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
	sec := s.BoutMinutes(a.Group) * 60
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
