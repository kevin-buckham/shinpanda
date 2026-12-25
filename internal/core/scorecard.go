package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// ScoreMark is one entry in the bout's scoring order. Torikeshi preserves
// the original strike on the card while excluding it from the total.
type ScoreMark struct {
	Origin       EventID   `json:"origin,omitzero"` // Signed event that first recorded this mark.
	Kind         EventType `json:"kind"`
	CompetitorID EntityID  `json:"competitor_id,omitempty"`
	Target       string    `json:"target,omitempty"`
	Torikeshi    bool      `json:"torikeshi,omitempty"`
}

// ScorecardEdit replaces the live card. Supersedes identifies its last revision.
type ScorecardEdit struct {
	Amendment *MarkAmendment `json:"amendment,omitempty"`
	Source    string         `json:"source,omitempty"`
	Note      string         `json:"note,omitempty"`
	MatchID   EntityID       `json:"match_id"`
	Marks     *[]ScoreMark   `json:"marks"`
}

// MarkAmendment replaces or removes one identified mark. An empty Target adds
// a missed mark, which takes its origin from the correction's signed event.
type MarkAmendment struct {
	Target EventID    `json:"target,omitzero"`
	Mark   *ScoreMark `json:"mark,omitempty"`
}

// EditLiveMark prepares a targeted correction and the card revision it supersedes.
// Pass a nil replacement to undo a mark or a zero target to add a missed mark.
func (m Match) EditLiveMark(target EventID, replacement *ScoreMark) (ScorecardEdit, *EventID, error) {
	if m.Result != nil {
		return ScorecardEdit{}, nil, errors.New("confirmed score requires a result correction")
	}
	edit := ScorecardEdit{MatchID: m.ID, Amendment: &MarkAmendment{Target: target, Mark: replacement}}
	if _, err := edit.editedMarks(m, EventID{}); err != nil {
		return ScorecardEdit{}, nil, err
	}
	if !m.ScorecardEvent.Valid() {
		return edit, nil, nil
	}
	return edit, &m.ScorecardEvent, nil
}

// EditLiveMarkAt selects a zero-based position on the displayed live revision.
// This also handles transcribed marks without a signed origin.
func (m Match) EditLiveMarkAt(index int, replacement *ScoreMark) (ScorecardEdit, *EventID, error) {
	if m.Result != nil || !m.ScorecardEvent.Valid() {
		return ScorecardEdit{}, nil, errors.New("a live scorecard revision is required")
	}
	if index >= 0 && index < len(m.Scorecard) && m.Scorecard[index].Origin.Valid() {
		return m.EditLiveMark(m.Scorecard[index].Origin, replacement)
	}
	marks, err := reviseCardAt(m.Scorecard, index, replacement)
	if err != nil {
		return ScorecardEdit{}, nil, err
	}
	return ScorecardEdit{MatchID: m.ID, Marks: &marks}, &m.ScorecardEvent, nil
}

// EditOfficialMarkAt prepares a ResultCorrected payload for a zero-based
// position on the displayed paper card. The caller may also amend its Outcome.
func (m Match) EditOfficialMarkAt(index int, replacement *ScoreMark) (ResultPayload, *EventID, error) {
	if m.Result == nil || m.Outcome == nil {
		return ResultPayload{}, nil, errors.New("a confirmed result is required")
	}
	marks, err := reviseCardAt(m.OfficialScorecard, index, replacement)
	if err != nil {
		return ResultPayload{}, nil, err
	}
	return ResultPayload{MatchID: m.ID, Scorecard: &marks, Outcome: *m.Outcome}, &m.ResultEvent, nil
}

func reviseCardAt(card []ScoreMark, index int, replacement *ScoreMark) ([]ScoreMark, error) {
	if index < 0 || index >= len(card) {
		return nil, errors.New("mark position is outside the displayed card")
	}
	marks := slices.Clone(card)
	if replacement == nil {
		return slices.Delete(marks, index, index+1), nil
	}
	mark := *replacement
	if mark.Origin != (EventID{}) && mark.Origin != marks[index].Origin {
		return nil, errors.New("amendment cannot change a mark's origin")
	}
	mark.Origin = marks[index].Origin
	marks[index] = mark
	return marks, nil
}

func (p ScorecardEdit) editedMarks(m Match, event EventID) ([]ScoreMark, error) {
	a := p.Amendment
	if a == nil {
		if p.Marks == nil {
			return nil, errors.New("live edit needs a scorecard or mark amendment")
		}
		return slices.Clone(*p.Marks), nil
	}
	if p.Marks != nil {
		return nil, errors.New("use a scorecard or a mark amendment")
	}
	var mark ScoreMark
	if a.Mark != nil {
		mark = *a.Mark
		if mark.Origin != (EventID{}) && mark.Origin != a.Target {
			return nil, errors.New("amendment cannot change a mark's origin")
		}
		mark.Origin = a.Target
	}
	marks := slices.Clone(m.Scorecard)
	if a.Target == (EventID{}) {
		if a.Mark == nil {
			return nil, errors.New("a missed mark requires an entry")
		}
		mark.Origin = event
		return append(marks, mark), nil
	}
	for i, recorded := range marks {
		if recorded.Origin == a.Target {
			if a.Mark == nil {
				return slices.Delete(marks, i, i+1), nil
			}
			marks[i] = mark
			return marks, nil
		}
	}
	return nil, fmt.Errorf("live card has no mark from %s", a.Target)
}

// ScoreRevision records the marks, totals, pairing and decision at one point in the audit.
type ScoreRevision struct {
	ScoreUnreported bool     `json:",omitempty"`
	RedID           EntityID `json:",omitempty"`
	WhiteID         EntityID `json:",omitempty"`
	Marks           []ScoreMark
	Score           BoutScore
	Outcome         *RecordedOutcome
}

// ScoreCorrection shows the signed author and both sides of an accepted edit.
type ScoreCorrection struct {
	Target        EventID // Original mark selected by a targeted live edit.
	Source        string
	Note          string
	Event         EventID
	Initials      string
	Attribution   *Attribution
	Before, After ScoreRevision
}

func (m Match) revision() ScoreRevision {
	marks := m.Scorecard
	if m.Result != nil {
		marks = m.OfficialScorecard
	}
	return ScoreRevision{RedID: m.RedID, WhiteID: m.WhiteID, Marks: slices.Clone(marks), Score: m.Score, Outcome: m.Outcome, ScoreUnreported: m.Result != nil && m.Result.ScoreUnreported}
}

func tallyCard(m Match, marks []ScoreMark, newOrigin EventID) (BoutScore, error) {
	seen := make(map[EventID]bool)
	known := map[EventID]bool{newOrigin: true}
	for _, card := range [][]ScoreMark{m.Scorecard, m.OfficialScorecard} {
		for _, mark := range card {
			known[mark.Origin] = true
		}
	}
	var score BoutScore
	for _, mark := range marks {
		if mark.Origin != (EventID{}) {
			if seen[mark.Origin] || !known[mark.Origin] {
				return BoutScore{}, errors.New("duplicate or unknown mark origin")
			}
			seen[mark.Origin] = true
		}
		if err := score.addMark(m, mark); err != nil {
			return BoutScore{}, err
		}
	}
	return score, score.Validate()
}

func (score *BoutScore) addMark(m Match, mark ScoreMark) error {
	if mark.Kind == EnchoStarted {
		if mark.CompetitorID != "" || mark.Target != "" || mark.Torikeshi {
			return errors.New("extension cannot have a competitor, strike or wave-off")
		}
		return incrementScore(&score.Encho)
	}
	if mark.CompetitorID != m.RedID && mark.CompetitorID != m.WhiteID {
		return errors.New("scorer is not in the match")
	}
	// Only scoring event types may appear on a scorecard.
	//exhaustive:ignore
	switch mark.Kind {
	case PointAwarded:
		if mark.Torikeshi {
			return nil
		}
		if mark.CompetitorID == m.RedID {
			return incrementScore(&score.RedIppon)
		}
		return incrementScore(&score.WhiteIppon)
	case HansokuGiven:
		if mark.Torikeshi {
			return errors.New("torikeshi applies to a point")
		}
		if mark.CompetitorID == m.RedID {
			return incrementScore(&score.RedHansoku)
		}
		return incrementScore(&score.WhiteHansoku)
	default:
		return fmt.Errorf("unsupported scorecard mark %s", mark.Kind)
	}
}

func (m MatchRules) validateSnapshot() error {
	return (RuleOverride{
		DurationSeconds:  &m.DurationSeconds,
		IpponToWin:       &m.IpponToWin,
		Tie:              &m.Tie,
		HanteiBonusIppon: &m.HanteiBonusIppon,
		FusenIppon:       &m.FusenIppon,
		KikenIppon:       &m.KikenIppon,
	}).Validate()
}

type boutContext struct {
	Source          string      `json:"source,omitempty"`
	Note            string      `json:"note,omitempty"`
	Rules           *MatchRules `json:"bout_rules,omitempty"`
	RedID           EntityID    `json:"red_id,omitempty"`
	WhiteID         EntityID    `json:"white_id,omitempty"`
	Assignment      EventID     `json:"assignment,omitzero"`
	OwnerGeneration EventID     `json:"owner_generation,omitzero"`
}

func (s TournamentState) effectiveBoutRules(m Match) MatchRules {
	if m.Rules != nil {
		return *m.Rules
	}
	stage := s.Stages[m.StageID]
	divRules := s.Divisions[stage.DivisionID].Rules
	if divRules.DurationSeconds == nil && s.Tournament.Timing != nil && s.Tournament.Timing.Minutes > 0 {
		sec := s.Tournament.Timing.Minutes * 60
		divRules.DurationSeconds = &sec
	}
	return ResolveRules(divRules, stage.Rules, stage.RoundRules[m.Round])
}

// PrepareMatchPayload records the pairing and effective rules currently visible to
// the operator. Pass its return value to the durable event writer.
func (s TournamentState) PrepareMatchPayload(t EventType, payload any, initials string, supersedes *EventID) (json.RawMessage, error) {
	if (t == ScorecardCorrected || t == ResultCorrected || t == ResultVoided || supersedes != nil) && strings.TrimSpace(initials) == "" {
		return nil, errors.New("correction requires operator initials")
	}
	if supersedes != nil && isResultEvent(t) && t != ResultCorrected && t != ResultVoided {
		return nil, errors.New("use ResultCorrected to amend a confirmed result")
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode match entry: %w", err)
	}
	e := Event{Type: t, Payload: body}
	ref, err := decode[MatchRef](e)
	if err != nil {
		return nil, err
	}
	ctx, err := decode[boutContext](e)
	if err != nil {
		return nil, err
	}
	explicitPair := ctx.RedID != "" || ctx.WhiteID != ""
	m, ok := s.Matches[ref.MatchID]
	if ok && explicitPair && t != ParticipantCorrected && (ctx.RedID != m.RedID || ctx.WhiteID != m.WhiteID) {
		return nil, errors.New("supplied participants differ from the actual bout")
	}
	if !ok {
		if !explicitPair || t == MatchCalled {
			e.Type = MatchCalled
		}
		m, err = s.scheduledBout(ref.MatchID, e)
		if err != nil {
			return nil, err
		}
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(body, &obj); err != nil || obj == nil {
		return nil, errors.New("match entry requires an object")
	}
	if assign := s.Courts[m.CourtID].AssignmentEvent; assign.Valid() {
		obj["assignment"], _ = json.Marshal(assign)
	}
	if m.OwnerGeneration.Valid() {
		obj["owner_generation"], _ = json.Marshal(m.OwnerGeneration)
	}
	if t == MatchCalled || t == PaperVerified || t == BoutStartCancelled || t == ParticipantCorrected || t == MedicalClearanceRecorded {
		return json.Marshal(obj)
	}
	rules := s.effectiveBoutRules(m)
	obj["bout_rules"], err = json.Marshal(rules)
	if err != nil {
		return nil, fmt.Errorf("encode bout rules: %w", err)
	}
	obj["red_id"], _ = json.Marshal(m.RedID)
	obj["white_id"], _ = json.Marshal(m.WhiteID)
	return json.Marshal(obj)
}
