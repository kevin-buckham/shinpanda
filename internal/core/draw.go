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

// DrawEntityID derives a deterministic content-addressed UUIDv8 for draw entities.
func DrawEntityID(stage EntityID, kind string, group, index int) EntityID {
	return drawEntityID(stage, kind, group, index)
}

// PoolDrawMatchDefs returns the round-robin match definitions for a pool using the circle method.
func PoolDrawMatchDefs(p Pool) []MatchDefinition {
	matches := poolDrawMatches(p)
	out := make([]MatchDefinition, len(matches))
	for i, m := range matches {
		out[i] = MatchDefinition{ID: m.ID, StageID: m.StageID, PoolID: m.PoolID, CourtID: m.CourtID, Round: m.Round, RedID: m.RedID, WhiteID: m.WhiteID}
	}
	return out
}

// EliminationDrawMatches returns the scheduled bracket pairings for an elimination stage.
func EliminationDrawMatches(stage, court EntityID, order []EntityID) []ScheduledMatchDefinition {
	return eliminationDraw(stage, court, order)
}

// OpeningSplitDraw holds the canonical entities for an opening-pairs championship/consolation draw.
type OpeningSplitDraw struct {
	Stages   []Stage
	Pools    []Pool
	Matches  []MatchDefinition
	Schedule []ScheduledMatchDefinition
}

// OpeningSplitPlan deterministically plans opening pairs (plus an opening 3-person pool when odd),
// a championship ladder, and a first-loss consolation ladder.
func OpeningSplitPlan(divisionID, courtID EntityID, mainName, consolationName, openingPoolName string, entrants []EntityID) OpeningSplitDraw {
	var out OpeningSplitDraw
	if len(entrants) < 2 {
		return out
	}
	mainID := drawEntityID(divisionID, "main", 0, 0)
	consID := drawEntityID(divisionID, "consolation", 0, 0)
	out.Stages = append(out.Stages,
		Stage{ID: mainID, DivisionID: divisionID, Name: mainName, Kind: Elimination, CompetitorIDs: slices.Clone(entrants)},
		Stage{ID: consID, DivisionID: divisionID, Name: consolationName, Kind: Elimination, ConsolationOf: mainID},
	)
	add := func(stageID EntityID, round, pos int, red, white ScheduleSlot) EntityID {
		mid := drawEntityID(stageID, "match", round, pos)
		out.Schedule = append(out.Schedule, ScheduledMatchDefinition{ID: mid, StageID: stageID, CourtID: courtID, Round: round, Position: pos, Red: red, White: white})
		return mid
	}
	ladder := func(stageID EntityID, round int, field []ScheduleSlot) {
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
					next[i] = ScheduleSlot{WinnerOf: add(stageID, round, i+1, r, w)}
				}
			}
			slots = next
			round++
		}
	}
	direct := make([]ScheduleSlot, len(entrants))
	for i, id := range entrants {
		direct[i] = ScheduleSlot{CompetitorID: id}
	}
	var upper, lower []ScheduleSlot
	paired := len(direct)
	if paired%2 == 1 {
		paired -= 3
	}
	for i := 0; i < paired; i += 2 {
		mid := add(mainID, 1, i/2+1, direct[i], direct[i+1])
		upper = append(upper, ScheduleSlot{WinnerOf: mid})
		lower = append(lower, ScheduleSlot{FirstLossOf: mid})
	}
	if paired < len(direct) {
		poolStageID := drawEntityID(divisionID, "opening-pool", 0, 0)
		poolEntrants := slices.Clone(entrants[paired:])
		out.Stages = append(out.Stages, Stage{
			ID: poolStageID, DivisionID: divisionID, Name: openingPoolName, Kind: RoundRobin,
			Rules:         RuleOverride{Tie: &TiePolicy{AllowHikiwake: true, AfterEncho: OutcomeHikiwake}},
			CompetitorIDs: poolEntrants,
		})
		pool := Pool{ID: drawEntityID(poolStageID, "pool", 0, 0), StageID: poolStageID, CourtID: courtID, CompetitorIDs: poolEntrants}
		out.Pools = append(out.Pools, pool)
		out.Matches = append(out.Matches, PoolDrawMatchDefs(pool)...)
		upper = append(upper, ScheduleSlot{PoolID: pool.ID, Rank: 1})
		for _, rank := range []int{2, 3} {
			lower = append(lower, ScheduleSlot{PoolID: pool.ID, Rank: rank})
		}
	}
	ladder(consID, 1, lower)
	ladder(mainID, 2, upper)
	return out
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

// PreviewDrawOrder deterministically shuffles roster with seed and applies best-effort dojo separation.
// Pass pools > 0 for pool/group separation, pools == -1 for opening-split adjacent pairs, or 0 for bracket seeds.
func (s TournamentState) PreviewDrawOrder(roster []EntityID, seed uint64, seeds []EntityID, pools int) ([]EntityID, error) {
	if len(roster) < 2 {
		return slices.Clone(roster), nil
	}
	order, err := drawOrder(roster, DrawDefinition{Seed: seed, Seeds: seeds})
	if err != nil {
		return nil, err
	}
	copyState := s
	if pools < 0 {
		// Opening-split pairs adjacent elements (and groups the trailing 3 into an opening pool when odd).
		// Separate dojos across pair buckets, then lay each bucket out sequentially with the 3-person group last.
		pairGroups := len(order) / 2
		if len(order)%2 == 1 {
			pairGroups = (len(order)-3)/2 + 1
		}
		if pairGroups < 1 {
			pairGroups = 1
		}
		grouped := copyState.separateDojos(order, len(seeds), pairGroups)
		buckets := make([][]EntityID, pairGroups)
		for i, id := range grouped {
			buckets[i%pairGroups] = append(buckets[i%pairGroups], id)
		}
		// Keep any 3-person group at the end so OpeningSplitPlan puts it in the opening pool.
		slices.SortStableFunc(buckets, func(a, b []EntityID) int {
			return cmp.Compare(len(a), len(b))
		})
		flat := make([]EntityID, 0, len(order))
		for _, b := range buckets {
			flat = append(flat, b...)
		}
		return flat, nil
	}
	return copyState.separateDojos(order, len(seeds), pools), nil
}

// SameDojoOpeningPairs counts opening-round pairings between competitors sharing the same dojo.
func (s TournamentState) SameDojoOpeningPairs(order []EntityID, format string) int {
	if len(order) < 2 {
		return 0
	}
	same := func(a, b EntityID) bool {
		if a == "" || b == "" {
			return false
		}
		da, db := s.Competitors[a].DojoID, s.Competitors[b].DojoID
		return da != "" && da == db
	}
	count := 0
	switch format {
	case "single":
		seeds := seedPositions(len(order))
		for i := 0; i+1 < len(seeds); i += 2 {
			var red, white EntityID
			if seeds[i] <= len(order) {
				red = order[seeds[i]-1]
			}
			if seeds[i+1] <= len(order) {
				white = order[seeds[i+1]-1]
			}
			if same(red, white) {
				count++
			}
		}
	case "opening-split":
		paired := len(order)
		if paired%2 == 1 {
			paired -= 3
		}
		for i := 0; i+1 < paired; i += 2 {
			if same(order[i], order[i+1]) {
				count++
			}
		}
		if paired < len(order) {
			for i := paired; i < len(order); i++ {
				for j := i + 1; j < len(order); j++ {
					if same(order[i], order[j]) {
						count++
					}
				}
			}
		}
	}
	return count
}
