package core

import (
	"cmp"
	"crypto/sha256"
	"fmt"
	"math/big"
	"slices"
)

// TeamFormat controls how competitors advance in one encounter.
type TeamFormat string

// Supported team competition formats.
const (
	PointMatch TeamFormat = "point_match"
	Kachinuki  TeamFormat = "kachinuki"
)

// TeamEncounterDefinition binds two independently submitted lineups to a court.
type TeamEncounterDefinition struct {
	ID          EntityID   `json:"id"`
	StageID     EntityID   `json:"stage_id"`
	CourtID     EntityID   `json:"court_id,omitempty"`
	Round       int        `json:"round,omitempty"`
	RedLineup   EntityID   `json:"red_lineup"`
	WhiteLineup EntityID   `json:"white_lineup"`
	Format      TeamFormat `json:"format,omitempty"`
}

// TeamRepresentativeSelection names each team’s choice for the next deciding bout.
type TeamRepresentativeSelection struct {
	EncounterID EntityID `json:"encounter_id"`
	BoutParticipants
}

// TeamBout retains the court's actual pair alongside the pair expected by the lineup.
type TeamBout struct {
	ScoreUnreported bool `json:",omitempty"`
	ID              EntityID
	Expected        BoutParticipants
	BoutParticipants
	RedIppon, WhiteIppon                                   int
	WinningTeam                                            EntityID
	Complete, Forfeit, Representative, ParticipantConflict bool
}

// TeamEncounterResult includes regulation totals separately from representative decisions.
type TeamEncounterResult struct {
	Bouts []TeamBout
	// Orphaned lists actual bouts outside the current progression after a correction.
	Orphaned             []EntityID
	RedWins, WhiteWins   int
	RedIppon, WhiteIppon *big.Int
	Winner               EntityID
	NeedsRepresentatives bool
	NeedsScore           bool `json:",omitempty"`
	ScoreUnreported      bool `json:",omitempty"`
	// Provisional marks a projection that includes unconfirmed automatic forfeits.
	Provisional bool
	remainder   TeamRemainder
}

// The regular and representative series have separate ID namespaces, so a
// correction that shortens a kachinuki cannot turn an actual bout into a playoff.
func teamBoutID(encounter EntityID, rep bool, index int) EntityID {
	h := sha256.Sum256([]byte(fmt.Sprintf("shinpanda/team-bout/v1/%s/%t/%d", encounter, rep, index)))
	h[6] = h[6]&0x0f | 0x80
	h[8] = h[8]&0x3f | 0x80
	return EntityID(fmt.Sprintf("%x-%x-%x-%x-%x", h[:4], h[4:6], h[6:8], h[8:10], h[10:16]))
}

func (s *TournamentState) teamEncounterEvent(e Event) error {
	if e.Type == TeamRepresentativesSelected {
		p, err := decode[TeamRepresentativeSelection](e)
		if err != nil {
			return err
		}
		current, err := s.TeamEncounter(p.EncounterID)
		if err != nil {
			return err
		}
		d := s.Encounters[p.EncounterID]
		if p.RedID == p.WhiteID || !slices.Contains(s.Teams[s.Lineups[d.RedLineup].TeamID].CompetitorIDs, p.RedID) || !slices.Contains(s.Teams[s.Lineups[d.WhiteLineup].TeamID].CompetitorIDs, p.WhiteID) {
			return fmt.Errorf("representative bout requires one member of each team")
		}
		id := teamBoutID(d.ID, true, len(s.Representatives[d.ID]))
		if s.matchIDUsed(id) {
			return fmt.Errorf("representative bout ID already reserved")
		}
		if current.NeedsRepresentatives {
			for _, b := range current.Bouts {
				if b.Forfeit {
					s.TeamForfeits[b.ID] = b
				}
			}
		} else {
			s.Diagnostics = append(s.Diagnostics, Diagnostic{e.ID, fmt.Sprintf("Representatives were selected for encounter %s outside its current progression.", d.ID)})
		}
		s.freezeTeamRemainder(current)
		s.TeamBouts[id] = d.ID
		s.Representatives[d.ID] = append(s.Representatives[d.ID], p.BoutParticipants)
		return nil
	}
	d, err := decode[TeamEncounterDefinition](e)
	if err != nil {
		return err
	}
	stage := s.Stages[d.StageID]
	red, white := s.Lineups[d.RedLineup], s.Lineups[d.WhiteLineup]
	if stage.Kind != TeamActivity || red.ID == "" || white.ID == "" || red.TeamID == white.TeamID || d.Round < 0 {
		return fmt.Errorf("encounter needs a team stage and lineups for different teams")
	}
	if d.CourtID == "" {
		d.CourtID = s.Divisions[stage.DivisionID].CourtID
	}
	if s.Courts[d.CourtID].ID == "" {
		return fmt.Errorf("unknown encounter court")
	}
	if d.Format == "" {
		d.Format = s.Divisions[stage.DivisionID].TeamFormat
	}
	if d.Format == "" {
		d.Format = PointMatch
	}
	if d.Format != PointMatch && d.Format != Kachinuki {
		return fmt.Errorf("unknown team format %q", d.Format)
	}
	n := max(len(red.Positions), len(white.Positions))
	if d.Format == Kachinuki {
		n = len(red.Positions) + len(white.Positions) - 1
	}
	for i := range n {
		if s.matchIDUsed(teamBoutID(d.ID, false, i)) {
			return fmt.Errorf("encounter bout ID already reserved")
		}
	}
	if err := setNew(s.Encounters, d.ID, d); err != nil {
		return err
	}
	for i := range n {
		s.TeamBouts[teamBoutID(d.ID, false, i)] = d.ID
	}
	return nil
}
func teamPosition(order []EntityID, i int) EntityID {
	if i < len(order) {
		return order[i]
	}
	return ""
}

func (s *TournamentState) encounterBout(d TeamEncounterDefinition, id EntityID, pair BoutParticipants, rep bool) TeamBout {
	b := TeamBout{ID: id, Expected: pair, BoutParticipants: pair, Representative: rep}
	red, white := s.Lineups[d.RedLineup].TeamID, s.Lineups[d.WhiteLineup].TeamID
	if m := s.Matches[id]; m.ID != "" {
		b.BoutParticipants = BoutParticipants{m.RedID, m.WhiteID}
		b.ParticipantConflict = b.Expected != b.BoutParticipants
		if m.Result != nil {
			b.Complete = true
			b.ScoreUnreported = m.Result.ScoreUnreported
			b.Forfeit = m.Result.Kind == OutcomeFusen
			b.RedIppon = m.Result.RedIppon
			b.WhiteIppon = m.Result.WhiteIppon
			switch m.Result.Winner {
			case m.RedID:
				b.WinningTeam = red
			case m.WhiteID:
				b.WinningTeam = white
			}
		}
		return b
	}
	if frozen, ok := s.TeamForfeits[id]; ok {
		frozen.Expected = pair
		frozen.ParticipantConflict = frozen.BoutParticipants != pair
		return frozen
	}
	r, w := s.unavailableForTeamBout(pair.RedID), s.unavailableForTeamBout(pair.WhiteID)
	if r || w {
		b.Complete = true
		b.Forfeit = true
		award := s.effectiveBoutRules(Match{StageID: d.StageID, Round: d.Round}).FusenIppon
		if !r {
			b.WinningTeam = red
			b.RedIppon = award
		}
		if !w {
			b.WinningTeam = white
			b.WhiteIppon = award
		}
	}
	return b
}

func (s *TournamentState) unavailableForTeamBout(id EntityID) bool {
	return id == "" || s.Competitors[id].Withdrawn || len(s.InjuryHolds(id)) > 0
}

// TeamEncounter derives the court's next pairing, regulation totals and winning
// team. Actual scores count for the side fought even after lineup conflicts.
func (s *TournamentState) TeamEncounter(id EntityID) (TeamEncounterResult, error) {
	d, ok := s.Encounters[id]
	if !ok {
		return TeamEncounterResult{}, fmt.Errorf("unknown team encounter %s", id)
	}
	red, white := s.Lineups[d.RedLineup], s.Lineups[d.WhiteLineup]
	result := TeamEncounterResult{RedIppon: new(big.Int), WhiteIppon: new(big.Int)}
	var survivor BoutParticipants
	ri, wi := 0, 0
	for ri < len(red.Positions) || wi < len(white.Positions) {
		if d.Format == Kachinuki && (ri == len(red.Positions) || wi == len(white.Positions)) {
			break
		}
		pair := BoutParticipants{teamPosition(red.Positions, ri), teamPosition(white.Positions, wi)}
		if survivor.RedID != "" {
			pair.RedID = survivor.RedID
		}
		if survivor.WhiteID != "" {
			pair.WhiteID = survivor.WhiteID
		}
		b := s.encounterBout(d, teamBoutID(id, false, len(result.Bouts)), pair, false)
		result.Bouts = append(result.Bouts, b)
		if !b.Complete {
			break
		}
		if b.ScoreUnreported {
			result.ScoreUnreported = true
		} else {
			result.RedIppon.Add(result.RedIppon, big.NewInt(int64(b.RedIppon)))
			result.WhiteIppon.Add(result.WhiteIppon, big.NewInt(int64(b.WhiteIppon)))
		}
		survivor = BoutParticipants{}
		if b.WinningTeam == red.TeamID {
			result.RedWins++
		}
		if b.WinningTeam == white.TeamID {
			result.WhiteWins++
		}
		if d.Format == PointMatch || b.WinningTeam != red.TeamID {
			ri++
		} else {
			survivor.RedID = b.RedID
		}
		if d.Format == PointMatch || b.WinningTeam != white.TeamID {
			wi++
		} else {
			survivor.WhiteID = b.WhiteID
		}
	}
	if result.Bouts[len(result.Bouts)-1].Complete {
		var lead int
		if d.Format == Kachinuki {
			// A winner stays on even if the deciding kiken ends their day.
			// After a final draw, only a remaining available fighter can decide it.
			last := result.Bouts[len(result.Bouts)-1]
			switch last.WinningTeam {
			case red.TeamID:
				lead = 1
			case white.TeamID:
				lead = -1
			default:
				r := TeamRemainder{BoutID: last.ID, RedConsumed: ri, WhiteConsumed: wi, ResultEvent: s.Matches[last.ID].ResultEvent}
				frozen := s.TeamRemainders[last.ID]
				if frozen.BoutID == r.BoutID && frozen.RedConsumed == ri && frozen.WhiteConsumed == wi && frozen.ResultEvent == r.ResultEvent {
					r.Lead = frozen.Lead
				} else {
					for _, who := range red.Positions[ri:] {
						if !s.unavailableForTeamBout(who) {
							r.Lead = 1
							break
						}
					}
					for _, who := range white.Positions[wi:] {
						if !s.unavailableForTeamBout(who) {
							r.Lead = -1
							break
						}
					}
				}
				lead = r.Lead
				result.remainder = r
			}
		} else {
			lead = cmp.Compare(result.RedWins, result.WhiteWins)
			if lead == 0 && result.ScoreUnreported {
				result.NeedsScore = true
			} else if lead == 0 {
				lead = result.RedIppon.Cmp(result.WhiteIppon)
			}
		}
		switch lead {
		case -1:
			result.Winner = white.TeamID
		case 1:
			result.Winner = red.TeamID
		default:
			if result.NeedsScore {
				break
			}
			result.NeedsRepresentatives = true
			for i, pair := range s.Representatives[id] {
				b := s.encounterBout(d, teamBoutID(id, true, i), pair, true)
				result.Bouts = append(result.Bouts, b)
				result.Winner = b.WinningTeam
				result.NeedsRepresentatives = b.Complete && b.WinningTeam == ""
				if !result.NeedsRepresentatives {
					break
				}
			}
		}
	}
	seen := make(map[EntityID]bool, len(result.Bouts))
	for _, b := range result.Bouts {
		seen[b.ID] = true
		if b.Forfeit && s.TeamForfeits[b.ID].ID == "" && s.Matches[b.ID].Result == nil {
			result.Provisional = true
		}
	}
	for match := range s.Matches {
		if s.TeamBouts[match] == id && !seen[match] {
			result.Orphaned = append(result.Orphaned, match)
		}
	}
	slices.Sort(result.Orphaned)
	return result, nil
}

func (s *TournamentState) teamScheduledBout(id EntityID) (ScheduledMatch, bool) {
	encounter, ok := s.TeamBouts[id]
	if !ok {
		return ScheduledMatch{}, false
	}
	d := s.Encounters[encounter]
	p := ScheduledMatch{ScheduledMatchDefinition: ScheduledMatchDefinition{ID: id, StageID: d.StageID, CourtID: d.CourtID, Round: d.Round}, Called: s.TeamCalls[id]}
	result, _ := s.TeamEncounter(encounter)
	for _, b := range result.Bouts {
		if b.ID == id {
			p.BoutParticipants = b.Expected
			break
		}
	}
	return p, true
}

func (s *TournamentState) freezePriorTeamForfeits(id EntityID) {
	encounter, ok := s.TeamBouts[id]
	if !ok {
		return
	}
	result, _ := s.TeamEncounter(encounter)
	for i, b := range result.Bouts {
		if b.ID == id {
			for _, prior := range result.Bouts[:i] {
				if prior.Forfeit {
					s.TeamForfeits[prior.ID] = prior
				}
			}
			return
		}
	}
}

func (s *TournamentState) flagTeamPairing(m Match, event EventID) {
	expected, ok := s.teamScheduledBout(m.ID)
	if ok && (expected.RedID != m.RedID || expected.WhiteID != m.WhiteID) {
		s.Diagnostics = append(s.Diagnostics, Diagnostic{event, fmt.Sprintf("Team lineup for match %s differs from the court's recorded bout.", m.ID)})
	}
}
