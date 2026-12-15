package session

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/store"
)

// SideMark represents a scorecard mark identified by side ("red"/"white") rather
// than internal CompetitorID, allowing atomic translation inside the session lock.
type SideMark struct {
	Side      string
	Type      string
	Origin    string
	Torikeshi bool
}

// Start starts a free bout with two newly registered entrants.
func (s *Service) Start(id, req, red, white string) (View, error) {
	return s.StartWithIDs(id, req, red, white, "", "")
}

// StartWithIDs starts a free bout, reusing explicitly selected entrants and registering new names.
func (s *Service) StartWithIDs(id, req, red, white, redID, whiteID string) (View, error) {
	red, white = strings.TrimSpace(red), strings.TrimSpace(white)
	if (red == "" && redID == "") || (white == "" && whiteID == "") || strings.TrimSpace(req) == "" {
		return View{}, validationError("enter both names and a request ID")
	}
	return s.change(id, func(l *local) error {
		bout := stable(id, req, "bout")
		st, err := l.state()
		if err != nil {
			return err
		}
		courtID := l.courtID(st)
		retry, err := l.hasAppliedRequest("start/" + req)
		if err != nil {
			return err
		}
		if !retry {
			if err := freeCourt(st, courtID); err != nil {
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
			return validationError("choose two different entrants")
		}
		for _, selected := range []string{redID, whiteID} {
			if selected != "" && st.Competitors[core.EntityID(selected)].ID == "" {
				return notFoundError("unknown selected entrant", nil)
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
			writes = append(writes, store.WriteRequest{ID: "pair/" + req + "/" + p.side, Draft: store.EventDraft{Type: core.CompetitorRegistered, Payload: core.Competitor{ID: p.id, DivisionGroup: "Adults", Name: core.Name{Full: p.name, Nafuda: p.name}}}})
		}
		sched := core.MatchDefinition{ID: bout, StageID: stable(id, "stage"), CourtID: courtID, Round: 1, RedID: a, WhiteID: b}
		writes = append(writes, store.WriteRequest{ID: "pair/" + req + "/match", Draft: store.EventDraft{Type: core.MatchDefined, Payload: sched}})
		return l.writeBatch(append(writes, callAndStart(req, bout, a, b)...))
	})
}

func checkReady(st core.TournamentState, who core.EntityID) error {
	c := st.Competitors[who]
	if c.Withdrawn || c.NotReady || (c.ExpectedLate && !c.CheckedIn) || len(st.InjuryHolds(who)) != 0 {
		return conflictError("an entrant is unavailable; review the call")
	}
	return nil
}

func freeCourt(st core.TournamentState, courtID core.EntityID) error {
	for _, m := range st.Matches {
		if m.CourtID == courtID && m.Started && m.Result == nil {
			return conflictError("finish the current bout first")
		}
	}
	return nil
}

// StartScheduled calls and starts the pairing the volunteer reviewed.
func (s *Service) StartScheduled(id, req, boutID, expectedRedID, expectedWhiteID string) (View, error) {
	if strings.TrimSpace(req) == "" {
		return View{}, validationError("missing request ID")
	}
	return s.change(id, func(l *local) error {
		return l.start(req, core.EntityID(boutID), core.EntityID(expectedRedID), core.EntityID(expectedWhiteID))
	})
}

func (l *local) start(req string, id, red, white core.EntityID) error {
	if !red.Valid() || !white.Valid() || red == white {
		return validationError("two different entrants are required")
	}
	retry, err := l.hasAppliedRequest("start/" + req)
	if err != nil {
		return err
	}
	if !retry {
		st, err := l.state()
		if err != nil {
			return err
		}
		if err := freeCourt(st, l.courtID(st)); err != nil {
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
		return conflictError(err.Error())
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
				return conflictError("this bout is no longer ready to call")
			}
		}
	}
	if actual.RedID != red || actual.WhiteID != white {
		return staleError("pairing has changed; review the call again")
	}
	return nil
}

func (s *Service) onBout(id, req, boutID string, fn func(*local, core.Match) error) (View, error) {
	if strings.TrimSpace(req) == "" {
		return View{}, validationError("missing request ID")
	}
	return s.change(id, func(l *local) error {
		m, ok, err := l.db.CurrentBout(core.EntityID(boutID))
		if err != nil {
			return err
		}
		if !ok || (!m.Started && m.Result == nil) {
			return conflictError("start this bout first")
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
		return "", validationError("choose red or white")
	}
}

func convertSideMarks(m core.Match, in []SideMark) ([]core.ScoreMark, error) {
	out := make([]core.ScoreMark, 0, len(in))
	for _, item := range in {
		if item.Type == "encho" {
			if item.Torikeshi {
				return nil, validationError("torikeshi applies to a point")
			}
			mark := core.ScoreMark{Kind: core.EnchoStarted}
			if item.Origin != "" {
				origin, err := core.ParseEventID(item.Origin)
				if err != nil {
					return nil, validationError("invalid mark origin")
				}
				mark.Origin = origin
			}
			out = append(out, mark)
			continue
		}
		who, err := sideID(m, item.Side)
		if err != nil {
			return nil, err
		}
		mark := core.ScoreMark{Kind: core.PointAwarded, CompetitorID: who, Target: item.Type, Torikeshi: item.Torikeshi}
		switch item.Type {
		case "men", "kote", "do", "tsuki":
		case "hansoku":
			if item.Torikeshi {
				return nil, validationError("torikeshi applies to a point")
			}
			mark.Kind = core.HansokuGiven
			mark.Target = ""
		default:
			return nil, validationError("unknown mark")
		}
		if item.Origin != "" {
			origin, err := core.ParseEventID(item.Origin)
			if err != nil {
				return nil, validationError("invalid mark origin")
			}
			mark.Origin = origin
		}
		out = append(out, mark)
	}
	return out, nil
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
			return validationError("unknown mark")
		}
		return l.write("action/"+req, store.EventDraft{Type: typ, Operator: strings.TrimSpace(initials), Payload: core.ScoreAction{MatchID: m.ID, CompetitorID: who, Target: target}})
	})
}

// Undo removes a mistaken mark from the displayed live revision.
func (s *Service) Undo(id, req, boutID, initials string, target, previous core.EventID) (View, error) {
	return s.UndoMark(id, req, boutID, initials, "mistake", target, previous)
}

func canonicalUndoReason(reason string) (string, error) {
	switch reason {
	case "Torikeshi (referee cancelled point)", "torikeshi":
		return "torikeshi", nil
	case "Withdrawn hansoku", "withdrawn", "withdrawn_hansoku":
		return "withdrawn_hansoku", nil
	case "Mistaken entry", "mistake":
		return "mistake", nil
	default:
		return "", validationError("choose a reason")
	}
}

// UndoMark records a mistaken entry, torikeshi, or withdrawn hansoku against its origin.
func (s *Service) UndoMark(id, req, boutID, initials, reason string, target, previous core.EventID) (View, error) {
	if !target.Valid() || !previous.Valid() {
		return View{}, validationError("select the saved mark to undo")
	}
	code, err := canonicalUndoReason(reason)
	if err != nil {
		return View{}, err
	}
	return s.onBout(id, req, boutID, func(l *local, m core.Match) error {
		amend := core.MarkAmendment{Target: target}
		e, err := l.db.RecordedEvent(target)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return notFoundError("selected mark was not found", err)
			}
			return err
		}
		var p core.ScoreAction
		if err := json.Unmarshal(e.Payload, &p); err != nil {
			return err
		}
		if p.MatchID != m.ID {
			return validationError("mark belongs to a different bout")
		}
		switch code {
		case "torikeshi":
			if e.Type != core.PointAwarded {
				return validationError("torikeshi requires a point")
			}
			amend.Mark = &core.ScoreMark{Origin: target, Kind: e.Type, Target: p.Target, CompetitorID: p.CompetitorID, Torikeshi: true}
		case "withdrawn_hansoku":
			if e.Type != core.HansokuGiven {
				return validationError("select a hansoku to withdraw")
			}
		case "mistake":
		}
		return l.write("action/"+req, store.EventDraft{Type: core.ScorecardCorrected, Operator: strings.TrimSpace(initials), Supersedes: &previous, Payload: core.ScorecardEdit{MatchID: m.ID, Note: code, Amendment: &amend}})
	})
}

// Confirm confirms a decision using the live card.
func (s *Service) Confirm(id, req, boutID, decision, initials string) (View, error) {
	return s.result(id, req, boutID, decision, initials, core.ResultPayload{}, nil, nil, nil)
}

// Paper records an official paper result on the current bout.
func (s *Service) Paper(id, req, boutID, decision, initials string, score *core.BoutScore, marks *[]core.ScoreMark) (View, error) {
	return s.result(id, req, boutID, decision, initials, core.ResultPayload{Source: "paper", Score: score, Scorecard: marks, ScoreUnreported: score == nil && marks == nil}, nil, nil, nil)
}

// Correct supersedes a confirmed result using the official sheet.
func (s *Service) Correct(id, req, boutID, decision, initials string, score *core.BoutScore, marks *[]core.ScoreMark, previous core.EventID) (View, error) {
	if !previous.Valid() {
		return View{}, validationError("select a saved result to correct")
	}
	return s.result(id, req, boutID, decision, initials, core.ResultPayload{Source: "paper", Score: score, Scorecard: marks, ScoreUnreported: score == nil && marks == nil}, &previous, nil, nil)
}

func (s *Service) result(id, req, boutID, decision, initials string, p core.ResultPayload, previous, expectedCard *core.EventID, sideMarks *[]SideMark) (View, error) {
	initials = strings.TrimSpace(initials)
	if initials == "" {
		return View{}, validationError("enter the volunteer's initials")
	}
	return s.onBout(id, req, boutID, func(l *local, m core.Match) error {
		if expectedCard != nil && m.ScorecardEvent != *expectedCard {
			ok, err := l.hasAppliedRequest("action/" + req)
			if err != nil {
				return err
			}
			if !ok {
				return staleError("scorecard has changed; review the current marks")
			}
		}
		if sideMarks != nil {
			marks, err := convertSideMarks(m, *sideMarks)
			if err != nil {
				return err
			}
			p.Scorecard = &marks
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
	return s.result(id, req, boutID, decision, initials, p, previous, expectedCard, nil)
}

// ResultWithSideMarks resolves side-labeled marks atomically inside the bout lock
// before recording a paper confirmation or result correction.
func (s *Service) ResultWithSideMarks(id, req, boutID, decision, initials string, p core.ResultPayload, sideMarks *[]SideMark, previous, expectedCard *core.EventID) (View, error) {
	return s.result(id, req, boutID, decision, initials, p, previous, expectedCard, sideMarks)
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
	return s.ScheduledPaperWithSideMarks(id, req, boutID, redID, whiteID, decision, initials, p, nil)
}

// ScheduledPaperWithSideMarks translates side-labeled marks for a scheduled row
// and records the official result atomically without occupying the live court.
func (s *Service) ScheduledPaperWithSideMarks(id, req, boutID, redID, whiteID, decision, initials string, p core.ResultPayload, sideMarks *[]SideMark) (View, error) {
	initials = strings.TrimSpace(initials)
	if strings.TrimSpace(req) == "" || initials == "" {
		return View{}, validationError("request ID and volunteer initials are required")
	}
	m := core.Match{ID: core.EntityID(boutID), RedID: core.EntityID(redID), WhiteID: core.EntityID(whiteID)}
	if !m.RedID.Valid() || !m.WhiteID.Valid() || m.RedID == m.WhiteID {
		return View{}, validationError("two different entrants are required")
	}
	if sideMarks != nil {
		marks, err := convertSideMarks(m, *sideMarks)
		if err != nil {
			return View{}, err
		}
		p.Scorecard = &marks
	}
	if err := setDecision(&p, m, decision); err != nil {
		return View{}, err
	}
	return s.change(id, func(l *local) error {
		retry, err := l.hasAppliedRequest("action/" + req)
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
				return staleError("this row has changed; review the current scorecard")
			}
		}
		payload := struct {
			core.ResultPayload
			core.BoutParticipants
		}{p, core.BoutParticipants{RedID: m.RedID, WhiteID: m.WhiteID}}
		return l.write("action/"+req, store.EventDraft{Type: core.MatchEnded, Payload: payload, Operator: initials})
	})
}
