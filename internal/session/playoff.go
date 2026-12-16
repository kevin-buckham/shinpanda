package session

import (
	"maps"
	"slices"
	"strings"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/store"
)

// PlayoffPlacement is the HTTP/UI representation of a pool playoff decision.
type PlayoffPlacement struct {
	PoolID   core.EntityID   `json:"poolID"`
	Rank     int             `json:"rank"`
	Revision string          `json:"revision"`
	Previous string          `json:"previous,omitempty"`
	Order    []core.EntityID `json:"order"`
}

type playoffView struct {
	PlayoffPlacement
	Initials string `json:"initials,omitempty"`
	Group    string `json:"group"`
	Stage    string `json:"stage"`
}

func playoffViews(st core.TournamentState) []playoffView {
	var out []playoffView
	for _, id := range slices.Sorted(maps.Keys(st.Pools)) {
		pool := st.Pools[id]
		stage := st.Stages[pool.StageID]
		for _, decision := range st.PoolPlayoffs(id) {
			out = append(out, playoffView{
				PlayoffPlacement: PlayoffPlacement{
					PoolID:   decision.PoolID,
					Rank:     decision.Rank,
					Revision: decision.Revision,
					Previous: decision.Previous,
					Order:    decision.Order,
				},
				Initials: decision.Initials,
				Group:    st.Divisions[stage.DivisionID].Name,
				Stage:    stage.Name,
			})
		}
	}
	return out
}

// RankPool records the organizer's decision against the pool results shown on screen.
func (s *Service) RankPool(id, req, initials string, p PlayoffPlacement) (View, error) {
	if strings.TrimSpace(req) == "" {
		return View{}, validationError("missing request ID")
	}
	payload := core.PoolPlayoffPlacement{
		PoolID:   p.PoolID,
		Rank:     p.Rank,
		Revision: p.Revision,
		Previous: p.Previous,
		Order:    p.Order,
	}
	return s.change(id, func(l *local) error {
		st, err := l.state()
		if err != nil {
			return err
		}
		op, attr, err := resolveOperator(st, initials, true, true)
		if err != nil {
			return err
		}
		return l.write("playoff/"+req, store.EventDraft{Type: core.PoolPlayoffRecorded, Operator: op, Attribution: attr, Payload: payload})
	})
}
