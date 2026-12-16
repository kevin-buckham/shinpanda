package core

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

func isResultEvent(t EventType) bool {
	return t == MatchEnded || t == HanteiDecided || t == Fusen || t == Kiken || t == ResultVoided || t == ResultCorrected
}

func (s *TournamentState) matchEvent(e Event, main DeviceID) error {
	ref, err := decode[MatchRef](e)
	if err != nil {
		return err
	}
	if s.OmittedMatches[ref.MatchID] {
		return fmt.Errorf("this assignment was closed after a withdrawal")
	}
	m, ok := s.Matches[ref.MatchID]
	if !ok {
		m, err = s.scheduledBout(ref.MatchID, e)
		if err != nil {
			return err
		}
	}
	resultEdit := e.Supersedes != nil && m.Result != nil && *e.Supersedes == m.ResultEvent
	liveEdit := e.Type == ScorecardCorrected && m.Result == nil
	mainEdit := e.ID.Device == main && (resultEdit || liveEdit && m.ScorecardEvent.Valid())
	if s.Courts[m.CourtID].DeviceID != e.ID.Device && !mainEdit {
		return fmt.Errorf("result or action from a non-owning device for match %s", m.ID)
	}
	if liveEdit {
		var previous EventID
		if e.Supersedes != nil {
			previous = *e.Supersedes
		}
		if previous != m.ScorecardEvent {
			return fmt.Errorf("edit must reference the latest live card")
		}
	} else if e.Supersedes != nil && (!resultEdit || !isResultEvent(e.Type)) {
		return fmt.Errorf("correction must reference the active result for this match")
	}
	if m.Result != nil && !resultEdit {
		return fmt.Errorf("match has a confirmed result; correction must supersede it")
	}
	if e.Type == ResultCorrected && !resultEdit {
		return fmt.Errorf("correction requires a confirmed result")
	}
	ctx, err := decode[boutContext](e)
	if err != nil {
		return err
	}
	if (e.Type == ResultCorrected || e.Type == ScorecardCorrected || ctx.Rules != nil && resultEdit) && strings.TrimSpace(e.Operator) == "" {
		return fmt.Errorf("correction requires operator initials")
	}
	var editTarget EventID
	var before ScoreRevision
	if resultEdit || liveEdit {
		before = m.revision()
	}
	if ctx.Rules != nil {
		if err := ctx.Rules.validateSnapshot(); err != nil {
			return err
		}
		if ctx.RedID != m.RedID || ctx.WhiteID != m.WhiteID {
			return fmt.Errorf("recorded participants differ from the actual bout")
		}
		if m.RulesRecorded && *ctx.Rules != *m.Rules {
			return fmt.Errorf("rules differ from the court's recorded bout rules")
		}
		m.Rules = ctx.Rules
		m.RulesRecorded = true
	} else if m.Rules == nil && e.Type != MatchCalled {
		rules := s.effectiveBoutRules(m)
		m.Rules = &rules
	}
	// Only match actions reach this helper.
	//exhaustive:ignore
	switch e.Type {
	case MatchCalled:
		if s.TeamBouts[m.ID] != "" {
			s.freezePriorTeamForfeits(m.ID)
			s.TeamCalls[m.ID] = true
			if !ok {
				return nil
			}
		}
		if scheduled, ok := s.Schedule[m.ID]; ok {
			scheduled.Called = true
			s.Schedule[m.ID] = scheduled
			if _, exists := s.Matches[m.ID]; !exists {
				return nil
			}
		}
		m.Called = true
	case MatchStarted:
		opts, err := decode[struct {
			KeepOrder bool `json:"keep_order,omitempty"`
		}](e)
		if err != nil {
			return err
		}
		if !m.Started {
			m.StartEvent = e.ID
			m.StartHLC = e.HLC
			m.KeepOrder = opts.KeepOrder
		}
		m.Started = true
	case ParticipantCorrected:
		if !m.Started {
			return fmt.Errorf("participant correction requires an active bout")
		}
		if s.TeamBouts[m.ID] != "" || s.Stages[m.StageID].Kind == TeamActivity {
			return fmt.Errorf("cannot swap red and white sides on a team bout")
		}
		p, err := decode[ParticipantCorrection](e)
		if err != nil {
			return err
		}
		if !p.RedID.Valid() || !p.WhiteID.Valid() || p.RedID == p.WhiteID {
			return fmt.Errorf("participant correction requires two distinct competitors")
		}
		if s.Competitors[p.RedID].ID == "" || s.Competitors[p.WhiteID].ID == "" {
			return fmt.Errorf("participant correction references an unknown competitor")
		}
		for _, mark := range m.Scorecard {
			if mark.CompetitorID != "" && mark.CompetitorID != p.RedID && mark.CompetitorID != p.WhiteID {
				return fmt.Errorf("existing scorecard marks belong to a competitor outside the corrected pairing")
			}
		}
		m.RedID = p.RedID
		m.WhiteID = p.WhiteID
		score, err := tallyCard(m, m.Scorecard, EventID{})
		if err != nil {
			return err
		}
		m.Score = score
	case ScorecardCorrected:
		p, err := decode[ScorecardEdit](e)
		if err != nil {
			return err
		}
		marks, err := p.editedMarks(m, e.ID)
		if err != nil {
			return err
		}
		var newOrigin EventID
		if p.Amendment != nil {
			editTarget = p.Amendment.Target
			if editTarget == (EventID{}) {
				newOrigin = e.ID
			}
		}
		score, err := tallyCard(m, marks, newOrigin)
		if err != nil {
			return err
		}
		m.Scorecard = marks
		m.Score = score
	case PointAwarded, HansokuGiven, EnchoStarted:
		p, err := decode[ScoreAction](e)
		if err != nil {
			return err
		}
		mark := ScoreMark{Origin: e.ID, Kind: e.Type, CompetitorID: p.CompetitorID, Target: p.Target}
		if err := m.Score.addMark(m, mark); err != nil {
			return err
		}
		if err := m.Score.Validate(); err != nil {
			return err
		}
		m.Scorecard = append(m.Scorecard, mark)
	case MatchEnded, HanteiDecided, Fusen, Kiken, ResultCorrected:
		p, err := decode[ResultPayload](e)
		if err != nil {
			return err
		}
		if e.Type == HanteiDecided && p.Outcome.Kind != OutcomeHantei || e.Type == Fusen && p.Outcome.Kind != OutcomeFusen || e.Type == Kiken && p.Outcome.Kind != OutcomeKiken {
			return fmt.Errorf("decision kind does not match %s", e.Type)
		}
		m.Score = m.LiveScore
		m.OfficialScorecard = slices.Clone(m.Scorecard)
		if e.Type == ResultCorrected && p.Scorecard == nil && p.Score == nil {
			m.Score = before.Score
			m.OfficialScorecard = before.Marks
		}
		unreported := p.ScoreUnreported || (resultEdit && p.Scorecard == nil && p.Score == nil && before.ScoreUnreported)
		if unreported {
			if p.Score != nil || p.Scorecard != nil {
				return fmt.Errorf("unreported score conflicts with supplied totals or marks")
			}
			m.Score = BoutScore{}
			m.OfficialScorecard = nil
		} else if p.Scorecard != nil {
			score, err := tallyCard(m, *p.Scorecard, EventID{})
			if err != nil {
				return err
			}
			if p.Score != nil && *p.Score != score {
				return fmt.Errorf("score and scorecard disagree")
			}
			m.Score = score
			m.OfficialScorecard = slices.Clone(*p.Scorecard)
		} else if p.Score != nil {
			if e.Type == ResultCorrected && *p.Score == before.Score {
				m.OfficialScorecard = before.Marks
			} else if *p.Score != m.LiveScore || e.Type == ResultCorrected {
				m.OfficialScorecard = nil
			}
			m.Score = *p.Score
		}
		if err := p.Outcome.ValidateScore(m.RedID, m.WhiteID, m.Score, *m.Rules); err != nil {
			return err
		}
		result := deriveResult(m.RedID, m.WhiteID, m.Score, p.Outcome, *m.Rules, unreported)
		if !resultEdit || p.Source != "" || unreported != before.ScoreUnreported || m.Score != before.Score || !slices.Equal(m.OfficialScorecard, before.Marks) {
			m.ResultSource = p.Source
		}
		m.Result = &result
		if p.Outcome.Kind != OutcomeKiken {
			m.InjuryEvent = EventID{}
		} else if m.Outcome == nil || m.Outcome.Kind != OutcomeKiken || m.Outcome.Affected != p.Outcome.Affected {
			m.InjuryEvent = e.ID
		}
		m.Outcome = &p.Outcome
		m.ResultEvent = e.ID
		m.ResultHLC = e.HLC
		op := strings.TrimSpace(e.Operator)
		m.LatestOperator = op
		if !resultEdit {
			m.ConfirmedOperator = op
		}
		for _, flag := range result.Flags {
			s.Diagnostics = append(s.Diagnostics, Diagnostic{e.ID, flag})
		}
	case ResultVoided:
		if !resultEdit {
			return fmt.Errorf("void must supersede the active result")
		}
		m.Score = m.LiveScore
		m.OfficialScorecard = nil
		m.ResultSource = ""
		m.Result = nil
		m.Outcome = nil
		m.InjuryEvent = EventID{}
		m.ResultEvent = EventID{}
		m.ResultHLC = HLC{}
		m.ConfirmedOperator = ""
		m.LatestOperator = ""
	default:
		return fmt.Errorf("unsupported match event %s", e.Type)
	}
	if e.Type == ScorecardCorrected || e.Type == PointAwarded || e.Type == HansokuGiven || e.Type == EnchoStarted || e.Type == ParticipantCorrected {
		m.ScorecardEvent = e.ID
		m.LiveScore = m.Score
	}
	if resultEdit || liveEdit {
		m.Corrections = append(m.Corrections, ScoreCorrection{Target: editTarget, Source: ctx.Source, Note: ctx.Note, Event: e.ID, Initials: strings.TrimSpace(e.Operator), Attribution: e.Attribution.clone(), Before: before, After: m.revision()})
	}
	if e.Type != MatchCalled && !resultEdit && !s.Matches[m.ID].Started && s.Matches[m.ID].Rules == nil {
		for _, id := range []EntityID{m.RedID, m.WhiteID} {
			if len(s.InjuryHolds(id)) > 0 {
				s.Diagnostics = append(s.Diagnostics, Diagnostic{e.ID, fmt.Sprintf("Competitor %s had an uncleared injury when this bout was recorded.", id)})
			}
		}
	}
	if !ok && s.TeamBouts[m.ID] != "" {
		s.freezePriorTeamForfeits(m.ID)
		s.flagTeamPairing(m, e.ID)
	}
	s.setMatch(m)
	if encounter := s.TeamBouts[m.ID]; encounter != "" {
		s.freezeConsumedTeamForfeits(encounter)
	}
	if !ok || isResultEvent(e.Type) || e.Type == ParticipantCorrected {
		s.refreshSchedule(e.ID)
	}
	return nil
}

func incrementScore(value *int) error {
	if *value == math.MaxInt {
		return fmt.Errorf("score counter overflow")
	}
	*value++
	return nil
}
