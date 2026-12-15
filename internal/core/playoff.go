package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// PoolPlayoffPlacement records the finishing order the organizer observed in a playoff.
type PoolPlayoffPlacement struct {
	PoolID   EntityID   `json:"pool_id"`
	Rank     int        `json:"rank"`
	Revision string     `json:"revision"`
	Previous string     `json:"previous,omitempty"`
	Order    []EntityID `json:"order"`
}

// PoolPlayoff is a group of tied competitors and the latest applicable signed decision.
// Previous is the decision that an edit must replace. Initials are empty before a decision.
type PoolPlayoff struct {
	PoolPlayoffPlacement
	Initials string `json:"initials,omitempty"`
}

// PoolPlayoffs offers a decision only where the completed pool's own ranking criteria reach a playoff.
func (s TournamentState) PoolPlayoffs(id EntityID) []PoolPlayoff {
	rows, complete, err := s.rawPoolStandings(id)
	if err != nil || !complete {
		return nil
	}
	return s.poolPlayoffs(id, rows)
}

// PoolStandingsStatus returns the pool's ranked rows and whether every eligible pair has a result.
func (s TournamentState) PoolStandingsStatus(id EntityID) ([]Standing, bool, error) {
	return s.poolStandings(id)
}

func (s TournamentState) poolRevision(id EntityID) string {
	// Including the accepted result events invalidates a decision even after a mark-only correction.
	pool := s.Pools[id]
	div := s.Divisions[s.Stages[pool.StageID].DivisionID]
	refs := map[EntityID]EventID{}
	for mid, m := range s.Matches {
		if m.PoolID == id && m.Result != nil {
			refs[mid] = m.ResultEvent
		}
	}
	exclusions := slices.Sorted(slices.Values(s.PoolExclusions[id]))
	// encoding/json sorts string map keys. Every field below has a total JSON encoding.
	data, _ := json.Marshal(struct {
		Pool       Pool
		Rules      PoolRules
		Results    map[EntityID]EventID
		Exclusions []EntityID
	}{pool, div.PoolRules, refs, exclusions})
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func (s TournamentState) poolPlayoffs(id EntityID, rows []Standing) []PoolPlayoff {
	var decisions []PoolPlayoff
	for _, row := range rows {
		if !row.NeedsPlayoff || row.NeedsScore {
			continue
		}
		if len(decisions) == 0 || decisions[len(decisions)-1].Rank != row.Rank {
			decisions = append(decisions, PoolPlayoff{PoolPlayoffPlacement: PoolPlayoffPlacement{PoolID: id, Rank: row.Rank}})
		}
		i := len(decisions) - 1
		decisions[i].Order = append(decisions[i].Order, row.CompetitorID)
	}
	if len(decisions) == 0 {
		return nil
	}
	revision := s.poolRevision(id)
	for i, group := range decisions {
		decisions[i].Revision = revision
		for _, saved := range s.PlayoffDecisions {
			if saved.PoolID == id && saved.Rank == group.Rank && saved.Revision == revision {
				decisions[i] = saved
				decisions[i].Order = slices.Clone(saved.Order)
			}
		}
	}
	return decisions
}

func (s *TournamentState) recordPoolPlacement(e Event, p PoolPlayoffPlacement) error {
	if strings.TrimSpace(e.Operator) == "" {
		return errors.New("enter the volunteer’s initials")
	}
	for _, group := range s.PoolPlayoffs(p.PoolID) {
		if group.Rank != p.Rank {
			continue
		}
		if group.Revision != p.Revision || group.Previous != p.Previous {
			return errors.New("the pool or playoff decision changed; review the standings again")
		}
		if !slices.Equal(slices.Sorted(slices.Values(group.Order)), slices.Sorted(slices.Values(p.Order))) {
			return errors.New("select every tied competitor exactly once")
		}
		p.Order = slices.Clone(p.Order)
		p.Previous = e.ID.String()
		s.PlayoffDecisions = append(s.PlayoffDecisions, PoolPlayoff{PoolPlayoffPlacement: p, Initials: strings.TrimSpace(e.Operator)})
		s.refreshSchedule(e.ID)
		return nil
	}
	return errors.New("this pool has no completed playoff group at that rank")
}

func (s TournamentState) poolStandings(id EntityID) ([]Standing, bool, error) {
	rows, complete, err := s.rawPoolStandings(id)
	if !complete || err != nil || len(s.PlayoffDecisions) == 0 {
		return rows, complete, err
	}
	for _, group := range s.poolPlayoffs(id, rows) {
		if group.Previous == "" {
			continue
		}
		byID := map[EntityID]int{}
		for i, who := range group.Order {
			byID[who] = group.Rank + i
		}
		for i := range rows {
			if rank, ok := byID[rows[i].CompetitorID]; ok {
				rows[i].Rank = rank
				rows[i].NeedsPlayoff = false
			}
		}
	}
	slices.SortStableFunc(rows, func(a, b Standing) int { return a.Rank - b.Rank })
	return rows, true, nil
}
