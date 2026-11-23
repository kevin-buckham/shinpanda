package core

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"fmt"
	"maps"
	"math/bits"
	"slices"
)

// DrawDefinition freezes the seed and optional leading seeds for the stage roster.
// PoolCount applies only to PoolsDrawn. Pools are balanced to within one entrant.
type DrawDefinition struct {
	StageID   EntityID   `json:"stage_id"`
	Seed      uint64     `json:"seed"`
	Seeds     []EntityID `json:"seeds,omitempty"`
	PoolCount int        `json:"pool_count,omitempty"`
}

// drawEntityID is a content-derived UUIDv8. The encoding is part of log replay.
func drawEntityID(stage EntityID, kind string, group, index int) EntityID {
	d := sha256.Sum256(fmt.Appendf(nil, "shinpanda/draw/v1/%s/%s/%d/%d", stage, kind, group, index))
	d[6] = (d[6] & 15) | 128
	d[8] = (d[8] & 63) | 128
	return EntityID(fmt.Sprintf("%x-%x-%x-%x-%x", d[:4], d[4:6], d[6:8], d[8:10], d[10:16]))
}

// Ranking each ID by a salted SHA-256 digest is independent of map order and
// of the random-number implementation in future Go versions.
func drawOrder(roster []EntityID, d DrawDefinition) ([]EntityID, error) {
	ranks := make(map[EntityID][32]byte, len(roster))
	for _, id := range roster {
		ranks[id] = sha256.Sum256(fmt.Appendf(nil, "shinpanda/shuffle/v1/%d/%s", d.Seed, id))
	}
	for _, id := range d.Seeds {
		if _, ok := ranks[id]; !ok {
			return nil, fmt.Errorf("duplicate or unknown seed %s", id)
		}
		delete(ranks, id)
	}
	rest := slices.Collect(maps.Keys(ranks))
	slices.SortFunc(rest, func(a, b EntityID) int {
		left, right := ranks[a], ranks[b]
		if c := bytes.Compare(left[:], right[:]); c != 0 {
			return c
		}
		return cmp.Compare(a, b)
	})
	return append(slices.Clone(d.Seeds), rest...), nil
}

// FeedChange uses the same payload as a normal slot change. Closing a
// consolation feed also identifies the result the main table reviewed.
type FeedChange struct {
	ScheduleSlotChange
	CloseFirstLoss *FirstLossClosure `json:"close_first_loss,omitempty"`
}

// FirstLossClosure identifies the reviewed result that left a consolation slot empty.
type FirstLossClosure struct {
	SourceID    EntityID `json:"source_id"`
	ResultEvent EventID  `json:"result_event"`
}

func (s *TournamentState) drawEvent(e Event) error {
	if e.Type == FeedRuleDefined {
		p, err := decode[FeedChange](e)
		if err != nil {
			return err
		}
		if err := s.defineFeed(p); err != nil {
			return err
		}
	} else {
		p, err := decode[DrawDefinition](e)
		if err != nil {
			return err
		}
		if err := s.generateDraw(p, e.Type); err != nil {
			return err
		}
	}
	s.refreshSchedule(e.ID)
	return nil
}

func (s *TournamentState) generateDraw(d DrawDefinition, typ EventType) error {
	stage := s.Stages[d.StageID]
	court := s.Divisions[stage.DivisionID].CourtID
	if stage.ID == "" || s.Courts[court].ID == "" || len(stage.CompetitorIDs) < 2 || !s.validRoster(stage.CompetitorIDs) {
		return fmt.Errorf("draw needs a stage, owning court and at least two registered entrants")
	}
	for _, m := range s.Schedule {
		if m.StageID == stage.ID {
			return fmt.Errorf("stage already scheduled")
		}
	}
	for _, m := range s.Matches {
		if m.StageID == stage.ID {
			return fmt.Errorf("stage already has matches")
		}
	}
	for _, p := range s.Pools {
		if p.StageID == stage.ID {
			return fmt.Errorf("stage already has pools")
		}
	}
	order, err := drawOrder(stage.CompetitorIDs, d)
	if err != nil {
		return err
	}
	// Validate all generated entities before publishing any of them.
	switch {
	case typ == BracketGenerated && stage.Kind == Elimination && d.PoolCount == 0:
		order = s.separateDojos(order, len(d.Seeds), 0)
		bracket := eliminationDraw(stage.ID, court, order)
		for _, m := range bracket {
			if s.matchIDUsed(m.ID) {
				return fmt.Errorf("draw match ID already used")
			}
		}
		for _, m := range bracket {
			s.Schedule[m.ID] = ScheduledMatch{ScheduledMatchDefinition: m}
		}
	case typ == PoolsDrawn && stage.Kind == RoundRobin && d.PoolCount > 0 && d.PoolCount <= len(order):
		order = s.separateDojos(order, len(d.Seeds), d.PoolCount)
		pools := make([]Pool, d.PoolCount)
		for i := range pools {
			id := drawEntityID(stage.ID, "pool", 0, i)
			if s.Pools[id].ID != "" {
				return fmt.Errorf("draw pool ID already used")
			}
			pools[i] = Pool{ID: id, StageID: stage.ID, CourtID: court}
		}
		for i, id := range order {
			p := &pools[i%len(pools)]
			p.CompetitorIDs = append(p.CompetitorIDs, id)
		}
		var bouts []Match
		for _, p := range pools {
			bouts = append(bouts, poolDrawMatches(p)...)
		}
		for _, m := range bouts {
			if s.matchIDUsed(m.ID) {
				return fmt.Errorf("draw match ID already used")
			}
		}
		for _, p := range pools {
			s.Pools[p.ID] = p
		}
		for _, m := range bouts {
			s.setMatch(m)
		}
	default:
		return fmt.Errorf("draw type, pool count or stage format inconsistent")
	}
	return nil
}

func (s *TournamentState) matchIDUsed(id EntityID) bool {
	return s.Matches[id].ID != "" || s.Schedule[id].ID != "" || s.TeamBouts[id] != ""
}

// The circle method pairs opposite seats and rotates all seats except the first.
func poolDrawMatches(p Pool) []Match {
	seats := slices.Clone(p.CompetitorIDs)
	if len(seats)%2 == 1 {
		seats = append(seats, "")
	}
	var bouts []Match
	for round := 1; round < len(seats); round++ {
		for i := 0; i < len(seats)/2; i++ {
			red, white := seats[i], seats[len(seats)-1-i]
			if red == "" || white == "" {
				continue
			}
			bouts = append(bouts, Match{ID: drawEntityID(p.ID, "bout", round, i), StageID: p.StageID, PoolID: p.ID, CourtID: p.CourtID, Round: round, RedID: red, WhiteID: white})
		}
		last := seats[len(seats)-1]
		copy(seats[2:], seats[1:])
		seats[1] = last
	}
	return bouts
}

func seedPositions(count int) []int {
	// Seed positions alternate with their complements at each expansion:
	// 1,2 -> 1,4,2,3 -> 1,8,4,5,2,7,3,6.
	seeds := []int{1, 2}
	for len(seeds) < count {
		expanded := make([]int, 0, len(seeds)*2)
		for _, n := range seeds {
			expanded = append(expanded, n, 2*len(seeds)+1-n)
		}
		seeds = expanded
	}
	return seeds
}

func eliminationDraw(stage, court EntityID, order []EntityID) []ScheduledMatchDefinition {
	seeds := seedPositions(len(order))
	slots := make([]ScheduleSlot, len(seeds))
	for i, n := range seeds {
		if n > len(order) {
			slots[i].Bye = true
		} else {
			slots[i].CompetitorID = order[n-1]
		}
	}
	bouts := make([]ScheduledMatchDefinition, 0, len(slots)-1)
	for round := 1; len(slots) > 1; round++ {
		next := make([]ScheduleSlot, len(slots)/2)
		for i := range next {
			id := drawEntityID(stage, "bracket", round, i)
			bouts = append(bouts, ScheduledMatchDefinition{ID: id, StageID: stage, CourtID: court, Round: round, Position: i + 1, Red: slots[2*i], White: slots[2*i+1]})
			next[i].WinnerOf = id
		}
		slots = next
	}
	return bouts
}

func (s *TournamentState) defineFeed(p FeedChange) error {
	m := s.Schedule[p.MatchID]
	if m.ID == "" || !s.lateBranchOpen(p.MatchID) || !s.validSlot(p.Slot) {
		return fmt.Errorf("feed requires an open schedule branch and a valid source")
	}
	var slot *ScheduleSlot
	switch p.Side {
	case "red":
		slot = &m.Red
	case "white":
		slot = &m.White
	default:
		return fmt.Errorf("unknown feed side")
	}
	if closure := p.CloseFirstLoss; closure != nil {
		actual := s.Matches[closure.SourceID]
		if !p.Slot.Bye || closure.SourceID == "" || slot.FirstLossOf != closure.SourceID ||
			!closure.ResultEvent.Valid() || actual.ResultEvent != closure.ResultEvent ||
			actual.Result == nil || actual.Result.Winner == "" || s.firstLossLoser(closure.SourceID) != "" {
			return fmt.Errorf("bye requires the reviewed first-loss result and an ineligible loser")
		}
		if p.Side == "red" {
			m.RedClosure = closure
		} else {
			m.WhiteClosure = closure
		}
		*slot = p.Slot
		s.Schedule[m.ID] = m
		return nil
	}
	source := slotMatchSource(p.Slot)
	if source == "" && p.Slot.PoolID == "" {
		return fmt.Errorf("expected a winner, loser, first loss or pool rank")
	}
	// Follow incoming edges to keep the match graph acyclic when replacing a slot.
	seen := map[EntityID]bool{}
	pending := []EntityID{source}
	for len(pending) > 0 {
		last := len(pending) - 1
		id := pending[last]
		pending = pending[:last]
		if id == "" || seen[id] {
			continue
		}
		if id == m.ID {
			return fmt.Errorf("feed introduces a cycle")
		}
		seen[id] = true
		up := s.Schedule[id]
		pending = append(pending, slotMatchSource(up.Red), slotMatchSource(up.White))
	}
	*slot = p.Slot
	s.Schedule[m.ID] = m
	return nil
}

func slotMatchSource(p ScheduleSlot) EntityID {
	if p.WinnerOf != "" {
		return p.WinnerOf
	}
	if p.LoserOf != "" {
		return p.LoserOf
	}
	return p.FirstLossOf
}

func (s *TournamentState) poolRank(slot ScheduleSlot) EntityID {
	rows, complete, err := s.poolStandings(slot.PoolID)
	if err != nil || !complete {
		return ""
	}
	var entrant EntityID
	for _, row := range rows {
		if row.Rank == slot.Rank {
			if entrant != "" {
				return ""
			}
			entrant = row.CompetitorID
		}
	}
	return entrant
}

// Place larger dojo groups first, keeping manual seeds fixed. For a ladder,
// minimise same-dojo opponents by earliest possible meeting round, then by
// later rounds. Equal costs retain the recorded draw's slot preference.
func (s *TournamentState) separateDojos(order []EntityID, fixed, pools int) []EntityID {
	counts := map[EntityID]int{}
	drawnSlot := make(map[EntityID]int, len(order))
	for i, id := range order {
		drawnSlot[id] = i
		counts[s.Competitors[id].DojoID]++
	}
	delete(counts, "")
	if len(counts) == 0 {
		return order
	}
	unplaced := slices.Clone(order[fixed:])
	slices.SortStableFunc(unplaced, func(a, b EntityID) int {
		return cmp.Compare(counts[s.Competitors[b].DojoID], counts[s.Competitors[a].DojoID])
	})
	position := make([]int, len(order))
	if pools == 0 {
		for i, rank := range seedPositions(len(order)) {
			if rank <= len(order) {
				position[rank-1] = i
			}
		}
	}
	result := make([]EntityID, len(order))
	copy(result, order[:fixed])
	occupied := map[EntityID][]int{}
	for i, id := range order[:fixed] {
		dojo := s.Competitors[id].DojoID
		occupied[dojo] = append(occupied[dojo], i)
	}
	for _, id := range unplaced {
		dojo := s.Competitors[id].DojoID
		best := -1
		var bestCost []int
		for offset := 0; offset < len(result)-fixed; offset++ {
			i := fixed + (drawnSlot[id]-fixed+offset)%(len(result)-fixed)
			if result[i] != "" {
				continue
			}
			cost := make([]int, bits.Len(uint(len(order)))+1)
			if dojo != "" {
				for _, prior := range occupied[dojo] {
					if pools == 0 {
						round := bits.Len(uint(position[i] ^ position[prior]))
						cost[round]++
					} else if i%pools == prior%pools {
						cost[0]++
					}
				}
			}
			if best < 0 || slices.Compare(cost, bestCost) < 0 {
				best, bestCost = i, cost
			}
		}
		result[best] = id
		occupied[dojo] = append(occupied[dojo], best)
	}
	return result
}
