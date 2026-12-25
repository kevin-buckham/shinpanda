package core

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
)

type fieldKey struct {
	kind  EventType
	id    EntityID
	field string
}
type fieldEdit struct {
	device DeviceID
	wall   int64
	value  string
}
type fieldHistory map[fieldKey]fieldEdit

// Cross-device edits to the same field within five seconds remain visible to the organizer.
// The canonical log order selects the displayed value.
func (h fieldHistory) record(s *TournamentState, e Event, id EntityID, patch any) {
	// Marshal the validated, typed patch to compare decoded values, ignoring absent fields.
	encoded, _ := json.Marshal(patch)
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &fields); err != nil {
		return
	}
	delete(fields, "competitor_id")
	delete(fields, "team_id")
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		key := fieldKey{e.Type, id, name}
		value := string(fields[name])
		old, exists := h[key]
		if exists && old.device != e.ID.Device && old.value != value && withinEditWindow(old.wall, e.HLC.Wall) {
			s.Diagnostics = append(s.Diagnostics, Diagnostic{e.ID, "Nearby edits from different devices to " + name})
		}
		h[key] = fieldEdit{e.ID.Device, e.HLC.Wall, value}
	}
}

func withinEditWindow(earlier, later int64) bool {
	const window = 5000 // milliseconds
	return earlier > math.MaxInt64-window || later <= earlier+window
}

func (s *TournamentState) validCompetitor(c Competitor) bool {
	if !c.Name.valid() || (c.DojoID != "" && s.Dojos[c.DojoID].ID == "") || (c.ClubMemberID != "" && (s.Tournament.ClubID == "" || !c.ClubMemberID.Valid())) {
		return false
	}
	for _, id := range c.ExternalIDs {
		if strings.TrimSpace(id.Scheme) == "" || strings.TrimSpace(id.Value) == "" {
			return false
		}
	}
	return true
}

func (s *TournamentState) roster(e Event, edits fieldHistory, main DeviceID) error {
	isMainOrHelper := (e.ID.Device == main && !s.mainCutOff(e.ID.Device, e.ID.Seq)) ||
		(s.isEnrolledActive(e.ID.Device) && (s.deviceRole(e.ID.Device) == RoleHelper || s.deviceRole(e.ID.Device) == RoleStandby))
	// Only roster events reach this helper.
	//exhaustive:ignore
	switch e.Type {
	case CompetitorRegistered:
		if !isMainOrHelper {
			return fmt.Errorf("registration requires main table, standby or helper")
		}
		p, err := decode[Competitor](e)
		if err != nil {
			return err
		}
		if !s.validCompetitor(p) {
			return fmt.Errorf("invalid competitor name, dojo, club or external ID")
		}
		if p.RegistrationOrder == 0 {
			p.RegistrationOrder = len(s.Competitors) + 1
		}
		return setNew(s.Competitors, p.ID, p)
	case CompetitorEdited:
		p, err := decode[CompetitorPatch](e)
		if err != nil {
			return err
		}
		if !isMainOrHelper && (p.Rank != nil || p.ExternalIDs != nil || p.Withdrawn != nil) {
			return fmt.Errorf("rank, withdrawal and external IDs require main table, standby or helper")
		}
		c, ok := s.Competitors[p.CompetitorID]
		if !ok {
			return fmt.Errorf("unknown competitor")
		}
		patchString(&c.Name.Full, p.Full)
		patchString(&c.Name.Nafuda, p.Nafuda)
		patchString(&c.Name.Family, p.Family)
		patchString(&c.Name.Given, p.Given)
		patchString(&c.Name.Romanized, p.Romanized)
		patchString(&c.Name.Reading, p.Reading)
		patchString(&c.Name.SortKey, p.SortKey)
		patchString(&c.Rank, p.Rank)
		patchString(&c.DivisionGroup, p.DivisionGroup)
		if p.DojoID != nil {
			c.DojoID = *p.DojoID
		}
		if p.NotReady != nil {
			c.NotReady = *p.NotReady
		}
		if p.Withdrawn != nil {
			c.Withdrawn = *p.Withdrawn
		}
		if p.ExternalIDs != nil {
			c.ExternalIDs = *p.ExternalIDs
		}
		if !s.validCompetitor(c) {
			return fmt.Errorf("invalid competitor edit")
		}
		s.Competitors[c.ID] = c
		edits.record(s, e, c.ID, p)
	case TeamEdited:
		p, err := decode[TeamPatch](e)
		if err != nil {
			return err
		}
		v, ok := s.Teams[p.TeamID]
		if !ok {
			return fmt.Errorf("unknown team")
		}
		patchString(&v.Name, p.Name)
		if p.CompetitorIDs != nil {
			if e.ID.Device != main {
				return fmt.Errorf("main table required to change team composition")
			}
			v.CompetitorIDs = *p.CompetitorIDs
		}
		if strings.TrimSpace(v.Name) == "" || !s.validRoster(v.CompetitorIDs) {
			return fmt.Errorf("invalid team edit")
		}
		s.Teams[v.ID] = v
		edits.record(s, e, v.ID, p)
	case CompetitorWithdrawn, CheckIn:
		if e.Type == CompetitorWithdrawn && !isMainOrHelper {
			return fmt.Errorf("withdrawal requires main table, standby or helper")
		}
		p, err := decode[CompetitorRef](e)
		if err != nil {
			return err
		}
		c, ok := s.Competitors[p.CompetitorID]
		if !ok {
			return fmt.Errorf("unknown competitor")
		}
		if e.Type == CheckIn {
			c.CheckedIn = true
		} else {
			c.Withdrawn = true
		}
		s.Competitors[c.ID] = c
	default:
		return fmt.Errorf("unsupported roster event %s", e.Type)
	}
	return nil
}

func patchString(value *string, patch *string) {
	if patch != nil {
		*value = *patch
	}
}
