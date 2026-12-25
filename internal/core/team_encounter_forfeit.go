package core

import (
	"fmt"
	"slices"
	"strings"
)

// TeamForfeitConfirmation captures the progression the court saw at the end
// of regulation or a representative bout. Source revisions prevent a stale
// confirmation from finalizing a different decision with coincidentally equal scores.
type TeamForfeitConfirmation struct {
	EncounterID          EntityID           `json:"encounter_id"`
	Winner               EntityID           `json:"winner,omitempty"`
	NeedsRepresentatives bool               `json:"needs_representatives,omitempty"`
	Bouts                []TeamForfeitEntry `json:"bouts"`
	Assignment           EventID            `json:"assignment,omitzero"`
}

// TeamForfeitEntry records the expected and actual competitors, decision,
// score, and either the existing result revision or the proposed forfeit rules.
type TeamForfeitEntry struct {
	Bout        TeamBout   `json:"bout"`
	ResultEvent EventID    `json:"result_event"`
	Rules       MatchRules `json:"rules"`
	Pending     bool       `json:"pending,omitempty"`
}

// PrepareTeamForfeitConfirmation captures the decisions and awards the owning court is confirming.
func (s TournamentState) PrepareTeamForfeitConfirmation(id EntityID) (TeamForfeitConfirmation, error) {
	current, err := s.TeamEncounter(id)
	if err != nil {
		return TeamForfeitConfirmation{}, err
	}
	if !current.Provisional || current.Winner == "" && !current.NeedsRepresentatives {
		return TeamForfeitConfirmation{}, fmt.Errorf("no terminal team forfeits awaiting confirmation")
	}
	d := s.Encounters[id]
	p := TeamForfeitConfirmation{
		EncounterID:          id,
		Winner:               current.Winner,
		NeedsRepresentatives: current.NeedsRepresentatives,
		Assignment:           s.Courts[d.CourtID].AssignmentEvent,
	}
	for _, b := range current.Bouts {
		m := s.Matches[b.ID]
		entry := TeamForfeitEntry{Bout: b, ResultEvent: m.ResultEvent, Pending: b.Forfeit && s.TeamForfeits[b.ID].ID == "" && m.Result == nil}
		if entry.Pending {
			entry.Rules = s.effectiveBoutRules(Match{StageID: d.StageID, Round: d.Round})
		}
		p.Bouts = append(p.Bouts, entry)
	}
	return p, nil
}

func (s *TournamentState) confirmTeamForfeits(e Event) error {
	p, err := decode[TeamForfeitConfirmation](e)
	if err != nil {
		return err
	}
	d := s.Encounters[p.EncounterID]
	if s.deviceRevoked(e.ID.Device, e.ID.Seq) {
		reason := "Revoked station attempted team forfeit confirmation"
		s.recordInbox(e, "", d.CourtID, reason)
		return fmt.Errorf("%s", reason)
	}
	role := s.deviceRole(e.ID.Device)
	if d.ID == "" || s.Courts[d.CourtID].DeviceID != e.ID.Device ||
		(s.Tournament.ProtocolVersion >= 2 && (!s.isEnrolledActive(e.ID.Device) || role == RoleDisplay || role == RoleSpare || s.roleCutOff(e.ID.Device, role, e.ID.Seq))) {
		return fmt.Errorf("only the owning court can confirm team forfeits")
	}
	court := s.Courts[d.CourtID]
	assignCheck := p.Assignment
	if !assignCheck.Valid() {
		assignCheck = court.AssignmentEvent
	}
	if cutoff, ok := s.cutoffs.courtCutoffs[courtCutoffKey{courtID: d.CourtID, assignment: assignCheck, device: e.ID.Device}]; ok && e.ID.Seq > cutoff {
		reason := "Court assignment changed; team forfeit confirmation exceeded handoff cutoff"
		s.recordInbox(e, "", d.CourtID, reason)
		return fmt.Errorf("%s", reason)
	}
	if s.Tournament.ProtocolVersion >= 2 && (!p.Assignment.Valid() || p.Assignment != court.AssignmentEvent) {
		reason := "Stale court assignment on team forfeit confirmation"
		s.recordInbox(e, "", d.CourtID, reason)
		return fmt.Errorf("%s", reason)
	}
	current, err := s.PrepareTeamForfeitConfirmation(p.EncounterID)
	if err != nil {
		return err
	}
	if p.Winner != current.Winner || p.NeedsRepresentatives != current.NeedsRepresentatives || !slices.Equal(p.Bouts, current.Bouts) {
		return fmt.Errorf("team forfeit confirmation no longer matches the current encounter")
	}
	for _, entry := range p.Bouts {
		if !entry.Pending {
			continue
		}
		b := entry.Bout
		s.TeamForfeits[b.ID] = b
		if b.RedID == "" || b.WhiteID == "" || b.RedID == b.WhiteID || b.WinningTeam == "" {
			continue
		}
		affected := b.RedID
		if b.WinningTeam == s.Lineups[d.RedLineup].TeamID {
			affected = b.WhiteID
		}
		outcome := RecordedOutcome{Kind: OutcomeFusen, Affected: affected}
		rules := entry.Rules
		result := DeriveResult(b.RedID, b.WhiteID, BoutScore{}, outcome, rules)
		op := strings.TrimSpace(e.Operator)
		s.setMatch(Match{ID: b.ID, StageID: d.StageID, CourtID: d.CourtID, Round: d.Round, RedID: b.RedID, WhiteID: b.WhiteID, Called: s.TeamCalls[b.ID], Rules: &rules, RulesRecorded: true, ResultEvent: e.ID, ResultHLC: e.HLC, ConfirmedOperator: op, LatestOperator: op, Result: &result, Outcome: &outcome})
	}
	s.freezeConsumedTeamForfeits(d.ID)
	s.refreshSchedule(e.ID)
	return nil
}

// TeamRemainder captures the bench available when the final kachinuki draw
// was decided. A different deciding result or queue position reopens it.
type TeamRemainder struct {
	BoutID                     EntityID
	ResultEvent                EventID
	RedConsumed, WhiteConsumed int
	Lead                       int
}

func (s *TournamentState) freezeTeamRemainder(result TeamEncounterResult) {
	r := result.remainder
	if r.BoutID != "" && (s.Matches[r.BoutID].Result != nil || s.TeamForfeits[r.BoutID].ID != "") {
		s.TeamRemainders[r.BoutID] = r
	}
}

// A later court record can arrive before the earlier decision that resolves
// its lineup. Freeze intervening unplayed positions when the order becomes known.
func (s *TournamentState) freezeConsumedTeamForfeits(encounter EntityID) {
	current, err := s.TeamEncounter(encounter)
	if err != nil {
		return
	}
	consumed := false
	for i := len(current.Bouts) - 1; i >= 0; i-- {
		b := current.Bouts[i]
		if consumed && b.Forfeit && s.Matches[b.ID].ID == "" {
			s.TeamForfeits[b.ID] = b
		}
		if s.TeamCalls[b.ID] || s.Matches[b.ID].ID != "" {
			consumed = true
		}
	}
	s.freezeTeamRemainder(current)
}
