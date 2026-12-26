package session

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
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
	name := c.Name.Full
	if name == "" {
		name = "This competitor"
	}
	if len(st.InjuryHolds(who)) != 0 {
		return conflictError(name + " is on injury hold. Record medical clearance in Competitors first.")
	}
	if c.Withdrawn {
		return conflictError(name + " is marked withdrawn.")
	}
	if c.NotReady || (c.ExpectedLate && !c.CheckedIn) {
		return conflictError(name + " is marked temporarily away. Mark them Ready in Competitors first.")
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

// StartScheduled calls and starts the pairing the volunteer reviewed, rotating earlier bouts in the round.
func (s *Service) StartScheduled(id, req, boutID, expectedRedID, expectedWhiteID string) (View, error) {
	return s.StartScheduledWithOptions(id, req, boutID, expectedRedID, expectedWhiteID, true)
}

// StartScheduledWithOptions calls and starts the pairing the volunteer reviewed.
// When rotate is false, earlier skipped bouts in the same round remain up next.
func (s *Service) StartScheduledWithOptions(id, req, boutID, expectedRedID, expectedWhiteID string, rotate bool) (View, error) {
	if strings.TrimSpace(req) == "" {
		return View{}, validationError("missing request ID")
	}
	return s.change(id, func(l *local) error {
		return l.start(req, core.EntityID(boutID), core.EntityID(expectedRedID), core.EntityID(expectedWhiteID), rotate)
	})
}

func checkNotFightingElsewhere(st core.TournamentState, matchID core.EntityID, who core.EntityID) error {
	for _, m := range st.Matches {
		if m.ID == matchID || !m.Started || m.Result != nil {
			continue
		}
		if m.RedID == who || m.WhiteID == who {
			name := st.Competitors[who].Name.Full
			if name == "" {
				name = "This competitor"
			}
			cName := st.Courts[m.CourtID].Name
			if cName == "" {
				cName = "another court"
			}
			return conflictError(fmt.Sprintf("%s is currently fighting on %s. Finish that bout first.", name, cName))
		}
	}
	return nil
}

func (l *local) start(req string, id, red, white core.EntityID, rotate bool) error {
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
		// Check ownership & court availability against the match's ACTUAL assigned court.
		targetCourt := l.courtID(st)
		if m, ok := st.Matches[id]; ok && m.CourtID != "" {
			targetCourt = m.CourtID
		} else if p, ok := st.Schedule[id]; ok && p.CourtID != "" {
			targetCourt = p.CourtID
		}
		if targetCourt == "" {
			return conflictError("This laptop is not assigned to a court yet. Ask Head Table to assign a court first.")
		}
		if c, ok := st.Courts[targetCourt]; ok && c.DeviceID != "" && c.DeviceID != l.device {
			cName := c.Name
			if cName == "" {
				cName = "another court"
			}
			return conflictError(fmt.Sprintf("This bout is assigned to %s. Ask Head Table to move it to your court first.", cName))
		}
		if err := freeCourt(st, targetCourt); err != nil {
			return err
		}
		if err := readyPair(st, id, red, white, false); err != nil {
			return err
		}
		for _, who := range []core.EntityID{red, white} {
			if err := checkNotFightingElsewhere(st, id, who); err != nil {
				return err
			}
		}
	}
	return l.writeBatch(callAndStartWithOrder(req, id, red, white, !rotate))
}

func callAndStart(req string, id, red, white core.EntityID) []store.WriteRequest {
	return callAndStartWithOrder(req, id, red, white, false)
}

func callAndStartWithOrder(req string, id, red, white core.EntityID, keepOrder bool) []store.WriteRequest {
	payload := struct {
		core.MatchRef
		core.BoutParticipants
		KeepOrder bool `json:"keep_order,omitempty"`
	}{core.MatchRef{MatchID: id}, core.BoutParticipants{RedID: red, WhiteID: white}, keepOrder}
	return []store.WriteRequest{
		{ID: "call/" + req, Draft: store.EventDraft{Type: core.MatchCalled, Payload: core.MatchRef{MatchID: id}}},
		{ID: "start/" + req, Draft: store.EventDraft{Type: core.MatchStarted, Payload: payload}},
	}
}

func readyPair(st core.TournamentState, id, red, white core.EntityID, paperMode bool) error {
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
	if actual.RedID != red || actual.WhiteID != white {
		return staleError("pairing has changed; review the call again")
	}
	if !paperMode {
		for _, who := range []core.EntityID{red, white} {
			if err := checkReady(st, who); err != nil {
				return err
			}
		}
		// Never hard-block live calls simply because an earlier round or play-in is still open;
		// only block if there is an unresolved participant conflict or missing competitor.
		if p, ok := st.Schedule[id]; ok && p.ParticipantConflict {
			return conflictError("this pairing is under review after a correction")
		}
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

func resolveOperator(st core.TournamentState, raw string, isCorrectionOrOverride, coreRequiresOperator bool) (string, *core.Attribution, error) {
	op := strings.TrimSpace(raw)
	if op != "" {
		return op, &core.Attribution{Actor: core.PersonReference{DisplayName: op}}, nil
	}
	switch st.Attribution() {
	case core.AttributionAll:
		return "", nil, validationError("enter the volunteer's name or initials")
	case core.AttributionCorrections:
		if isCorrectionOrOverride {
			return "", nil, validationError("enter the volunteer's name or initials for corrections or overrides")
		}
	case core.AttributionNone:
	}
	if coreRequiresOperator {
		return "Desk", nil, nil
	}
	return "", nil, nil
}

// Mark appends a point or penalty on the actual court sheet.
func (s *Service) Mark(id, req, boutID, side, target, initials string) (View, error) {
	return s.MarkWithGuard(id, req, boutID, side, target, initials, "", nil)
}

// MarkWithGuard appends a point or penalty after optionally checking the displayed
// scorecard revision and intended competitor ID so stale tabs never mis-credit a swapped bout.
func (s *Service) MarkWithGuard(id, req, boutID, side, target, initials, expectedCompetitorID string, expectedRevision *core.EventID) (View, error) {
	return s.onBout(id, req, boutID, func(l *local, m core.Match) error {
		who, err := sideID(m, side)
		if err != nil {
			return err
		}
		retry, err := l.hasAppliedRequest("action/" + req)
		if err != nil {
			return err
		}
		if !retry {
			if expectedRevision != nil && m.ScorecardEvent != *expectedRevision {
				return staleError("scorecard changed in another window; review the latest marks")
			}
			if expectedCompetitorID != "" && who != core.EntityID(expectedCompetitorID) {
				return staleError("red and white sides changed in another window; review the bout")
			}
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
		op := strings.TrimSpace(initials)
		var attr *core.Attribution
		if op != "" {
			attr = &core.Attribution{Actor: core.PersonReference{DisplayName: op}}
		}
		return l.write("action/"+req, store.EventDraft{Type: typ, Operator: op, Attribution: attr, Payload: core.ScoreAction{MatchID: m.ID, CompetitorID: who, Target: target}})
	})
}

// StartEncho records an extension period (Encho) on the active bout.
func (s *Service) StartEncho(id, req, boutID, initials string) (View, error) {
	return s.StartEnchoWithGuard(id, req, boutID, initials, nil)
}

// StartEnchoWithGuard records Encho after optionally verifying the displayed scorecard revision.
func (s *Service) StartEnchoWithGuard(id, req, boutID, initials string, expectedRevision *core.EventID) (View, error) {
	return s.onBout(id, req, boutID, func(l *local, m core.Match) error {
		retry, err := l.hasAppliedRequest("action/" + req)
		if err != nil {
			return err
		}
		if !retry {
			if m.Result != nil {
				return conflictError("cannot start encho on a confirmed bout")
			}
			if expectedRevision != nil && m.ScorecardEvent != *expectedRevision {
				return staleError("scorecard changed in another window; review the bout")
			}
		}
		op := strings.TrimSpace(initials)
		var attr *core.Attribution
		if op != "" {
			attr = &core.Attribution{Actor: core.PersonReference{DisplayName: op}}
		}
		return l.write("action/"+req, store.EventDraft{
			Type:        core.EnchoStarted,
			Operator:    op,
			Attribution: attr,
			Payload:     core.ScoreAction{MatchID: m.ID},
		})
	})
}

// SwapSides swaps the Red and White competitors on an active unconfirmed individual bout
// when competitors lined up in the wrong tasuki, keeping marks with their original competitors.
func (s *Service) SwapSides(id, req, boutID, initials string) (View, error) {
	return s.SwapSidesWithOptions(id, req, boutID, initials, false, nil)
}

// SwapSidesWithOptions swaps Red and White on an active unconfirmed individual bout.
// When keepMarksWithSide is true, existing marks remain on the Red/White flag colour
// (remapped to the competitor now wearing that tasuki).
func (s *Service) SwapSidesWithOptions(id, req, boutID, initials string, keepMarksWithSide bool, expectedRevision *core.EventID) (View, error) {
	return s.onBout(id, req, boutID, func(l *local, m core.Match) error {
		st, err := l.state()
		if err != nil {
			return err
		}
		applied, retry, err := l.db.AppliedRequestFor(l.device, "action/"+req)
		if err != nil {
			return err
		}
		op, attr, err := resolveOperator(st, initials, true, false)
		if err != nil {
			return err
		}
		note := "tasuki_swapped"
		if keepMarksWithSide {
			note = "tasuki_swapped_keep_colour"
		}
		payload := core.ParticipantCorrection{
			MatchID:           m.ID,
			RedID:             m.WhiteID,
			WhiteID:           m.RedID,
			KeepMarksWithSide: keepMarksWithSide,
			Note:              note,
		}
		if retry {
			var orig core.ParticipantCorrection
			if err := json.Unmarshal(applied.Payload, &orig); err == nil && orig.MatchID == m.ID {
				payload = orig
			}
		} else {
			if m.Result != nil {
				return conflictError("cannot swap sides after result confirmation")
			}
			if expectedRevision != nil && m.ScorecardEvent != *expectedRevision {
				return staleError("scorecard changed in another window; review the bout before swapping")
			}
			if st.TeamBouts[m.ID] != "" || st.Stages[m.StageID].Kind == core.TeamActivity {
				return conflictError("cannot swap red and white sides on a team bout")
			}
		}
		return l.write("action/"+req, store.EventDraft{
			Type:        core.ParticipantCorrected,
			Operator:    op,
			Attribution: attr,
			Payload:     payload,
		})
	})
}

// CancelStart returns a mistakenly started unconfirmed bout to the queue.
func (s *Service) CancelStart(id, req, boutID, initials, note string) (View, error) {
	if strings.TrimSpace(req) == "" {
		return View{}, validationError("missing request ID")
	}
	return s.change(id, func(l *local) error {
		st, err := l.state()
		if err != nil {
			return err
		}
		applied, retry, err := l.db.AppliedRequestFor(l.device, "action/"+req)
		if err != nil {
			return err
		}
		if retry && applied.Type == core.BoutStartCancelled {
			return nil
		}
		m, ok, err := l.db.CurrentBout(core.EntityID(boutID))
		if err != nil {
			return err
		}
		if !ok || !m.Started {
			return conflictError("start this bout first")
		}
		if m.Result != nil {
			return conflictError("this bout already has a confirmed result; erase the result instead")
		}
		op, attr, err := resolveOperator(st, initials, len(m.Scorecard) > 0, false)
		if err != nil {
			return err
		}
		return l.write("action/"+req, store.EventDraft{
			Type:        core.BoutStartCancelled,
			Operator:    op,
			Attribution: attr,
			Payload:     core.BoutStartCancellation{MatchID: m.ID, Note: strings.TrimSpace(note)},
		})
	})
}

// VoidResult voids a confirmed result so the bout can be re-fought or re-entered cleanly.
func (s *Service) VoidResult(id, req, boutID, initials, note string, previous core.EventID) (View, error) {
	if strings.TrimSpace(req) == "" {
		return View{}, validationError("missing request ID")
	}
	if !previous.Valid() {
		return View{}, validationError("select the saved result to erase")
	}
	return s.change(id, func(l *local) error {
		st, err := l.state()
		if err != nil {
			return err
		}
		applied, retry, err := l.db.AppliedRequestFor(l.device, "action/"+req)
		if err != nil {
			return err
		}
		if retry && applied.Type == core.ResultVoided {
			return nil
		}
		m, ok, err := l.db.CurrentBout(core.EntityID(boutID))
		if err != nil {
			return err
		}
		if !ok || m.Result == nil {
			return conflictError("this bout does not have a confirmed result to erase")
		}
		op, attr, err := resolveOperator(st, initials, true, true)
		if err != nil {
			return err
		}
		return l.write("action/"+req, store.EventDraft{
			Type:        core.ResultVoided,
			Operator:    op,
			Attribution: attr,
			Supersedes:  &previous,
			Payload: struct {
				core.MatchRef
				Note string `json:"note,omitempty"`
			}{core.MatchRef{MatchID: m.ID}, strings.TrimSpace(note)},
		})
	})
}

// VerifyPaper records that a confirmed result revision was checked against the official paper sheet.
func (s *Service) VerifyPaper(id, req, boutID, initials, note string, resultEvent core.EventID) (View, error) {
	if !resultEvent.Valid() {
		return View{}, validationError("select the confirmed result to verify")
	}
	return s.onBout(id, req, boutID, func(l *local, m core.Match) error {
		st, err := l.state()
		if err != nil {
			return err
		}
		op, attr, err := resolveOperator(st, initials, false, false)
		if err != nil {
			return err
		}
		return l.write("action/"+req, store.EventDraft{
			Type:        core.PaperVerified,
			Operator:    op,
			Attribution: attr,
			Payload:     core.PaperVerification{MatchID: m.ID, ResultEvent: resultEvent, Note: strings.TrimSpace(note)},
		})
	})
}

// ClearInjury records medical clearance for a competitor's active kiken injury hold.
func (s *Service) ClearInjury(id, req, matchID, entrantID, initials string, injuryEvent core.EventID) (View, error) {
	if strings.TrimSpace(req) == "" || !core.EntityID(matchID).Valid() || !core.EntityID(entrantID).Valid() || !injuryEvent.Valid() {
		return View{}, validationError("select the injured competitor and active injury to clear")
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
		return l.write("clearance/"+req, store.EventDraft{
			Type:        core.MedicalClearanceRecorded,
			Operator:    op,
			Attribution: attr,
			Payload: core.MedicalClearance{
				MatchID:      core.EntityID(matchID),
				CompetitorID: core.EntityID(entrantID),
				InjuryEvent:  injuryEvent,
			},
		})
	})
}

// EditLiveMark changes the target of an existing live point mark (e.g. men -> kote).
func (s *Service) EditLiveMark(id, req, boutID, initials, newTarget string, target, previous core.EventID) (View, error) {
	if !target.Valid() || !previous.Valid() {
		return View{}, validationError("select the saved mark to edit")
	}
	switch newTarget {
	case "men", "kote", "do", "tsuki":
	default:
		return View{}, validationError("choose men, kote, do, or tsuki")
	}
	return s.onBout(id, req, boutID, func(l *local, m core.Match) error {
		st, err := l.state()
		if err != nil {
			return err
		}
		op, attr, err := resolveOperator(st, initials, true, true)
		if err != nil {
			return err
		}
		retry, err := l.hasAppliedRequest("action/" + req)
		if err != nil {
			return err
		}
		e, err := l.db.RecordedEvent(target)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return notFoundError("selected mark was not found", err)
			}
			return err
		}
		if e.Type != core.PointAwarded {
			return validationError("only a point mark can change target")
		}
		var p core.ScoreAction
		if err := json.Unmarshal(e.Payload, &p); err != nil {
			return err
		}
		if p.MatchID != m.ID {
			return validationError("mark belongs to a different bout")
		}
		effComp := p.CompetitorID
		if !retry {
			found := false
			for _, mk := range m.Scorecard {
				if mk.Origin == target {
					if mk.Torikeshi {
						return conflictError("cannot change target of a cancelled (torikeshi) point")
					}
					effComp = mk.CompetitorID
					found = true
					break
				}
			}
			if !found {
				return notFoundError("selected mark is no longer on the active card", nil)
			}
		}
		amend := core.MarkAmendment{
			Target: target,
			Mark:   &core.ScoreMark{Origin: target, Kind: core.PointAwarded, Target: newTarget, CompetitorID: effComp},
		}
		return l.write("action/"+req, store.EventDraft{
			Type:        core.ScorecardCorrected,
			Operator:    op,
			Attribution: attr,
			Supersedes:  &previous,
			Payload:     core.ScorecardEdit{MatchID: m.ID, Note: "target_changed", Amendment: &amend},
		})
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
		st, err := l.state()
		if err != nil {
			return err
		}
		op, attr, err := resolveOperator(st, initials, code != "mistake", true)
		if err != nil {
			return err
		}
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
			// Read the currently effective target and competitor from the live
			// scorecard so Men -> Kote -> Torikeshi preserves Kote instead of reverting to Men.
			effTarget := p.Target
			effComp := p.CompetitorID
			for _, mk := range m.Scorecard {
				if mk.Origin == target {
					effTarget = mk.Target
					effComp = mk.CompetitorID
					break
				}
			}
			amend.Mark = &core.ScoreMark{Origin: target, Kind: e.Type, Target: effTarget, CompetitorID: effComp, Torikeshi: true}
		case "withdrawn_hansoku":
			if e.Type != core.HansokuGiven {
				return validationError("select a hansoku to withdraw")
			}
		case "mistake":
		}
		return l.write("action/"+req, store.EventDraft{Type: core.ScorecardCorrected, Operator: op, Attribution: attr, Supersedes: &previous, Payload: core.ScorecardEdit{MatchID: m.ID, Note: code, Amendment: &amend}})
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

func isSpecialOutcome(kind core.OutcomeKind) bool {
	return kind == core.OutcomeHantei || kind == core.OutcomeFusen || kind == core.OutcomeKiken
}

func (s *Service) result(id, req, boutID, decision, initials string, p core.ResultPayload, previous, expectedCard *core.EventID, sideMarks *[]SideMark) (View, error) {
	v, err := s.onBout(id, req, boutID, func(l *local, m core.Match) error {
		st, err := l.state()
		if err != nil {
			return err
		}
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
		isCorrection := previous != nil
		op, attr, err := resolveOperator(st, initials, isCorrection || isSpecialOutcome(p.Outcome.Kind), isCorrection)
		if err != nil {
			return err
		}
		typ := core.MatchEnded
		if previous != nil {
			typ = core.ResultCorrected
		}
		return l.write("action/"+req, store.EventDraft{Type: typ, Payload: p, Operator: op, Attribution: attr, Supersedes: previous})
	})
	if err == nil {
		s.autoBackupBestEffort(id)
	}
	return v, err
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
	switch {
	case decision == "red-fusen" || decision == "white-fusen":
		affected := m.WhiteID
		if decision == "white-fusen" {
			affected = m.RedID
		}
		p.Outcome = core.RecordedOutcome{Kind: core.OutcomeFusen, Affected: affected}
		return nil
	case decision == "red-hantei" || decision == "white-hantei":
		winner := m.RedID
		if decision == "white-hantei" {
			winner = m.WhiteID
		}
		p.Outcome = core.RecordedOutcome{Kind: core.OutcomeHantei, Winner: winner}
		return nil
	case strings.HasPrefix(decision, "kiken:"):
		parts := strings.Split(decision, ":")
		if len(parts) != 3 {
			return validationError("choose injured competitor and kiken cause")
		}
		affected, err := sideID(m, parts[1])
		if err != nil {
			return err
		}
		cause := core.KikenCause(parts[2])
		if cause != core.KikenSelf && cause != core.KikenUnclear && cause != core.KikenOpponentFoul {
			return validationError("choose a valid kiken cause")
		}
		p.Outcome = core.RecordedOutcome{Kind: core.OutcomeKiken, Affected: affected, Cause: cause}
		return nil
	case decision == "draw":
		p.Outcome = core.RecordedOutcome{Kind: core.OutcomeHikiwake}
		return nil
	default:
		who, err := sideID(m, decision)
		if err != nil {
			return err
		}
		p.Outcome = core.RecordedOutcome{Kind: core.OutcomePoints, Winner: who}
		return nil
	}
}

// ScheduledPaper records the official result directly against the viewed row.
// It leaves the live court available for another actual bout.
func (s *Service) ScheduledPaper(id, req, boutID, redID, whiteID, decision, initials string, p core.ResultPayload) (View, error) {
	return s.ScheduledPaperWithSideMarks(id, req, boutID, redID, whiteID, decision, initials, p, nil)
}

// ScheduledPaperWithSideMarks translates side-labeled marks for a scheduled row
// and records the official result atomically without occupying the live court.
func (s *Service) ScheduledPaperWithSideMarks(id, req, boutID, redID, whiteID, decision, initials string, p core.ResultPayload, sideMarks *[]SideMark) (View, error) {
	if strings.TrimSpace(req) == "" {
		return View{}, validationError("missing request ID")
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
	v, err := s.change(id, func(l *local) error {
		st, err := l.state()
		if err != nil {
			return err
		}
		op, attr, err := resolveOperator(st, initials, isSpecialOutcome(p.Outcome.Kind), false)
		if err != nil {
			return err
		}
		retry, err := l.hasAppliedRequest("action/" + req)
		if err != nil {
			return err
		}
		if !retry {
			if err := readyPair(st, m.ID, m.RedID, m.WhiteID, true); err != nil {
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
		return l.write("action/"+req, store.EventDraft{Type: core.MatchEnded, Payload: payload, Operator: op, Attribution: attr})
	})
	if err == nil {
		s.autoBackupBestEffort(id)
	}
	return v, err
}
