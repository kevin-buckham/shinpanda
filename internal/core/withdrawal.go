package core

import (
	"errors"
	"maps"
	"slices"
)

// WithdrawalRevision identifies the pending bouts the organizer reviewed after a withdrawal.
type WithdrawalRevision struct {
	DivisionID   EntityID   `json:"division_id"`
	CompetitorID EntityID   `json:"competitor_id"`
	MatchIDs     []EntityID `json:"match_ids"`
}

// PendingWithdrawal lists the unfought assignments that can be revised without changing an actual bout.
func (s TournamentState) PendingWithdrawal(division, competitor EntityID) []EntityID {
	if !s.Competitors[competitor].Withdrawn {
		return nil
	}
	var ids []EntityID
	for _, m := range s.Matches {
		if s.Stages[m.StageID].DivisionID == division && !m.Started && !m.Called && m.Result == nil && !s.OmittedMatches[m.ID] && (m.RedID == competitor || m.WhiteID == competitor) {
			ids = append(ids, m.ID)
		}
	}
	for _, p := range s.Schedule {
		if s.Stages[p.StageID].DivisionID == division && !p.Called && !p.RedBye && !p.WhiteBye && s.Matches[p.ID].ID == "" && !s.OmittedMatches[p.ID] && (p.RedID == competitor || p.WhiteID == competitor) && s.lateBranchOpen(p.ID) {
			ids = append(ids, p.ID)
		}
	}
	slices.Sort(ids)
	return ids
}

func (s *TournamentState) applyWithdrawalRevision(e Event) error {
	a, err := decode[WithdrawalRevision](e)
	if err != nil {
		return err
	}
	if len(a.MatchIDs) == 0 || !slices.Equal(s.PendingWithdrawal(a.DivisionID, a.CompetitorID), a.MatchIDs) {
		return errors.New("assignments changed; review the withdrawal again")
	}
	if s.OmittedMatches == nil {
		s.OmittedMatches = map[EntityID]bool{}
	}
	affectedPools := map[EntityID]bool{}
	for _, id := range a.MatchIDs {
		if pid := s.Matches[id].PoolID; pid != "" {
			affectedPools[pid] = true
		}
		s.OmittedMatches[id] = true
		p := s.Schedule[id]
		if s.Stages[p.StageID].Kind != Elimination {
			continue
		}
		if p.RedID == a.CompetitorID {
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
		if !affectedPools[p.ID] || s.Stages[p.StageID].DivisionID != a.DivisionID || !slices.Contains(p.CompetitorIDs, a.CompetitorID) {
			continue
		}
		if s.PoolExclusions == nil {
			s.PoolExclusions = map[EntityID][]EntityID{}
		}
		if !slices.Contains(s.PoolExclusions[p.ID], a.CompetitorID) {
			s.PoolExclusions[p.ID] = append(s.PoolExclusions[p.ID], a.CompetitorID)
		}
	}
	// Closing an opening-pool place can leave more rank feeds than entrants.
	for id, scheduled := range s.Schedule {
		if s.Matches[id].ID != "" || scheduled.Called {
			continue
		}
		for _, slot := range []*ScheduleSlot{&scheduled.Red, &scheduled.White} {
			if slot.PoolID == "" || len(s.PoolExclusions[slot.PoolID]) == 0 {
				continue
			}
			if slot.Rank > len(s.Pools[slot.PoolID].CompetitorIDs)-len(s.PoolExclusions[slot.PoolID]) {
				*slot = ScheduleSlot{Bye: true}
			}
		}
		s.Schedule[id] = scheduled
	}
	s.refreshSchedule(e.ID)
	return nil
}
