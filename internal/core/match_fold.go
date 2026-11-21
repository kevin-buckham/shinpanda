package core

import (
	"fmt"
	"math"
)

func isResultEvent(t EventType) bool {
	return t == MatchEnded || t == HanteiDecided || t == Fusen || t == Kiken || t == ResultVoided
}

func (s *TournamentState) matchEvent(e Event, main DeviceID) error {
	ref, err := decode[MatchRef](e)
	if err != nil {
		return err
	}
	m, ok := s.Matches[ref.MatchID]
	if !ok {
		return fmt.Errorf("unknown match %q", ref.MatchID)
	}
	correction := e.Supersedes != nil && m.Result != nil && *e.Supersedes == m.ResultEvent
	if s.Courts[m.CourtID].DeviceID != e.ID.Device && (e.ID.Device != main || !correction) {
		return fmt.Errorf("result or action from a non-owning device for match %s", m.ID)
	}
	if e.Supersedes != nil && !correction {
		return fmt.Errorf("correction must reference the active result for this match")
	}
	if m.Result != nil && !correction {
		return fmt.Errorf("match has a confirmed result; correction must supersede it")
	}
	if m.Rules == nil && e.Type != MatchCalled {
		stage := s.Stages[m.StageID]
		rules := ResolveRules(s.Divisions[stage.DivisionID].Rules, stage.Rules, stage.RoundRules[m.Round])
		m.Rules = &rules
	}
	// Only match actions reach this helper.
	//exhaustive:ignore
	switch e.Type {
	case MatchCalled:
		m.Called = true
	case MatchStarted:
		m.Started = true
	case EnchoStarted:
		if err := incrementScore(&m.Score.Encho); err != nil {
			return err
		}
	case PointAwarded, HansokuGiven:
		p, err := decode[ScoreAction](e)
		if err != nil {
			return err
		}
		if p.CompetitorID != m.RedID && p.CompetitorID != m.WhiteID {
			return fmt.Errorf("scorer is not in the match")
		}
		score := &m.Score.RedIppon
		if e.Type == PointAwarded && p.CompetitorID == m.WhiteID {
			score = &m.Score.WhiteIppon
		}
		if e.Type == HansokuGiven {
			score = &m.Score.RedHansoku
			if p.CompetitorID == m.WhiteID {
				score = &m.Score.WhiteHansoku
			}
		}
		if err := incrementScore(score); err != nil {
			return err
		}
	case MatchEnded, HanteiDecided, Fusen, Kiken:
		p, err := decode[ResultPayload](e)
		if err != nil {
			return err
		}
		if e.Type == HanteiDecided && p.Outcome.Kind != OutcomeHantei || e.Type == Fusen && p.Outcome.Kind != OutcomeFusen || e.Type == Kiken && p.Outcome.Kind != OutcomeKiken {
			return fmt.Errorf("decision kind does not match %s", e.Type)
		}
		m.Score = m.LiveScore
		if p.Score != nil {
			m.Score = *p.Score
		}
		if err := p.Outcome.ValidateScore(m.RedID, m.WhiteID, m.Score, *m.Rules); err != nil {
			return err
		}
		result := DeriveResult(m.RedID, m.WhiteID, m.Score, p.Outcome, *m.Rules)
		m.Result = &result
		m.Outcome = &p.Outcome
		m.ResultEvent = e.ID
		for _, flag := range result.Flags {
			s.Diagnostics = append(s.Diagnostics, Diagnostic{e.ID, flag})
		}
	case ResultVoided:
		if !correction {
			return fmt.Errorf("void must supersede the active result")
		}
		m.Score = m.LiveScore
		m.Result = nil
		m.Outcome = nil
		m.ResultEvent = EventID{}
	default:
		return fmt.Errorf("unsupported match event %s", e.Type)
	}
	if e.Type == PointAwarded || e.Type == HansokuGiven || e.Type == EnchoStarted {
		m.LiveScore = m.Score
	}
	s.Matches[m.ID] = m
	return nil
}

func incrementScore(value *int) error {
	if *value == math.MaxInt {
		return fmt.Errorf("score counter overflow")
	}
	*value++
	return nil
}
