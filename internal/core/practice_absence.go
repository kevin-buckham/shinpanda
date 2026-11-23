package core

import (
	"errors"
	"maps"
	"slices"
)

// PracticeAbsence identifies the pending bouts the organizer reviewed after a withdrawal.
type PracticeAbsence struct {
	DivisionID EntityID   `json:"divisionID"`
	EntrantID  EntityID   `json:"entrantID"`
	IDs        []EntityID `json:"ids"`
}

// PendingAbsence lists the unfought assignments that can be revised without changing an actual bout.
func (s TournamentState) PendingAbsence(division, entrant EntityID) []EntityID {
	if !s.Competitors[entrant].Withdrawn {
		return nil
	}
	var ids []EntityID
	for _, m := range s.Matches {
		if s.Stages[m.StageID].DivisionID == division && !m.Started && !m.Called && m.Result == nil && !s.PracticeOmitted[m.ID] && (m.RedID == entrant || m.WhiteID == entrant) {
			ids = append(ids, m.ID)
		}
	}
	for _, p := range s.Schedule {
		if s.Stages[p.StageID].DivisionID == division && !p.Called && !p.RedBye && !p.WhiteBye && s.Matches[p.ID].ID == "" && !s.PracticeOmitted[p.ID] && (p.RedID == entrant || p.WhiteID == entrant) && s.lateBranchOpen(p.ID) {
			ids = append(ids, p.ID)
		}
	}
	slices.Sort(ids)
	return ids
}
func (s *TournamentState) applyAbsence(e Event) error {
	a, err := decode[PracticeAbsence](e)
	if err != nil {
		return err
	}
	if len(a.IDs) == 0 || !slices.Equal(s.PendingAbsence(a.DivisionID, a.EntrantID), a.IDs) {
		return errors.New("assignments changed; review the withdrawal again")
	}
	if s.PracticeOmitted == nil {
		s.PracticeOmitted = map[EntityID]bool{}
	}
	for _, id := range a.IDs {
		s.PracticeOmitted[id] = true
		p := s.Schedule[id]
		if s.Stages[p.StageID].Kind != Elimination {
			continue
		}
		if p.RedID == a.EntrantID {
			p.Red = ScheduleSlot{Bye: true}
		} else {
			p.White = ScheduleSlot{Bye: true}
		}
		s.Schedule[id] = p
		// An unfought bye has no loser for the lower ladder.
		for _, dest := range slices.Sorted(maps.Keys(s.Schedule)) {
			q := s.Schedule[dest]
			if q.Red.FirstLossOf == id || q.Red.LoserOf == id {
				q.Red = ScheduleSlot{Bye: true}
			}
			if q.White.FirstLossOf == id || q.White.LoserOf == id {
				q.White = ScheduleSlot{Bye: true}
			}
			s.Schedule[dest] = q
		}
	}
	for _, p := range s.Pools {
		if s.Stages[p.StageID].DivisionID != a.DivisionID || !slices.Contains(p.CompetitorIDs, a.EntrantID) {
			continue
		}
		if s.PracticePoolExclusions == nil {
			s.PracticePoolExclusions = map[EntityID][]EntityID{}
		}
		if !slices.Contains(s.PracticePoolExclusions[p.ID], a.EntrantID) {
			s.PracticePoolExclusions[p.ID] = append(s.PracticePoolExclusions[p.ID], a.EntrantID)
		}
	}
	// Closing an opening-pool place can leave more rank feeds than entrants.
	for id, scheduled := range s.Schedule {
		if s.Matches[id].ID != "" || scheduled.Called {
			continue
		}
		for _, slot := range []*ScheduleSlot{&scheduled.Red, &scheduled.White} {
			if slot.PoolID == "" || len(s.PracticePoolExclusions[slot.PoolID]) == 0 {
				continue
			}
			if slot.Rank > len(s.Pools[slot.PoolID].CompetitorIDs)-len(s.PracticePoolExclusions[slot.PoolID]) {
				*slot = ScheduleSlot{Bye: true}
			}
		}
		s.Schedule[id] = scheduled
	}
	s.refreshSchedule(e.ID)
	return nil
}
