package session

import (
	"encoding/json"
	"errors"
	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/store"
	"strings"
)

// Start starts a free bout with two newly registered entrants.
func (s *Service) Start(id, req, red, white string) (View, error) {
	return s.StartWithIDs(id, req, red, white, "", "")
}

// StartWithIDs starts a free bout, reusing explicitly selected entrants and registering new names.
func (s *Service) StartWithIDs(id, req, red, white, redID, whiteID string) (View, error) {
	red, white = strings.TrimSpace(red), strings.TrimSpace(white)
	if (red == "" && redID == "") || (white == "" && whiteID == "") || strings.TrimSpace(req) == "" {
		return View{}, errors.New("enter both names and a request ID")
	}
	return s.change(id, func(l *local) error {
		bout := stable(id, req, "bout")
		st, err := l.state()
		if err != nil {
			return err
		}
		retry, err := l.db.HasLocalRequest("start/" + req)
		if err != nil {
			return err
		}
		if !retry {
			if err := freeCourt(st); err != nil {
				return err
			}
		}
		a, b := stable(id, req, "red"), stable(id, req, "white")
		if redID != "" {
			a = core.EntityID(redID)
		}
		if whiteID != "" {
			b = core.EntityID(whiteID)
		}
		if a == b {
			return errors.New("choose two different entrants")
		}
		for _, selected := range []string{redID, whiteID} {
			if selected != "" && st.Competitors[core.EntityID(selected)].ID == "" {
				return errors.New("unknown selected entrant")
			}
			if !retry && selected != "" {
				if err := checkReady(st, core.EntityID(selected)); err != nil {
					return err
				}
			}
		}
		var writes []store.WriteRequest
		for _, p := range []struct {
			id         core.EntityID
			side, name string
		}{{a, "red", red}, {b, "white", white}} {
			if p.side == "red" && redID != "" || p.side == "white" && whiteID != "" {
				continue
			}
			writes = append(writes, store.WriteRequest{ID: "pair/" + req + "/" + p.side, Draft: store.EventDraft{Type: core.CompetitorRegistered, Payload: core.Competitor{ID: p.id, PracticeGroup: "Adults", Name: core.Name{Full: p.name, Nafuda: p.name}}}})
		}
		sched := core.MatchDefinition{ID: bout, StageID: stable(id, "stage"), CourtID: stable(id, "court"), Round: 1, RedID: a, WhiteID: b}
		writes = append(writes, store.WriteRequest{ID: "pair/" + req + "/match", Draft: store.EventDraft{Type: core.MatchDefined, Payload: sched}})
		return l.writeBatch(append(writes, callAndStart(req, bout, a, b)...))
	})
}
func checkReady(st core.TournamentState, who core.EntityID) error {
	c := st.Competitors[who]
	if c.Withdrawn || c.NotReady || (c.ExpectedLate && !c.CheckedIn) || len(st.InjuryHolds(who)) != 0 {
		return errors.New("an entrant is unavailable; review the call")
	}
	return nil
}
func freeCourt(st core.TournamentState) error {
	for _, m := range st.Matches {
		if m.Started && m.Result == nil {
			return errors.New("finish the current bout first")
		}
	}
	return nil
}

// StartScheduled calls and starts the pairing the volunteer reviewed.
func (s *Service) StartScheduled(id, req, boutID, expectedRedID, expectedWhiteID string) (View, error) {
	if strings.TrimSpace(req) == "" {
		return View{}, errors.New("missing request ID")
	}
	return s.change(id, func(l *local) error {
		return l.start(req, core.EntityID(boutID), core.EntityID(expectedRedID), core.EntityID(expectedWhiteID))
	})
}
func (l *local) start(req string, id, red, white core.EntityID) error {
	if !red.Valid() || !white.Valid() || red == white {
		return errors.New("two different entrants are required")
	}
	retry, err := l.db.HasLocalRequest("start/" + req)
	if err != nil {
		return err
	}
	if !retry {
		st, err := l.state()
		if err != nil {
			return err
		}
		if err := freeCourt(st); err != nil {
			return err
		}
		if err := readyPair(st, id, red, white, false); err != nil {
			return err
		}
	}
	return l.writeBatch(callAndStart(req, id, red, white))
}
func callAndStart(req string, id, red, white core.EntityID) []store.WriteRequest {
	payload := struct {
		core.MatchRef
		core.BoutParticipants
	}{core.MatchRef{MatchID: id}, core.BoutParticipants{RedID: red, WhiteID: white}}
	return []store.WriteRequest{
		{ID: "call/" + req, Draft: store.EventDraft{Type: core.MatchCalled, Payload: core.MatchRef{MatchID: id}}},
		{ID: "start/" + req, Draft: store.EventDraft{Type: core.MatchStarted, Payload: payload}},
	}
}
func readyPair(st core.TournamentState, id, red, white core.EntityID, forfeit bool) error {
	// Prepare without explicit participants to resolve the currently expected
	// pair, including team positions and elimination feeds after corrections.
	raw, err := st.PrepareMatchPayload(core.MatchStarted, core.MatchRef{MatchID: id}, "", nil)
	if err != nil {
		return err
	}
	var actual core.BoutParticipants
	if err := json.Unmarshal(raw, &actual); err != nil {
		return err
	}
	if !forfeit {
		for _, who := range []core.EntityID{red, white} {
			if err := checkReady(st, who); err != nil {
				return err
			}
		}
		for _, row := range boardFor(st).Queue {
			if row.ID == id && !row.Ready {
				return errors.New("this bout is no longer ready to call")
			}
		}
	}
	if actual.RedID != red || actual.WhiteID != white {
		return errors.New("pairing has changed; review the call again")
	}
	return nil
}
func (s *Service) onBout(id, req, boutID string, fn func(*local, core.Match) error) (View, error) {
	if strings.TrimSpace(req) == "" {
		return View{}, errors.New("missing request ID")
	}
	return s.change(id, func(l *local) error {
		m, ok, err := l.db.CurrentBout(core.EntityID(boutID))
		if err != nil {
			return err
		}
		if !ok || (!m.Started && m.Result == nil) {
			return errors.New("start this bout first")
		}
		return fn(l, m)
	})
}
func sideID(m core.Match, side string) (core.EntityID, error) {
	switch side {
	case "red":
		return m.RedID, nil
	case "white":
		return m.WhiteID, nil
	default:
		return "", errors.New("choose red or white")
	}
}

// Mark appends a point or penalty on the actual court sheet.
func (s *Service) Mark(id, req, boutID, side, target, initials string) (View, error) {
	return s.onBout(id, req, boutID, func(l *local, m core.Match) error {
		who, err := sideID(m, side)
		if err != nil {
			return err
		}
		typ := core.PointAwarded
		switch target {
		case "men", "kote", "do", "tsuki":
		case "hansoku":
			typ = core.HansokuGiven
			target = ""
		default:
			return errors.New("unknown mark")
		}
		return l.write("action/"+req, store.EventDraft{Type: typ, Operator: strings.TrimSpace(initials), Payload: core.ScoreAction{MatchID: m.ID, CompetitorID: who, Target: target}})
	})
}

// Undo removes a mistaken mark from the displayed live revision.
func (s *Service) Undo(id, req, boutID, initials string, target, previous core.EventID) (View, error) {
	return s.UndoMark(id, req, boutID, initials, "Mistaken entry", target, previous)
}

// UndoMark records a mistaken entry, torikeshi, or withdrawn hansoku against its origin.
func (s *Service) UndoMark(id, req, boutID, initials, reason string, target, previous core.EventID) (View, error) {
	if !target.Valid() || !previous.Valid() {
		return View{}, errors.New("select the saved mark to undo")
	}
	return s.onBout(id, req, boutID, func(l *local, m core.Match) error {
		amend := core.MarkAmendment{Target: target}
		e, err := l.db.RecordedEvent(target)
		if err != nil {
			return err
		}
		var p core.ScoreAction
		if err := json.Unmarshal(e.Payload, &p); err != nil {
			return err
		}
		if p.MatchID != m.ID {
			return errors.New("mark belongs to a different bout")
		}
		switch reason {
		case "Torikeshi (referee cancelled point)", "torikeshi":
			if e.Type != core.PointAwarded {
				return errors.New("torikeshi requires a point")
			}
			amend.Mark = &core.ScoreMark{Origin: target, Kind: e.Type, Target: p.Target, CompetitorID: p.CompetitorID, Torikeshi: true}
		case "Withdrawn hansoku", "withdrawn":
			if e.Type != core.HansokuGiven {
				return errors.New("select a hansoku to withdraw")
			}
		case "Mistaken entry", "mistake":
		default:
			return errors.New("choose a reason")
		}
		return l.write("action/"+req, store.EventDraft{Type: core.ScorecardCorrected, Operator: strings.TrimSpace(initials), Supersedes: &previous, Payload: core.ScorecardEdit{MatchID: m.ID, Note: reason, Amendment: &amend}})
	})
}

// Confirm confirms a decision using the live card.
func (s *Service) Confirm(id, req, boutID, decision, initials string) (View, error) {
	return s.result(id, req, boutID, decision, initials, core.ResultPayload{}, nil, nil)
}

// Paper records an official paper result on the current bout.
func (s *Service) Paper(id, req, boutID, decision, initials string, score *core.BoutScore, marks *[]core.ScoreMark) (View, error) {
	return s.result(id, req, boutID, decision, initials, core.ResultPayload{Source: "paper", Score: score, Scorecard: marks, ScoreUnreported: score == nil && marks == nil}, nil, nil)
}

// Correct supersedes a confirmed result using the official sheet.
func (s *Service) Correct(id, req, boutID, decision, initials string, score *core.BoutScore, marks *[]core.ScoreMark, previous core.EventID) (View, error) {
	if !previous.Valid() {
		return View{}, errors.New("select a saved result to correct")
	}
	return s.result(id, req, boutID, decision, initials, core.ResultPayload{Source: "paper", Score: score, Scorecard: marks, ScoreUnreported: score == nil && marks == nil}, &previous, nil)
}
func (s *Service) result(id, req, boutID, decision, initials string, p core.ResultPayload, previous, expectedCard *core.EventID) (View, error) {
	initials = strings.TrimSpace(initials)
	if initials == "" {
		return View{}, errors.New("enter the volunteer's initials")
	}
	return s.onBout(id, req, boutID, func(l *local, m core.Match) error {
		if expectedCard != nil && m.ScorecardEvent != *expectedCard {
			ok, err := l.db.HasLocalRequest("action/" + req)
			if err != nil {
				return err
			}
			if !ok {
				return errors.New("scorecard has changed; review the current marks")
			}
		}
		if err := setDecision(&p, m, decision); err != nil {
			return err
		}
		typ := core.MatchEnded
		if previous != nil {
			typ = core.ResultCorrected
		}
		return l.write("action/"+req, store.EventDraft{Type: typ, Payload: p, Operator: initials, Supersedes: previous})
	})
}

// Result saves a live confirmation or paper entry against the displayed card.
// For a correction, previous names the signed result being superseded.
func (s *Service) Result(id, req, boutID, decision, initials string, p core.ResultPayload, previous, expectedCard *core.EventID) (View, error) {
	return s.result(id, req, boutID, decision, initials, p, previous, expectedCard)
}

func setDecision(p *core.ResultPayload, m core.Match, decision string) error {
	p.MatchID = m.ID
	if decision == "red-fusen" || decision == "white-fusen" {
		affected := m.WhiteID
		if decision == "white-fusen" {
			affected = m.RedID
		}
		p.Outcome = core.RecordedOutcome{Kind: core.OutcomeFusen, Affected: affected}
		return nil
	}
	p.Outcome.Kind = core.OutcomeHikiwake
	if decision != "draw" {
		who, err := sideID(m, decision)
		if err != nil {
			return err
		}
		p.Outcome = core.RecordedOutcome{Kind: core.OutcomePoints, Winner: who}
	}
	return nil
}

// ScheduledPaper records the official result directly against the viewed row.
// It leaves the live court available for another actual bout.
func (s *Service) ScheduledPaper(id, req, boutID, redID, whiteID, decision, initials string, p core.ResultPayload) (View, error) {
	initials = strings.TrimSpace(initials)
	if strings.TrimSpace(req) == "" || initials == "" {
		return View{}, errors.New("request ID and volunteer initials are required")
	}
	m := core.Match{ID: core.EntityID(boutID), RedID: core.EntityID(redID), WhiteID: core.EntityID(whiteID)}
	if !m.RedID.Valid() || !m.WhiteID.Valid() || m.RedID == m.WhiteID {
		return View{}, errors.New("two different entrants are required")
	}
	if err := setDecision(&p, m, decision); err != nil {
		return View{}, err
	}
	return s.change(id, func(l *local) error {
		retry, err := l.db.HasLocalRequest("action/" + req)
		if err != nil {
			return err
		}
		if !retry {
			st, err := l.state()
			if err != nil {
				return err
			}
			if err := readyPair(st, m.ID, m.RedID, m.WhiteID, p.Outcome.Kind == core.OutcomeFusen); err != nil {
				return err
			}
			if actual := st.Matches[m.ID]; actual.Started || actual.Result != nil {
				return errors.New("this row has changed; review the current scorecard")
			}
		}
		payload := struct {
			core.ResultPayload
			core.BoutParticipants
		}{p, core.BoutParticipants{RedID: m.RedID, WhiteID: m.WhiteID}}
		return l.write("action/"+req, store.EventDraft{Type: core.MatchEnded, Payload: payload, Operator: initials})
	})
}
