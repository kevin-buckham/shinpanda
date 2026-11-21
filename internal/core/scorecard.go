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
	Kind         EventType `json:"kind"`
	CompetitorID EntityID  `json:"competitor_id,omitempty"`
	Target       string    `json:"target,omitempty"`
	Torikeshi    bool      `json:"torikeshi,omitempty"`
}

// ScorecardEdit replaces the live card. Supersedes identifies its last revision.
type ScorecardEdit struct {
	Source  string       `json:"source,omitempty"`
	Note    string       `json:"note,omitempty"`
	MatchID EntityID     `json:"match_id"`
	Marks   *[]ScoreMark `json:"marks"`
}

// ScoreRevision records the marks, totals and decision at one point in the audit.
type ScoreRevision struct {
	Marks   []ScoreMark
	Score   BoutScore
	Outcome *RecordedOutcome
}

// ScoreCorrection shows the signed author and both sides of an accepted edit.
type ScoreCorrection struct {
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
	return ScoreRevision{slices.Clone(marks), m.Score, m.Outcome}
}

func tallyCard(m Match, marks []ScoreMark) (BoutScore, error) {
	var score BoutScore
	for _, mark := range marks {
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
	Source  string      `json:"source,omitempty"`
	Note    string      `json:"note,omitempty"`
	Rules   *MatchRules `json:"bout_rules,omitempty"`
	RedID   EntityID    `json:"red_id,omitempty"`
	WhiteID EntityID    `json:"white_id,omitempty"`
}

func (s TournamentState) effectiveBoutRules(m Match) MatchRules {
	if m.Rules != nil {
		return *m.Rules
	}
	stage := s.Stages[m.StageID]
	return ResolveRules(s.Divisions[stage.DivisionID].Rules, stage.Rules, stage.RoundRules[m.Round])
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
	if ok && explicitPair && (ctx.RedID != m.RedID || ctx.WhiteID != m.WhiteID) {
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
	if t == MatchCalled {
		return body, nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(body, &obj); err != nil || obj == nil {
		return nil, errors.New("match entry requires an object")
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
