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
	SourceCode  string             `json:"sourceCode,omitempty"`
	Loser       string             `json:"loser"`
	Opponent    string             `json:"opponent,omitempty"`
	Reason      string             `json:"reason,omitempty"`
}

func emptyPlaceReason(source core.Match) string {
	if source.Outcome == nil {
		return "not eligible for consolation"
	}
	switch source.Outcome.Kind {
	case core.OutcomeFusen:
		return "was absent (fusen)"
	case core.OutcomeKiken:
		if source.Outcome.Cause == core.KikenOpponentFoul {
			return "was disqualified for an injury foul"
		}
		return "withdrew due to injury (kiken)"
	default:
		return "not eligible for consolation"
	}
}

func emptyPlaceViews(st core.TournamentState, rows []QueueRow, names map[core.EntityID]string) []emptyPlaceView {
	var out []emptyPlaceView
	labels := make(map[core.EntityID]string, len(rows))
	codes := make(map[core.EntityID]string, len(rows))
	for _, r := range rows {
		labels[r.ID] = r.Label
		codes[r.ID] = r.MatchCode
	}
	for _, r := range rows {
		if r.Started || r.Done || r.Conflict {
			continue
		}
		m := st.Schedule[r.ID]
		for _, side := range []string{"red", "white"} {
			slot, entrant, otherID := m.Red, m.RedID, m.WhiteID
			if side == "white" {
				slot, entrant, otherID = m.White, m.WhiteID, m.RedID
			}
			source := st.Matches[slot.FirstLossOf]
			if slot.FirstLossOf == "" || entrant != "" || source.Result == nil || source.Result.Winner == "" || !source.ResultEvent.Valid() {
				continue
			}
			loser := source.RedID
			if loser == source.Result.Winner {
				loser = source.WhiteID
			}
			dest := r.Group
			if r.Stage != "" && r.Stage != r.Group {
				dest += " · " + r.Stage
			}
			if r.Label != "" {
				dest += " · " + r.Label
			}
			out = append(out, emptyPlaceView{
				Decision:    EmptyPlaceDecision{MatchID: r.ID, Side: side, SourceID: source.ID, Revision: source.ResultEvent.String()},
				Destination: dest,
				Source:      labels[source.ID],
				SourceCode:  codes[source.ID],
				Loser:       names[loser],
				Opponent:    names[otherID],
				Reason:      emptyPlaceReason(source),
			})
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
