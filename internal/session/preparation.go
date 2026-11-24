package session

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/store"
)

// RegistrationPerson preserves one reviewed display name and its optional parts.
type RegistrationPerson struct {
	Name   string  `json:"name"`
	Given  *string `json:"given,omitempty"`
	Family *string `json:"family,omitempty"`
}

// PreparationCommand carries the values accepted by the organizer on the roster screen.
type PreparationCommand struct {
	core.PracticeDisplay
	ExpectedSettings *core.PracticeSettingsSnapshot `json:"expectedSettings,omitempty"`
	Date             string                         `json:"date"`
	Court            string                         `json:"court"`
	Minutes          int                            `json:"minutes"`
	Given            *string                        `json:"given,omitempty"`
	Family           *string                        `json:"family,omitempty"`
	IDs              []core.EntityID                `json:"ids"`
	People           []RegistrationPerson           `json:"people,omitempty"`
	Names            []string                       `json:"names"`
	Group            string                         `json:"group"`
	Dojo             string                         `json:"dojo"`
	EntrantID        core.EntityID                  `json:"entrantID"`
	Status           string                         `json:"status"`
	Format           string                         `json:"format"`
	Entrants         []core.EntityID                `json:"entrants"`
	RedLine          []core.EntityID                `json:"redLine"`
	WhiteLine        []core.EntityID                `json:"whiteLine"`
	Timing           core.PracticeTiming            `json:"timing"`
	Option           PlacementOption                `json:"option"`
	OpponentID       core.EntityID                  `json:"opponentID"`
}

// Prepare applies an organizer’s roster, timing, draw or late-placement decision.
func (s *Service) Prepare(id, action, req, name string, c PreparationCommand) (View, error) {
	if strings.TrimSpace(req) == "" {
		return View{}, errors.New("missing request ID")
	}
	return s.change(id, func(l *local) error {
		st, err := l.state()
		if err != nil {
			return err
		}
		var d store.EventDraft
		switch action {
		case "register", "edit":
			p := core.PracticeRoster{New: action == "register"}
			people := c.People
			if people != nil {
				if !p.New || c.Names != nil || name != "" || c.Given != nil || c.Family != nil {
					return errors.New("supply each name and its optional parts in the people list")
				}
			} else {
				if !p.New || (c.Names == nil && name != "") {
					c.Names = []string{name}
				}
				for _, n := range c.Names {
					people = append(people, RegistrationPerson{Name: n, Given: c.Given, Family: c.Family})
				}
			}
			dojo := strings.TrimSpace(c.Dojo)
			var dojoID core.EntityID
			if dojo != "" {
				dojoID = stable(id, "dojo", dojo)
			}
			for i, person := range people {
				entry := core.PracticeEntry{ID: c.EntrantID, Name: strings.TrimSpace(person.Name), Given: person.Given, Family: person.Family, Group: strings.TrimSpace(c.Group), Dojo: dojo, DojoID: dojoID, Status: c.Status}
				if p.New {
					entry.ID = stable(id, req, "person", fmt.Sprint(i))
					entry.Status = "ready"
				}
				p.Entries = append(p.Entries, entry)
			}
			d = store.EventDraft{Type: core.PracticeRosterChanged, Payload: p}
		case "prepare":
			a := core.PracticeActivity{ID: stable(id, "activity", c.Group), CourtID: stable(id, "court"), Group: c.Group, Format: c.Format}
			if c.Format == "team" {
				a.Entrants = c.RedLine
				a.WhiteLine = c.WhiteLine
			} else {
				a.Entrants = c.Entrants
				if len(a.Entrants) == 0 {
					for _, p := range st.Competitors {
						if p.PracticeGroup == c.Group && !p.Withdrawn {
							a.Entrants = append(a.Entrants, p.ID)
						}
					}
					slices.SortFunc(a.Entrants, func(a, b core.EntityID) int {
						return cmp.Or(cmp.Compare(st.Competitors[a].PracticeOrder, st.Competitors[b].PracticeOrder), cmp.Compare(a, b))
					})
				}
			}
			d = store.EventDraft{Type: core.PracticeActivityPrepared, Payload: a}
		case "absence":
			d = store.EventDraft{Type: core.PracticeAbsenceApplied, Payload: core.PracticeAbsence{DivisionID: stable(id, "activity", c.Group), EntrantID: c.EntrantID, IDs: c.IDs}}
		case "settings":
			settings := core.PracticeSettings{
				PracticeSettingsSnapshot: core.PracticeSettingsSnapshot{
					PracticeDisplay: c.PracticeDisplay, Name: strings.TrimSpace(name), Date: c.Date, Court: strings.TrimSpace(c.Court), Timing: c.Timing,
				},
				QuickDivisionID: stable(id, "division"),
				CourtID:         stable(id, "court"),
				Expected:        c.ExpectedSettings,
			}
			if c.ExpectedSettings != nil {
				// Existing session logs keep their original date in the catalog.
				settings.InitialDate = l.date[:10]
			}
			d = store.EventDraft{Type: core.PracticeSettingsChanged, Payload: settings}
		case "division-format":
			if c.Format == "" {
				return errors.New("choose an individual draw format")
			}
			d = store.EventDraft{Type: core.PracticeDivisionChanged, Payload: core.PracticeDivisionEdit{PracticeDivision: core.PracticeDivision{Group: strings.TrimSpace(c.Group), Format: c.Format}}}
		case "division", "add-division":
			d = store.EventDraft{Type: core.PracticeDivisionChanged, Payload: core.PracticeDivisionEdit{New: action == "add-division", PracticeDivision: core.PracticeDivision{Group: strings.TrimSpace(c.Group), Minutes: c.Minutes}}}
		case "timing":
			d = store.EventDraft{Type: core.PracticeTimingChanged, Payload: c.Timing}
		case "late":
			o := c.Option.LateOption
			if o.CompetitorID != c.EntrantID {
				return errors.New("placement belongs to another entrant")
			}
			p := core.LatePlacement{LateOption: o}
			n := 0
			switch o.Kind {
			case core.LatePool:
				n = len(st.Pools[o.PoolID].CompetitorIDs)
				for _, prior := range st.LatePlacements {
					if prior.LateOption == o {
						n = len(prior.NewMatchIDs)
						break
					}
				}
			case core.LatePlayIn:
				n = 1
			case core.LateFriendly:
				n = 1
				p.DestinationID = stable(id, "friendly", string(st.Stages[o.StageID].DivisionID))
				p.FriendlyOpponentID = c.OpponentID
			case core.LateConsolation:
				for _, stage := range st.Stages {
					if stage.ConsolationOf == o.StageID {
						p.DestinationID = stage.ID
						break
					}
				}
			case core.LateBye:
			case core.LateNewPool:
				return errors.New("choose a placement for this entrant")
			default:
				return errors.New("choose a placement")
			}
			for i := range n {
				p.NewMatchIDs = append(p.NewMatchIDs, stable(id, req, "late", fmt.Sprint(i)))
			}
			d = store.EventDraft{Type: core.LateArrivalPlaced, Payload: p}
		default:
			return errors.New("unknown preparation action")
		}
		return l.write("preparation/"+req, d)
	})
}
