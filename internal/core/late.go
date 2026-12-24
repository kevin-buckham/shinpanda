package core

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
)

// LateKind names a placement the organizer can accept.
type LateKind string

// Supported late-entry placements.
const (
	LatePool        LateKind = "pool"
	LateNewPool     LateKind = "new_pool"
	LateBye         LateKind = "bye"
	LatePlayIn      LateKind = "play_in"
	LateConsolation LateKind = "consolation"
	LateFriendly    LateKind = "friendly"
)

// LateOption names the slot and opponent seen by the organizer. Replay checks both
// again so accepting an old proposal cannot silently move a different competitor.
type LateOption struct {
	StageID      EntityID `json:"stage_id"`
	CompetitorID EntityID `json:"competitor_id"`
	Kind         LateKind `json:"kind"`
	PoolID       EntityID `json:"pool_id,omitempty"`
	MatchID      EntityID `json:"match_id,omitempty"`
	Side         string   `json:"side,omitempty"`
	OpponentID   EntityID `json:"opponent_id,omitempty"`
}

// LatePlacement records the accepted option and any new entities needed to apply it.
type LatePlacement struct {
	LateOption
	AdditionalCompetitors []EntityID `json:"additional_competitors,omitempty"`
	NewMatchIDs           []EntityID `json:"new_match_ids,omitempty"`
	NewMatchCodes         []string   `json:"new_match_codes,omitempty"`
	// For a consolation entry, choose the undrawn destination ladder. For a
	// friendly, choose a free-match stage (a fresh ID creates one in this division).
	DestinationID      EntityID `json:"destination_id,omitempty"`
	FriendlyOpponentID EntityID `json:"friendly_opponent_id,omitempty"`
}

// An automatic bye may already have delivered someone to a later court.
// Follow both winning and losing feeds, including across stages.
func (s TournamentState) lateBranchOpen(id EntityID) bool {
	if s.OmittedMatches[id] {
		return false
	}
	pending := []EntityID{id}
	seen := map[EntityID]bool{id: true}
	for len(pending) > 0 {
		id = pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if s.OmittedMatches[id] || s.Schedule[id].Called || s.Matches[id].ID != "" {
			return false
		}
		for child, m := range s.Schedule {
			if !seen[child] && (slotMatchSource(m.Red) == id || slotMatchSource(m.White) == id) {
				seen[child] = true
				pending = append(pending, child)
			}
		}
	}
	return true
}

// ActivePoolMembers returns the pool's entrants excluding competitors removed by withdrawal revision.
func (s TournamentState) ActivePoolMembers(poolID EntityID) []EntityID {
	pool := s.Pools[poolID]
	exclusions := s.PoolExclusions[poolID]
	if len(exclusions) == 0 {
		return slices.Clone(pool.CompetitorIDs)
	}
	out := make([]EntityID, 0, len(pool.CompetitorIDs))
	for _, id := range pool.CompetitorIDs {
		if !slices.Contains(exclusions, id) {
			out = append(out, id)
		}
	}
	return out
}

// A singleton pool can already have advanced its sole member to a bracket.
func (s TournamentState) poolFeedOpen(id EntityID) bool {
	for _, m := range s.Schedule {
		if (m.Red.PoolID == id || m.White.PoolID == id) && !s.lateBranchOpen(m.ID) {
			return false
		}
	}
	return true
}

func (s TournamentState) lateOpponentAvailable(id EntityID) bool {
	c := s.Competitors[id]
	return c.ID != "" && !c.Withdrawn && len(s.InjuryHolds(id)) == 0
}

// LateOptions orders safe choices by the placement preference in D12.
func (s TournamentState) LateOptions(stageID, id EntityID) []LateOption {
	stage := s.Stages[stageID]
	if !s.lateOpponentAvailable(id) || (stage.Kind != RoundRobin && stage.Kind != Elimination) {
		return nil
	}
	for _, prior := range s.LatePlacements {
		if prior.StageID == stageID && prior.CompetitorID == id {
			return nil
		}
	}
	base := LateOption{StageID: stageID, CompetitorID: id}
	var options []LateOption
	if stage.Kind == RoundRobin {
		for _, p := range s.Pools {
			if p.StageID != stageID {
				continue
			}
			if slices.Contains(p.CompetitorIDs, id) {
				return nil
			}
			_, complete, err := s.poolStandings(p.ID)
			if err == nil && (!complete || len(p.CompetitorIDs) < 2) && s.poolFeedOpen(p.ID) {
				o := base
				o.Kind = LatePool
				o.PoolID = p.ID
				options = append(options, o)
			}
		}
		slices.SortFunc(options, func(a, b LateOption) int {
			return cmp.Or(cmp.Compare(len(s.ActivePoolMembers(a.PoolID)), len(s.ActivePoolMembers(b.PoolID))), cmp.Compare(a.PoolID, b.PoolID))
		})
	} else {
		for _, actual := range s.Matches {
			if actual.StageID == stageID && (actual.RedID == id || actual.WhiteID == id) {
				return nil
			}
		}
		var playIns []LateOption
		for _, mid := range slices.Sorted(maps.Keys(s.Schedule)) {
			m := s.Schedule[mid]
			if m.StageID != stageID {
				continue
			}
			if m.Red.CompetitorID == id || m.White.CompetitorID == id || m.RedID == id || m.WhiteID == id {
				return nil
			}
			if s.OmittedMatches[mid] || !s.lateBranchOpen(mid) {
				continue
			}
			for _, side := range []string{"red", "white"} {
				slot, other := m.Red, m.White
				otherID := m.WhiteID
				if side == "white" {
					slot, other = other, slot
					otherID = m.RedID
				}
				o := base
				o.MatchID = mid
				o.Side = side
				switch {
				case slot.Bye:
					if other.CompetitorID != "" {
						otherID = other.CompetitorID
					}
					if !s.lateOpponentAvailable(otherID) {
						continue
					}
					o.Kind = LateBye
					o.OpponentID = otherID
					options = append(options, o)
				case !other.Bye && s.lateOpponentAvailable(slot.CompetitorID):
					fought := false
					for _, bout := range s.Matches {
						if bout.StageID == stageID && (bout.RedID == slot.CompetitorID || bout.WhiteID == slot.CompetitorID) {
							fought = true
							break
						}
					}
					if !fought {
						o.Kind = LatePlayIn
						o.OpponentID = slot.CompetitorID
						playIns = append(playIns, o)
					}
				}
			}
		}
		options = append(options, playIns...)
	}
	for _, dst := range slices.Sorted(maps.Keys(s.Stages)) {
		if s.openConsolation(stage, dst, id) {
			o := base
			o.Kind = LateConsolation
			options = append(options, o)
			break
		}
	}
	base.Kind = LateFriendly
	return append(options, base)
}

func (s TournamentState) openConsolation(source Stage, dest, id EntityID) bool {
	stage := s.Stages[dest]
	if dest == source.ID || stage.Kind != Elimination || stage.DivisionID != source.DivisionID || slices.Contains(stage.CompetitorIDs, id) {
		return false
	}
	for _, m := range s.Schedule {
		if m.StageID == dest {
			return false
		}
	}
	for _, m := range s.Matches {
		if m.StageID == dest {
			return false
		}
	}
	return true
}

func (s *TournamentState) placeLate(e Event) error {
	p, err := decode[LatePlacement](e)
	if err != nil {
		return err
	}
	if p.Kind == LateNewPool {
		return s.placeLateGroup(p, e.ID)
	}
	if len(p.AdditionalCompetitors) > 0 || !slices.Contains(s.LateOptions(p.StageID, p.CompetitorID), p.LateOption) {
		return fmt.Errorf("late placement unavailable or stale")
	}
	stage := s.Stages[p.StageID]
	pool := s.Pools[p.PoolID]
	court := s.Divisions[stage.DivisionID].CourtID
	activeMembers := s.ActivePoolMembers(p.PoolID)
	count := 0
	switch p.Kind {
	case LatePool:
		count = len(activeMembers)
		if pool.CourtID != "" {
			court = pool.CourtID
		}
	case LatePlayIn, LateFriendly:
		count = 1
	case LateBye, LateConsolation, LateNewPool:
	}
	if len(p.NewMatchIDs) != count {
		return fmt.Errorf("placement needs %d new match IDs", count)
	}
	if len(p.NewMatchCodes) > 0 && len(p.NewMatchCodes) != count {
		return fmt.Errorf("placement needs %d match codes when supplied", count)
	}
	seen := map[EntityID]bool{}
	for _, id := range p.NewMatchIDs {
		if !id.Valid() || seen[id] || s.matchIDUsed(id) {
			return fmt.Errorf("duplicate or invalid new match ID")
		}
		seen[id] = true
	}
	if p.Kind != LateFriendly && p.FriendlyOpponentID != "" || p.Kind != LateFriendly && p.Kind != LateConsolation && p.DestinationID != "" {
		return fmt.Errorf("unexpected late placement destination or opponent")
	}
	codeAt := func(i int) string {
		if i < len(p.NewMatchCodes) {
			return p.NewMatchCodes[i]
		}
		return ""
	}
	switch p.Kind {
	case LatePool:
		if s.Courts[court].ID == "" {
			return fmt.Errorf("pool needs an owning court")
		}
		for i, other := range activeMembers {
			id := p.NewMatchIDs[i]
			s.setMatch(Match{ID: id, StageID: stage.ID, PoolID: pool.ID, CourtID: court, MatchCode: codeAt(i), RedID: p.CompetitorID, WhiteID: other})
		}
		pool.CompetitorIDs = append(pool.CompetitorIDs, p.CompetitorID)
		s.Pools[pool.ID] = pool
		s.refreshSchedule(e.ID)
	case LateBye, LatePlayIn:
		m := s.Schedule[p.MatchID]
		slot := ScheduleSlot{CompetitorID: p.CompetitorID}
		if p.Kind == LatePlayIn {
			id := p.NewMatchIDs[0]
			s.Schedule[id] = ScheduledMatch{ScheduledMatchDefinition: ScheduledMatchDefinition{ID: id, StageID: stage.ID, CourtID: m.CourtID, Round: 0, MatchCode: codeAt(0), Red: ScheduleSlot{CompetitorID: p.OpponentID}, White: slot}}
			slot = ScheduleSlot{WinnerOf: id}
		}
		if p.Side == "red" {
			m.Red = slot
		} else {
			m.White = slot
		}
		s.Schedule[m.ID] = m
		s.refreshSchedule(e.ID)
	case LateNewPool:
		return fmt.Errorf("group placement already handled")
	case LateConsolation:
		if !s.openConsolation(stage, p.DestinationID, p.CompetitorID) {
			return fmt.Errorf("consolation requires an undrawn ladder in the division")
		}
		stage = s.Stages[p.DestinationID]
	case LateFriendly:
		other := s.Competitors[p.FriendlyOpponentID]
		if !p.DestinationID.Valid() || other.ID == "" || other.Withdrawn || len(s.InjuryHolds(other.ID)) > 0 || other.ID == p.CompetitorID || s.Courts[court].ID == "" {
			return fmt.Errorf("friendly requires a destination, available opponent and court")
		}
		dest := s.Stages[p.DestinationID]
		if dest.ID == "" {
			dest = Stage{ID: p.DestinationID, DivisionID: stage.DivisionID, Name: "Friendly matches", Kind: FreeMatches}
		}
		if dest.Kind != FreeMatches || dest.DivisionID != stage.DivisionID {
			return fmt.Errorf("friendly requires a free-match stage in this division")
		}
		stage = dest
		if (s.Stages[stage.ID].ID == "" || len(stage.CompetitorIDs) > 0) && !slices.Contains(stage.CompetitorIDs, other.ID) {
			stage.CompetitorIDs = append(stage.CompetitorIDs, other.ID)
		}
		id := p.NewMatchIDs[0]
		s.setMatch(Match{ID: id, StageID: stage.ID, CourtID: court, RedID: p.CompetitorID, WhiteID: other.ID})
	}
	if (len(stage.CompetitorIDs) > 0 || p.Kind == LateConsolation) && !slices.Contains(stage.CompetitorIDs, p.CompetitorID) {
		stage.CompetitorIDs = append(stage.CompetitorIDs, p.CompetitorID)
	}
	s.Stages[stage.ID] = stage
	s.LatePlacements = append(s.LatePlacements, p)
	return nil
}

// StageQueue lists ready, uncalled individual-stage bouts in round order. Added pool bouts
// follow the original queue in placement order. Expected-late entrants stay
// at the back until check-in, without changing the draw or declaring a loss.
func (s TournamentState) StageQueue(stage EntityID) []EntityID {
	type entry struct {
		id      EntityID
		round   int
		waiting bool
	}
	if s.Stages[stage].Kind == TeamActivity {
		return nil
	}
	var entries []entry
	appendBout := func(id EntityID, round int, red, white EntityID) {
		r, w := s.Competitors[red], s.Competitors[white]
		if r.Withdrawn || w.Withdrawn || len(s.InjuryHolds(red)) > 0 || len(s.InjuryHolds(white)) > 0 {
			return
		}
		entries = append(entries, entry{id, round, r.ExpectedLate && !r.CheckedIn || w.ExpectedLate && !w.CheckedIn})
	}
	for _, m := range s.Matches {
		if m.StageID == stage && !m.Called && !m.Started && m.Result == nil && m.Rules == nil {
			appendBout(m.ID, m.Round, m.RedID, m.WhiteID)
		}
	}
	for _, m := range s.Schedule {
		if m.StageID == stage && !m.Called && s.Matches[m.ID].ID == "" && m.RedID != "" && m.WhiteID != "" {
			appendBout(m.ID, m.Round, m.RedID, m.WhiteID)
		}
	}
	added := map[EntityID]int{}
	for _, p := range s.LatePlacements {
		if p.Kind == LatePool || p.Kind == LateNewPool {
			for _, id := range p.NewMatchIDs {
				added[id] = len(added) + 1
			}
		}
	}
	slices.SortFunc(entries, func(a, b entry) int {
		if a.waiting != b.waiting {
			if a.waiting {
				return 1
			}
			return -1
		}
		return cmp.Or(cmp.Compare(added[a.id], added[b.id]), cmp.Compare(a.round, b.round), cmp.Compare(a.id, b.id))
	})
	var ids []EntityID
	for _, e := range entries {
		ids = append(ids, e.id)
	}
	return ids
}

// LateGroupPool proposes a separate round robin for competitors arriving together.
func (s TournamentState) LateGroupPool(stageID, poolID EntityID, group []EntityID) (LatePlacement, error) {
	stage := s.Stages[stageID]
	court := s.Divisions[stage.DivisionID].CourtID
	if stage.Kind != RoundRobin || s.Courts[court].ID == "" || !poolID.Valid() || s.Pools[poolID].ID != "" || len(group) < 2 || !s.validRoster(group) {
		return LatePlacement{}, fmt.Errorf("new pool needs an available ID, court and at least two distinct entrants")
	}
	for _, id := range group {
		if len(s.LateOptions(stageID, id)) == 0 {
			return LatePlacement{}, fmt.Errorf("entrant %s is unavailable for the new pool", id)
		}
	}
	p := LatePlacement{LateOption: LateOption{StageID: stageID, CompetitorID: group[0], PoolID: poolID, Kind: LateNewPool}, AdditionalCompetitors: slices.Clone(group[1:])}
	for _, m := range poolDrawMatches(Pool{ID: poolID, StageID: stageID, CourtID: court, CompetitorIDs: group}) {
		if s.matchIDUsed(m.ID) {
			return LatePlacement{}, fmt.Errorf("new pool match ID is in use")
		}
		p.NewMatchIDs = append(p.NewMatchIDs, m.ID)
	}
	return p, nil
}

func (s *TournamentState) placeLateGroup(p LatePlacement, event EventID) error {
	group := append([]EntityID{p.CompetitorID}, p.AdditionalCompetitors...)
	proposal, err := s.LateGroupPool(p.StageID, p.PoolID, group)
	if err != nil {
		return err
	}
	if proposal.LateOption != p.LateOption || !slices.Equal(proposal.NewMatchIDs, p.NewMatchIDs) || p.DestinationID != "" || p.FriendlyOpponentID != "" {
		return fmt.Errorf("group placement differs from available pool")
	}
	stage := s.Stages[p.StageID]
	pool := Pool{ID: p.PoolID, StageID: stage.ID, CourtID: s.Divisions[stage.DivisionID].CourtID, CompetitorIDs: group}
	s.Pools[pool.ID] = pool
	for _, m := range poolDrawMatches(pool) {
		s.setMatch(m)
	}
	if len(stage.CompetitorIDs) > 0 {
		for _, id := range group {
			if !slices.Contains(stage.CompetitorIDs, id) {
				stage.CompetitorIDs = append(stage.CompetitorIDs, id)
			}
		}
		s.Stages[stage.ID] = stage
	}
	s.LatePlacements = append(s.LatePlacements, p)
	s.refreshSchedule(event)
	return nil
}
