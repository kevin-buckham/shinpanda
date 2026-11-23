package session

import (
	"errors"
	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/store"
	"maps"
	"slices"
	"strings"
)

type playoffView struct {
	core.PoolPlayoff
	Group string `json:"group"`
	Stage string `json:"stage"`
}

func playoffViews(st core.TournamentState) []playoffView {
	var out []playoffView
	for _, id := range slices.Sorted(maps.Keys(st.Pools)) {
		pool := st.Pools[id]
		stage := st.Stages[pool.StageID]
		for _, decision := range st.PoolPlayoffs(id) {
			out = append(out, playoffView{decision, st.Divisions[stage.DivisionID].Name, stage.Name})
		}
	}
	return out
}

// RankPool records the organizer's decision against the pool results shown on screen.
func (s *Service) RankPool(id, req, initials string, p core.PracticePoolPlacement) (View, error) {
	if strings.TrimSpace(req) == "" {
		return View{}, errors.New("missing request ID")
	}
	return s.change(id, func(l *local) error {
		return l.write("playoff/"+req, store.EventDraft{Type: core.PracticePoolRanked, Operator: strings.TrimSpace(initials), Payload: p})
	})
}
