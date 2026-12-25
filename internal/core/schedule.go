package core

import (
	"fmt"
	"maps"
	"slices"
)

// TeamLineup assigns roster members to ordered fighting positions for one encounter.
// Empty positions and repeated competitors are intentional. The lineup ID distinguishes encounters.
type TeamLineup struct {
	ID        EntityID   `json:"id"`
	TeamID    EntityID   `json:"team_id"`
	Positions []EntityID `json:"positions"`
}

// ScheduleSlot has exactly one source. Lineup positions are numbered from one.
type ScheduleSlot struct {
	CompetitorID EntityID `json:"competitor_id,omitempty"`
	Bye          bool     `json:"bye,omitempty"`
	PoolID       EntityID `json:"pool_id,omitempty"`
	Rank         int      `json:"rank,omitempty"`
	FirstLossOf  EntityID `json:"first_loss_of,omitempty"`
	WinnerOf     EntityID `json:"winner_of,omitempty"`
	LoserOf      EntityID `json:"loser_of,omitempty"`
	LineupID     EntityID `json:"lineup_id,omitempty"`
	Position     int      `json:"position,omitempty"`
}

// ScheduledMatchDefinition identifies a pairing and the sources for its red and white sides.
type ScheduledMatchDefinition struct {
	Position  int          `json:"position,omitempty"` // One-based printed position within the round, when supplied.
	ID        EntityID     `json:"id"`
	StageID   EntityID     `json:"stage_id"`
	CourtID   EntityID     `json:"court_id,omitempty"`
	Round     int          `json:"round"`
	MatchCode string       `json:"match_code,omitempty"`
	Red       ScheduleSlot `json:"red"`
	White     ScheduleSlot `json:"white"`
}

// ScheduleSlotChange explicitly places a registered entrant into an unfought bye.
type ScheduleSlotChange struct {
	MatchID EntityID     `json:"match_id"`
	Side    string       `json:"side"`
	Slot    ScheduleSlot `json:"slot"`
}

// BoutParticipants captures the two people identified by the owning court.
type BoutParticipants struct {
	RedID   EntityID `json:"red_id"`
	WhiteID EntityID `json:"white_id"`
}

// ScheduledMatch retains both the slot sources and their current resolution.
type ScheduledMatch struct {
	// A reviewed bye remains binding for the signed result the organizer saw.
	RedClosure, WhiteClosure *FirstLossClosure `json:",omitempty"`

	ScheduledMatchDefinition
	BoutParticipants
	OwnerGeneration     EventID
	Called              bool
	ParticipantConflict bool
	RedBye, WhiteBye    bool // Effective byes, including a winner feed from an empty branch.
}

func (s *TournamentState) validSlot(p ScheduleSlot) bool {
	switch {
	case p.CompetitorID != "":
		return p == (ScheduleSlot{CompetitorID: p.CompetitorID}) && s.Competitors[p.CompetitorID].ID != ""
	case p.Bye:
		return p == (ScheduleSlot{Bye: true})
	case p.LineupID != "":
		return p == (ScheduleSlot{LineupID: p.LineupID, Position: p.Position}) && p.Position > 0 && p.Position <= len(s.Lineups[p.LineupID].Positions)
	case p.PoolID != "":
		return p == (ScheduleSlot{PoolID: p.PoolID, Rank: p.Rank}) && p.Rank > 0 && p.Rank <= len(s.Pools[p.PoolID].CompetitorIDs)
	case p.FirstLossOf != "":
		return p == (ScheduleSlot{FirstLossOf: p.FirstLossOf}) && (s.Schedule[p.FirstLossOf].ID != "" || s.Matches[p.FirstLossOf].ID != "")
	case p.WinnerOf != "":
		return p == (ScheduleSlot{WinnerOf: p.WinnerOf}) && (s.Schedule[p.WinnerOf].ID != "" || s.Matches[p.WinnerOf].ID != "")
	case p.LoserOf != "":
		return p == (ScheduleSlot{LoserOf: p.LoserOf}) && (s.Schedule[p.LoserOf].ID != "" || s.Matches[p.LoserOf].ID != "")
	default:
		return false
	}
}

func (s *TournamentState) scheduleEvent(e Event) error {
	// Only main-table schedule events reach this method.
	//exhaustive:ignore
	switch e.Type {
	case TeamLineupDefined:
		p, err := decode[TeamLineup](e)
		if err != nil {
			return err
		}
		team, ok := s.Teams[p.TeamID]
		if !ok || len(p.Positions) == 0 {
			return fmt.Errorf("lineup needs a team and positions")
		}
		for _, id := range p.Positions {
			if id != "" && !slices.Contains(team.CompetitorIDs, id) {
				return fmt.Errorf("lineup competitor outside team roster")
			}
		}
		return setNew(s.Lineups, p.ID, p)
	case ScheduledMatchDefined:
		p, err := decode[ScheduledMatchDefinition](e)
		if err != nil {
			return err
		}
		stage := s.Stages[p.StageID]
		if stage.Kind != Elimination && stage.Kind != TeamActivity {
			return fmt.Errorf("scheduled pairing requires an elimination or team stage")
		}
		if p.CourtID == "" {
			p.CourtID = s.Divisions[stage.DivisionID].CourtID
		}
		if s.Courts[p.CourtID].ID == "" || p.Round < 0 || p.Position < 0 || !s.validSlot(p.Red) || !s.validSlot(p.White) || s.matchIDUsed(p.ID) {
			return fmt.Errorf("invalid scheduled match court, round, slots or ID")
		}
		if err := setNew(s.Schedule, p.ID, ScheduledMatch{ScheduledMatchDefinition: p}); err != nil {
			return err
		}
	case ScheduleSlotChanged:
		p, err := decode[ScheduleSlotChange](e)
		if err != nil {
			return err
		}
		m, ok := s.Schedule[p.MatchID]
		if !ok || m.Called || !s.lateBranchOpen(p.MatchID) || s.Matches[p.MatchID].ID != "" || p.Slot.CompetitorID == "" || !s.validSlot(p.Slot) {
			return fmt.Errorf("bye replacement requires an unfought pairing and registered entrant")
		}
		switch p.Side {
		case "red":
			if !m.Red.Bye || m.WhiteID == p.Slot.CompetitorID {
				return fmt.Errorf("invalid red bye replacement")
			}
			m.Red = p.Slot
		case "white":
			if !m.White.Bye || m.RedID == p.Slot.CompetitorID {
				return fmt.Errorf("invalid white bye replacement")
			}
			m.White = p.Slot
		default:
			return fmt.Errorf("unknown schedule side")
		}
		s.Schedule[m.ID] = m
	default:
		return fmt.Errorf("unknown schedule event %s", e.Type)
	}
	s.refreshSchedule(e.ID)
	return nil
}

func (s *TournamentState) scheduledBout(id EntityID, e Event) (Match, error) {
	p, ok := s.Schedule[id]
	if !ok {
		p, ok = s.teamScheduledBout(id)
	}
	if !ok {
		return Match{}, fmt.Errorf("unknown match %q", id)
	}
	pair := p.BoutParticipants
	if e.Type != MatchCalled {
		var err error
		pair, err = decode[BoutParticipants](e)
		if err != nil {
			return Match{}, err
		}
	}
	if pair.RedID == pair.WhiteID || s.Competitors[pair.RedID].ID == "" || s.Competitors[pair.WhiteID].ID == "" {
		return Match{}, fmt.Errorf("scheduled match requires two identified competitors")
	}
	return Match{ID: id, StageID: p.StageID, CourtID: p.CourtID, OwnerGeneration: p.OwnerGeneration, Round: p.Round, MatchCode: p.MatchCode, RedID: pair.RedID, WhiteID: pair.WhiteID, Called: p.Called}, nil
}

// Feed definitions reject cycles before refreshing dependent pairings.
func (s *TournamentState) refreshSchedule(event EventID) {
	visited := make(map[EntityID]bool, len(s.Schedule))
	// A winner feed is empty only when both upstream slots are known byes.
	// A pending result or an unresolved eligibility decision can still send a fighter.
	emptyWinners := make(map[EntityID]bool)
	isBye := func(slot ScheduleSlot) bool {
		return slot.Bye || emptyWinners[slot.WinnerOf]
	}
	var resolveMatch func(EntityID)
	resolveSlot := func(slot ScheduleSlot) EntityID {
		if slot.PoolID != "" {
			return s.poolRank(slot)
		}
		if slot.FirstLossOf != "" {
			return s.firstLossLoser(slot.FirstLossOf)
		}
		if slot.LineupID != "" {
			return s.Lineups[slot.LineupID].Positions[slot.Position-1]
		}
		source := slot.WinnerOf
		if source == "" {
			source = slot.LoserOf
		}
		if source == "" {
			return slot.CompetitorID
		}
		actual := s.Matches[source]
		if actual.Result != nil {
			winner := actual.Result.Winner
			if slot.WinnerOf != "" || winner == "" {
				return winner
			}
			if actual.RedID == winner {
				return actual.WhiteID
			}
			return actual.RedID
		}
		if actual.ID != "" || slot.LoserOf != "" {
			return ""
		}
		resolveMatch(source)
		upstream := s.Schedule[source]
		if isBye(upstream.Red) {
			return upstream.WhiteID
		}
		if isBye(upstream.White) {
			return upstream.RedID
		}
		return ""
	}
	resolveMatch = func(id EntityID) {
		if visited[id] {
			return
		}
		visited[id] = true
		p := s.Schedule[id]
		s.revalidateClosure(&p.Red, &p.RedClosure)
		s.revalidateClosure(&p.White, &p.WhiteClosure)
		// First-loss eligibility can depend on a bye several rounds upstream.
		// Resolve its current entrants before reading the consolation feed.
		for _, slot := range []ScheduleSlot{p.Red, p.White} {
			if source := slotMatchSource(slot); s.Schedule[source].ID != "" {
				resolveMatch(source)
			}
		}
		p.RedID = resolveSlot(p.Red)
		p.WhiteID = resolveSlot(p.White)
		m := s.Matches[id]
		p.RedBye, p.WhiteBye = isBye(p.Red), isBye(p.White)
		emptyWinners[id] = m.ID == "" && p.RedBye && p.WhiteBye
		samePair := m.RedID == p.RedID && m.WhiteID == p.WhiteID
		if !samePair && s.TeamBouts[id] == "" && s.Stages[p.StageID].Kind != TeamActivity {
			// In individual brackets, swapping Red/White tasuki between the exact
			// same two scheduled competitors is not a participant conflict.
			samePair = m.RedID == p.WhiteID && m.WhiteID == p.RedID
		}
		conflict := m.ID != "" && !samePair
		if conflict && !p.ParticipantConflict {
			s.Diagnostics = append(s.Diagnostics, Diagnostic{event, fmt.Sprintf("Scheduled participants for match %s differ from the court's recorded bout.", id)})
		}
		p.ParticipantConflict = conflict
		s.Schedule[id] = p
	}
	for _, id := range slices.Sorted(maps.Keys(s.Schedule)) {
		resolveMatch(id)
	}
}

// Replacing a closed slot with another feed or a late entrant supersedes the
// closure. A correction to the reviewed result reopens an unchanged closed slot.
func (s *TournamentState) revalidateClosure(slot *ScheduleSlot, reviewed **FirstLossClosure) {
	closure := *reviewed
	if closure == nil {
		return
	}
	if !slot.Bye {
		*reviewed = nil
		return
	}
	if s.Matches[closure.SourceID].ResultEvent != closure.ResultEvent {
		*slot = ScheduleSlot{FirstLossOf: closure.SourceID}
		*reviewed = nil
	}
}
