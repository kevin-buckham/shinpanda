package core

import (
	"errors"
	"strings"
	"time"
)

// DisplayPreferences records organizer-selected presentation for the whole tournament.
// Empty fields inherit the defaults ("as-written", "latin", "match-first").
type DisplayPreferences struct {
	NameOrder    string `json:"name_order,omitempty"`
	MarkNotation string `json:"mark_notation,omitempty"`
	CircleRule   string `json:"circle_rule,omitempty"`
}

// Validate checks that any supplied display preferences are recognized.
func (d DisplayPreferences) Validate() error {
	if d.NameOrder != "" && d.NameOrder != "as-written" && d.NameOrder != "given-first" && d.NameOrder != "family-first" {
		return errors.New("choose a valid name order")
	}
	if d.MarkNotation != "" && d.MarkNotation != "latin" && d.MarkNotation != "kana" {
		return errors.New("choose a valid scorecard notation")
	}
	if d.CircleRule != "" && d.CircleRule != "match-first" && d.CircleRule != "per-side" {
		return errors.New("choose a valid first-point circle rule")
	}
	return nil
}

// Effective fills omitted display preferences with their standard defaults.
func (d DisplayPreferences) Effective() DisplayPreferences {
	if d.NameOrder == "" {
		d.NameOrder = "as-written"
	}
	if d.MarkNotation == "" {
		d.MarkNotation = "latin"
	}
	if d.CircleRule == "" {
		d.CircleRule = "match-first"
	}
	return d
}

// FormatName uses the selected order when both name parts are known.
func (d DisplayPreferences) FormatName(n Name) string {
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

// TimingBudget holds an organizer's court time budget in whole minutes.
type TimingBudget struct {
	Minutes    int `json:"minutes"`
	Change     int `json:"change"`
	Setup      int `json:"setup"`
	Rotations  int `json:"rotations"`
	Delays     int `json:"delays"`
	Discussion int `json:"discussion"`
	Budget     int `json:"budget"`
}

// DefaultTimingBudget returns the standard one-court club session timing defaults.
func DefaultTimingBudget() TimingBudget {
	return TimingBudget{Minutes: 2, Change: 1, Setup: 15, Rotations: 10, Delays: 10, Discussion: 10, Budget: 120}
}

// Validate checks that all timing allowances fall within sensible minute bounds.
func (t TimingBudget) Validate() error {
	if min(t.Minutes, t.Budget) < 1 || min(t.Change, t.Setup, t.Rotations, t.Delays, t.Discussion) < 0 ||
		max(t.Minutes, t.Budget, t.Change, t.Setup, t.Rotations, t.Delays, t.Discussion) > 1440 {
		return errors.New("enter valid timing in minutes")
	}
	return nil
}

// AttributionPolicy configures when volunteer attribution is required at the desk.
type AttributionPolicy string

// Supported attribution policies.
const (
	AttributionNone        AttributionPolicy = "none"
	AttributionCorrections AttributionPolicy = "corrections"
	AttributionAll         AttributionPolicy = "all"
)

// Validate checks that any supplied attribution policy is recognized.
func (p AttributionPolicy) Validate() error {
	switch p {
	case "", AttributionNone, AttributionCorrections, AttributionAll:
		return nil
	default:
		return errors.New("choose a valid volunteer attribution policy")
	}
}

// Effective fills an omitted attribution policy with the club default ("none").
func (p AttributionPolicy) Effective() AttributionPolicy {
	if p == "" {
		return AttributionNone
	}
	return p
}

// ValidateSessionMode checks an optional tournament entry-mode tag.
func ValidateSessionMode(mode string) error {
	switch mode {
	case "", "whiteboard", "club", "taikai", "practice":
		return nil
	default:
		return errors.New("choose a valid session mode")
	}
}

// TournamentSettings updates editable tournament metadata, display preferences, or timing budget.
type TournamentSettings struct {
	Name              *string             `json:"name,omitempty"`
	Date              *string             `json:"date,omitempty"`
	Display           *DisplayPreferences `json:"display,omitempty"`
	Timing            *TimingBudget       `json:"timing,omitempty"`
	AttributionPolicy *AttributionPolicy  `json:"attribution_policy,omitempty"`
	ActiveDivision    *EntityID           `json:"active_division,omitempty"`
}

// Attribution returns the tournament's effective volunteer attribution policy.
func (s TournamentState) Attribution() AttributionPolicy {
	return s.Tournament.AttributionPolicy.Effective()
}

// Display returns the tournament's effective name order and scorecard notation.
func (s TournamentState) Display() DisplayPreferences {
	return s.Tournament.Display.Effective()
}

// Timing returns the tournament's saved timing budget or the standard defaults.
func (s TournamentState) Timing() TimingBudget {
	if s.Tournament.Timing != nil {
		return *s.Tournament.Timing
	}
	return DefaultTimingBudget()
}

// DivisionBoutMinutes returns the effective bout duration in minutes for a division.
func (s TournamentState) DivisionBoutMinutes(divisionID EntityID) int {
	if d, ok := s.Divisions[divisionID]; ok && d.Rules.DurationSeconds != nil && *d.Rules.DurationSeconds > 0 {
		return (*d.Rules.DurationSeconds + 59) / 60
	}
	return s.Timing().Minutes
}

func (s *TournamentState) applyTournamentSettings(e Event) error {
	p, err := decode[TournamentSettings](e)
	if err != nil {
		return err
	}
	if p.Name != nil && strings.TrimSpace(*p.Name) == "" {
		return errors.New("tournament name cannot be empty")
	}
	if p.Date != nil {
		if _, err := time.Parse(time.DateOnly, *p.Date); err != nil {
			return errors.New("enter a valid date")
		}
	}
	if p.Display != nil {
		if err := p.Display.Validate(); err != nil {
			return err
		}
	}
	if p.Timing != nil {
		if err := p.Timing.Validate(); err != nil {
			return err
		}
	}
	if p.AttributionPolicy != nil {
		if err := p.AttributionPolicy.Validate(); err != nil {
			return err
		}
	}
	if p.ActiveDivision != nil && *p.ActiveDivision != "" {
		if s.Divisions[*p.ActiveDivision].ID == "" {
			return errors.New("choose an existing division")
		}
	}
	if p.Name != nil {
		s.Tournament.Name = strings.TrimSpace(*p.Name)
	}
	if p.Date != nil {
		s.Tournament.Date = *p.Date
	}
	if p.Display != nil {
		if p.Display.NameOrder != "" {
			s.Tournament.Display.NameOrder = p.Display.NameOrder
		}
		if p.Display.MarkNotation != "" {
			s.Tournament.Display.MarkNotation = p.Display.MarkNotation
		}
		if p.Display.CircleRule != "" {
			s.Tournament.Display.CircleRule = p.Display.CircleRule
		}
	}
	if p.Timing != nil {
		timing := *p.Timing
		s.Tournament.Timing = &timing
	}
	if p.AttributionPolicy != nil {
		s.Tournament.AttributionPolicy = *p.AttributionPolicy
	}
	if p.ActiveDivision != nil {
		s.Tournament.ActiveDivision = *p.ActiveDivision
	}
	return nil
}

func (s *TournamentState) applyCourtRename(e Event) error {
	p, err := decode[CourtRename](e)
	if err != nil {
		return err
	}
	court, ok := s.Courts[p.CourtID]
	if !ok || strings.TrimSpace(p.Name) == "" {
		return errors.New("court rename requires a known court and name")
	}
	court.Name = strings.TrimSpace(p.Name)
	s.Courts[court.ID] = court
	return nil
}
