package core

import (
	"fmt"
	"strings"
)

// FoldClub projects one club log. The caller supplies the organizer's trusted device.
func FoldClub(log *Log, main DeviceID) ClubState {
	return replayClub(log, main, appliedRequests{})
}

func replayClub(log *Log, main DeviceID, receipts appliedRequests) ClubState {
	state := ClubState{Authority: TableAuthority{Main: main}, Members: make(map[EntityID]ClubMember), Sessions: make(map[EntityID]ClubSession)}
	for _, event := range log.Ordered() {
		duplicate, err := receipts.duplicate(event)
		if !duplicate {
			err = state.apply(event, state.Authority.Main, log.keys)
			if err == nil {
				receipts.record(event)
			}
		}
		if err != nil {
			state.Diagnostics = append(state.Diagnostics, Diagnostic{event.ID, err.Error()})
		}
	}
	return state
}

func (s *ClubState) apply(e Event, main DeviceID, keys KeyRing) error {
	if s.Club.ID != "" && e.Supersedes == nil && (e.Type == MainChanged || e.Type == BackupMainDesignated) {
		return s.Authority.change(s.Club.ID, e, keys)
	}
	if e.ID.Device != main {
		return fmt.Errorf("club organizer required")
	}
	if e.Supersedes != nil {
		return fmt.Errorf("unsupported club correction")
	}
	if s.Club.ID == "" && e.Type != ClubCreated {
		return fmt.Errorf("club must be created first")
	}
	switch e.Type {
	case ClubCreated:
		p, err := decode[Club](e)
		if err != nil {
			return err
		}
		if s.Club.ID != "" || !p.ID.Valid() || strings.TrimSpace(p.Name) == "" {
			return fmt.Errorf("invalid or duplicate club")
		}
		s.Club = p
		s.Authority = TableAuthority{Main: e.ID.Device, Revision: e.ID}
	case ClubMemberDefined:
		p, err := decode[ClubMember](e)
		if err != nil {
			return err
		}
		if !p.ID.Valid() || !p.Name.valid() {
			return fmt.Errorf("invalid member ID or name")
		}
		s.Members[p.ID] = p
	case ClubSessionLinked:
		p, err := decode[ClubSession](e)
		if err != nil {
			return err
		}
		return setNew(s.Sessions, p.TournamentID, p)
	case MainChanged, BackupMainDesignated:
		return fmt.Errorf("invalid authority transition")
	case TournamentSettingsChanged, CourtRenamed, WithdrawalRevised, PoolPlayoffRecorded, TeamForfeitsConfirmed, MedicalClearanceRecorded, TeamEncounterDefined, TeamRepresentativesSelected, LateArrivalPlaced, ScheduledMatchDefined, ScheduleSlotChanged, TeamLineupDefined, ScorecardCorrected, ResultCorrected, CourtDeviceChanged, TournamentCreated, DivisionDefined, CompetitorRegistered, TeamDefined, CourtDefined, DeviceEnrolled, DeviceInviteIssued, DeviceInviteClaimed, ResultAdopted, PoolsDrawn, BracketGenerated, SeedingOverride, FeedRuleDefined, OwnershipTransferRequested, OwnershipTransferAcked, OwnershipForced, MatchCalled, MatchStarted, PointAwarded, HansokuGiven, EnchoStarted, HanteiDecided, MatchEnded, Fusen, Kiken, CompetitorEdited, CompetitorWithdrawn, Substitution, ParticipantCorrected, ResultVoided, BoutStartCancelled, DrawDiscarded, PaperVerified, CheckIn, NoShowCalled, Note, AnnouncementPublished, SpiritAwardRecorded, DojoDefined, PoolDefined, StageDefined, MatchDefined, DivisionRulesChanged, StageRulesChanged, TeamEdited:
		return fmt.Errorf("%s belongs to a tournament log", e.Type)
	default:
		return fmt.Errorf("unknown event type %q", e.Type)
	}
	return nil
}
