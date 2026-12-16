package session

import (
	"strings"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/store"
)

// EmptyPlaceDecision binds the organizer's bye to the signed source result shown for review.
type EmptyPlaceDecision struct {
	MatchID  core.EntityID `json:"matchID"`
	Side     string        `json:"side"`
	SourceID core.EntityID `json:"sourceID"`
	Revision string        `json:"revision"`
}

type emptyPlaceView struct {
	Decision    EmptyPlaceDecision `json:"decision"`
	Destination string             `json:"destination"`
	Source      string             `json:"source"`
	Loser       string             `json:"loser"`
}

func emptyPlaceViews(st core.TournamentState, rows []QueueRow, names map[core.EntityID]string) []emptyPlaceView {
	var out []emptyPlaceView
	labels := make(map[core.EntityID]string, len(rows))
	for _, r := range rows {
		labels[r.ID] = r.Label
	}
	for _, r := range rows {
		if r.Started || r.Done || r.Conflict {
			continue
		}
		m := st.Schedule[r.ID]
		for _, side := range []string{"red", "white"} {
			slot, entrant := m.Red, m.RedID
			if side == "white" {
				slot, entrant = m.White, m.WhiteID
			}
			source := st.Matches[slot.FirstLossOf]
			if slot.FirstLossOf == "" || entrant != "" || source.Result == nil || source.Result.Winner == "" || !source.ResultEvent.Valid() {
				continue
			}
			loser := source.RedID
			if loser == source.Result.Winner {
				loser = source.WhiteID
			}
			out = append(out, emptyPlaceView{Decision: EmptyPlaceDecision{MatchID: r.ID, Side: side, SourceID: source.ID, Revision: source.ResultEvent.String()}, Destination: r.Group + " · " + r.Stage + " · " + r.Label, Source: labels[source.ID], Loser: names[loser]})
		}
	}
	return out
}

// CloseEmptyPlace records an organizer's decision to close an ineligible first-loss feed as a bye.
func (s *Service) CloseEmptyPlace(id, req, initials string, p EmptyPlaceDecision) (View, error) {
	if strings.TrimSpace(req) == "" {
		return View{}, validationError("missing request ID")
	}
	revision, err := core.ParseEventID(p.Revision)
	if err != nil {
		return View{}, validationError("invalid source result revision")
	}
	change := core.FeedChange{ScheduleSlotChange: core.ScheduleSlotChange{MatchID: p.MatchID, Side: p.Side, Slot: core.ScheduleSlot{Bye: true}}, CloseFirstLoss: &core.FirstLossClosure{SourceID: p.SourceID, ResultEvent: revision}}
	return s.change(id, func(l *local) error {
		st, err := l.state()
		if err != nil {
			return err
		}
		op, attr, err := resolveOperator(st, initials, true, false)
		if err != nil {
			return err
		}
		return l.write("close-first-loss/"+req, store.EventDraft{Type: core.FeedRuleDefined, Payload: change, Operator: op, Attribution: attr})
	})
}
