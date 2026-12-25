package core

import (
	"fmt"
	"slices"
	"strings"
)

// ConsolationRules govern a division's first-match-loser feed. The zero value
// skips byes and walkover wins, and excludes kiken and fusen losses. An injured
// competitor still needs clearance before being offered another bout.
type ConsolationRules struct {
	CountByeAsMatch      bool `json:"count_bye_as_match,omitempty"`
	CountFusenWinAsMatch bool `json:"count_fusen_win_as_match,omitempty"`
	AllowFusenLoss       bool `json:"allow_fusen_loss,omitempty"`
	AllowKikenLoss       bool `json:"allow_kiken_loss,omitempty"`
}

// MedicalClearance records the court or main table's report of a doctor's
// clearance for a specific injury. The signed envelope identifies the recorder.
type MedicalClearance struct {
	MatchID         EntityID `json:"match_id"`
	CompetitorID    EntityID `json:"competitor_id"`
	InjuryEvent     EventID  `json:"injury_event"`
	Assignment      EventID  `json:"assignment,omitzero"`
	OwnerGeneration EventID  `json:"owner_generation,omitzero"`
}

func (s *TournamentState) clearInjury(e Event, main DeviceID) error {
	p, err := decode[MedicalClearance](e)
	if err != nil {
		return err
	}
	m := s.Matches[p.MatchID]
	if m.Outcome == nil || m.Outcome.Kind != OutcomeKiken || m.Outcome.Affected != p.CompetitorID || !p.InjuryEvent.Valid() || m.InjuryEvent != p.InjuryEvent {
		return fmt.Errorf("clearance requires the active injury and affected competitor")
	}
	if s.deviceRevoked(e.ID.Device, e.ID.Seq) {
		reason := "Revoked station attempted medical clearance"
		s.recordInbox(e, m.ID, m.CourtID, reason)
		return fmt.Errorf("%s", reason)
	}
	court := s.Courts[m.CourtID]
	isActiveMain := e.ID.Device == main && !s.mainCutOff(e.ID.Device, e.ID.Seq)
	role := s.deviceRole(e.ID.Device)
	isCourtOwner := e.ID.Device == court.DeviceID && (s.Tournament.ProtocolVersion < 2 || (s.isEnrolledActive(e.ID.Device) && role != RoleDisplay && role != RoleSpare && !s.roleCutOff(e.ID.Device, role, e.ID.Seq)))
	if isCourtOwner && !isActiveMain {
		assignCheck := p.Assignment
		if !assignCheck.Valid() {
			assignCheck = court.AssignmentEvent
		}
		if cutoff, ok := s.cutoffs.courtCutoffs[courtCutoffKey{courtID: m.CourtID, assignment: assignCheck, device: e.ID.Device}]; ok && e.ID.Seq > cutoff {
			reason := "Court assignment changed; medical clearance exceeded handoff cutoff"
			s.recordInbox(e, m.ID, m.CourtID, reason)
			return fmt.Errorf("%s", reason)
		}
		if s.Tournament.ProtocolVersion >= 2 && (!p.Assignment.Valid() || p.Assignment != court.AssignmentEvent) {
			reason := "Stale court assignment on medical clearance"
			s.recordInbox(e, m.ID, m.CourtID, reason)
			return fmt.Errorf("%s", reason)
		}
		if s.matchForceCutOff(m.ID, m.OwnerGeneration, e.ID.Device, e.ID.Seq) {
			reason := "Match was moved by forced transfer; medical clearance exceeded cutoff"
			s.recordInbox(e, m.ID, m.CourtID, reason)
			return fmt.Errorf("%s", reason)
		}
		if m.OwnerGeneration.Valid() && p.OwnerGeneration != m.OwnerGeneration {
			reason := "Stale match ownership generation on medical clearance"
			s.recordInbox(e, m.ID, m.CourtID, reason)
			return fmt.Errorf("%s", reason)
		}
	}
	if (!isActiveMain && !isCourtOwner) || strings.TrimSpace(e.Operator) == "" {
		return fmt.Errorf("clearance requires owning court or main table and recorder initials")
	}
	if s.Clearances[m.ID] == p.InjuryEvent {
		return fmt.Errorf("injury already cleared")
	}
	s.Clearances[m.ID] = p.InjuryEvent
	s.refreshSchedule(e.ID)
	return nil
}

// InjuryHolds returns the matches in which a competitor has an active injury
// awaiting clearance, including kiken wins caused by an opponent's foul.
func (s *TournamentState) InjuryHolds(competitor EntityID) []EntityID {
	var holds []EntityID
	for _, m := range s.Matches {
		if m.Outcome != nil && m.Outcome.Kind == OutcomeKiken && m.Outcome.Affected == competitor && m.InjuryEvent != s.Clearances[m.ID] {
			holds = append(holds, m.ID)
		}
	}
	slices.Sort(holds)
	return holds
}

// firstLossLoser resolves a first-match-loser feed within its source ladder.
// Walkovers/played results use the court's actual pairing. Unfought byes are
// schedule nodes and have no match record.
func (s *TournamentState) firstLossLoser(id EntityID) EntityID {
	m := s.Matches[id]
	if m.Result == nil || m.Result.Winner == "" || m.Outcome == nil {
		return ""
	}
	loser := m.RedID
	if loser == m.Result.Winner {
		loser = m.WhiteID
	}
	rules := s.Divisions[s.Stages[m.StageID].DivisionID].Consolation
	if len(s.InjuryHolds(loser)) > 0 || (m.Outcome.Kind == OutcomeFusen && !rules.AllowFusenLoss) {
		return ""
	}
	if m.Outcome.Kind == OutcomeKiken && !rules.AllowKikenLoss && (m.Outcome.Affected != loser || !m.InjuryEvent.Valid() || s.Clearances[m.ID] != m.InjuryEvent) {
		return ""
	}
	// Round zero is used for play-ins. Consecutive play-ins are ordered by
	// their feed edges even when they share a display round.
	ancestors := s.stageAncestors(m)
	for _, previous := range s.Matches {
		if previous.StageID != m.StageID || (previous.Round >= m.Round && !ancestors[previous.ID]) || previous.Result == nil || previous.Outcome == nil || (previous.RedID != loser && previous.WhiteID != loser) {
			continue
		}
		if previous.Outcome.Kind != OutcomeFusen || previous.Result.Winner != loser || rules.CountFusenWinAsMatch {
			return ""
		}
	}
	if rules.CountByeAsMatch {
		for source := range ancestors {
			bye := s.Schedule[source]
			advancedRed := (bye.WhiteBye || bye.White.Bye) && bye.RedID == loser
			advancedWhite := (bye.RedBye || bye.Red.Bye) && bye.WhiteID == loser
			if bye.ID != "" && s.Matches[bye.ID].ID == "" && (advancedRed || advancedWhite) {
				return ""
			}
		}
	}
	return loser
}

// stageAncestors returns the upstream matches in the same stage. Pool matches
// and matches from a different activity do not use up a ladder's first bout.
func (s *TournamentState) stageAncestors(m Match) map[EntityID]bool {
	seen := map[EntityID]bool{}
	pending := []EntityID{m.ID}
	for len(pending) > 0 {
		id := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		p := s.Schedule[id]
		for _, slot := range []ScheduleSlot{p.Red, p.White} {
			source := slotMatchSource(slot)
			if source == "" || seen[source] || (s.Schedule[source].StageID != m.StageID && s.Matches[source].StageID != m.StageID) {
				continue
			}
			seen[source] = true
			pending = append(pending, source)
		}
	}
	return seen
}
