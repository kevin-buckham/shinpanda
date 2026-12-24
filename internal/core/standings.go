package core

import (
	"cmp"
	"fmt"
	"math"
	"slices"
)

// Tiebreak is a single step applied independently to each still-tied group.
type Tiebreak string

// Pool ranking criteria, in the vocabulary stored in the event log.
const (
	TiebreakWins         Tiebreak = "wins"
	TiebreakHeadToHead   Tiebreak = "head_to_head"
	TiebreakIpponFor     Tiebreak = "ippon_for"
	TiebreakIpponAgainst Tiebreak = "ippon_against"
	TiebreakPlayoff      Tiebreak = "playoff"
)

// PoolRules sets the ranking criteria and the points awarded for wins and draws.
type PoolRules struct {
	TiebreakOrder []Tiebreak `json:"tiebreak_order,omitempty"`
	WinPoints     *int       `json:"win_points,omitempty"`
	DrawPoints    *int       `json:"draw_points,omitempty"`
}

// Validate checks scoring weights and the order of the ranking criteria.
func (r PoolRules) Validate() error {
	if (r.WinPoints != nil && *r.WinPoints < 0) || (r.DrawPoints != nil && *r.DrawPoints < 0) {
		return fmt.Errorf("pool win and draw points must be nonnegative")
	}
	seen := make(map[Tiebreak]bool)
	for i, criterion := range r.TiebreakOrder {
		switch criterion {
		case TiebreakWins, TiebreakHeadToHead, TiebreakIpponFor, TiebreakIpponAgainst:
		case TiebreakPlayoff:
			if i+1 != len(r.TiebreakOrder) {
				return fmt.Errorf("play-off must be the final pool tiebreak")
			}
		default:
			return fmt.Errorf("unknown pool tiebreak %q", criterion)
		}
		if seen[criterion] {
			return fmt.Errorf("duplicate pool tiebreak %q", criterion)
		}
		seen[criterion] = true
	}
	return nil
}

// Standing uses competition ranks, so joint first place is followed by third.
// Equal ranks appear in competitor ID order for repeatable display.
type Standing struct {
	CompetitorID           EntityID
	Rank                   int
	Wins, Draws, Losses    int
	Points                 int
	IpponFor, IpponAgainst int
	NeedsPlayoff           bool
	ScoreUnreported        bool `json:",omitempty"`
	NeedsScore             bool `json:",omitempty"`
}

type poolPair struct{ first, second EntityID }

func addPoolTotal(total *int, delta int) bool {
	if delta < 0 || *total > math.MaxInt-delta {
		return false
	}
	*total += delta
	return true
}

// PoolStandings derives a fresh table from the roster and confirmed results.
// Win and eligible draw weights default to two and one respectively.
func (s TournamentState) PoolStandings(poolID EntityID) ([]Standing, error) {
	rows, _, err := s.poolStandings(poolID)
	return rows, err
}

func (s TournamentState) rawPoolStandings(poolID EntityID) ([]Standing, bool, error) {
	pool, ok := s.Pools[poolID]
	if !ok {
		return nil, false, fmt.Errorf("pool %q unavailable", poolID)
	}
	stage, ok := s.Stages[pool.StageID]
	if !ok || stage.Kind != RoundRobin {
		return nil, false, fmt.Errorf("round-robin stage %q unavailable", pool.StageID)
	}
	div, ok := s.Divisions[stage.DivisionID]
	if !ok {
		return nil, false, fmt.Errorf("pool %q missing division %q", poolID, stage.DivisionID)
	}
	rules := div.PoolRules
	if err := rules.Validate(); err != nil {
		return nil, false, fmt.Errorf("pool %q: %w", poolID, err)
	}
	win, draw := 2, 1
	if rules.WinPoints != nil {
		win = *rules.WinPoints
	}
	if rules.DrawPoints != nil {
		draw = *rules.DrawPoints
	}
	entries := make(map[EntityID]*Standing, len(pool.CompetitorIDs))
	for _, id := range pool.CompetitorIDs {
		if slices.Contains(s.PoolExclusions[poolID], id) {
			continue
		}
		if _, ok := entries[id]; ok {
			return nil, false, fmt.Errorf("duplicate competitor %q in pool %q", id, poolID)
		}
		entries[id] = &Standing{CompetitorID: id}
	}
	duels := make(map[poolPair]int)
	played := make(map[poolPair]bool)
	for _, m := range s.Matches {
		if m.PoolID != poolID || m.Result == nil || slices.Contains(s.PoolExclusions[poolID], m.RedID) || slices.Contains(s.PoolExclusions[poolID], m.WhiteID) {
			continue
		}
		result := m.Result
		if result.Kind == OutcomePoints && result.Winner == "" {
			continue // A level score alone records neither a winner nor a draw.
		}
		red, white := entries[m.RedID], entries[m.WhiteID]
		if red == nil || white == nil || red == white {
			return nil, false, fmt.Errorf("pool %q has a result with invalid participants", poolID)
		}
		played[poolPair{min(m.RedID, m.WhiteID), max(m.RedID, m.WhiteID)}] = true
		if result.ScoreUnreported && result.Kind != OutcomeFusen {
			red.ScoreUnreported = true
			white.ScoreUnreported = true
		} else if !addPoolTotal(&red.IpponFor, result.RedIppon) || !addPoolTotal(&red.IpponAgainst, result.WhiteIppon) ||
			!addPoolTotal(&white.IpponFor, result.WhiteIppon) || !addPoolTotal(&white.IpponAgainst, result.RedIppon) {
			return nil, false, fmt.Errorf("pool %q standings totals out of range", poolID)
		}
		if result.Kind == OutcomeHikiwake {
			red.Draws++
			white.Draws++
			if m.Rules != nil && m.Rules.Tie.AllowHikiwake && (!addPoolTotal(&red.Points, draw) || !addPoolTotal(&white.Points, draw)) {
				return nil, false, fmt.Errorf("pool %q standings totals out of range", poolID)
			}
			continue
		}
		winner, loser := red, white
		switch result.Winner {
		case m.RedID:
		case m.WhiteID:
			winner, loser = white, red
		default:
			return nil, false, fmt.Errorf("pool %q has a winner outside the bout", poolID)
		}
		winner.Wins++
		if !addPoolTotal(&winner.Points, win) {
			return nil, false, fmt.Errorf("pool %q standings totals out of range", poolID)
		}
		loser.Losses++
		duels[poolPair{winner.CompetitorID, loser.CompetitorID}]++
	}
	rows := make([]Standing, 0, len(entries))
	for _, r := range entries {
		rows = append(rows, *r)
	}
	slices.SortFunc(rows, func(a, b Standing) int { return cmp.Compare(a.CompetitorID, b.CompetitorID) })
	order := rules.TiebreakOrder
	if len(order) == 0 {
		order = []Tiebreak{TiebreakWins, TiebreakHeadToHead, TiebreakIpponFor, TiebreakIpponAgainst, TiebreakPlayoff}
	}
	n := int64(len(rows))
	complete := int64(len(played)) == n*(n-1)/2
	rankPoolGroup(rows, 1, order, duels, complete)
	return rows, complete, nil
}

func rankPoolGroup(group []Standing, rank int, order []Tiebreak, duels map[poolPair]int, complete bool) {
	if len(group) <= 1 || len(order) == 0 || order[0] == TiebreakPlayoff {
		for i := range group {
			group[i].Rank = rank
			group[i].NeedsPlayoff = complete && len(group) > 1 && len(order) > 0 && order[0] == TiebreakPlayoff
		}
		return
	}
	criterion := order[0]
	if (criterion == TiebreakIpponFor || criterion == TiebreakIpponAgainst) && slices.ContainsFunc(group, func(r Standing) bool { return r.ScoreUnreported }) {
		for i := range group {
			group[i].Rank = rank
			group[i].NeedsScore = true
		}
		return
	}
	if criterion == TiebreakHeadToHead && len(group) != 2 {
		rankPoolGroup(group, rank, order[1:], duels, complete)
		return
	}
	first, second := group[0].CompetitorID, group[1].CompetitorID
	value := func(r Standing) int {
		switch criterion {
		case TiebreakWins:
			return r.Points
		case TiebreakHeadToHead:
			if r.CompetitorID == first {
				return duels[poolPair{first, second}]
			}
			return duels[poolPair{second, first}]
		case TiebreakIpponFor:
			return r.IpponFor
		case TiebreakIpponAgainst:
			return -r.IpponAgainst
		case TiebreakPlayoff:
			return 0
		}
		return 0
	}
	slices.SortStableFunc(group, func(a, b Standing) int { return cmp.Compare(value(b), value(a)) })
	for start := 0; start < len(group); {
		end := start + 1
		for end < len(group) && value(group[end]) == value(group[start]) {
			end++
		}
		rankPoolGroup(group[start:end], rank+start, order[1:], duels, complete)
		start = end
	}
}
