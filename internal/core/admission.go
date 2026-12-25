package core

import (
	"errors"
	"fmt"
)

// PrepareTournamentEvent freezes the court's local context before signing a
// new match entry. Other domain and club entries use their ordinary payloads.
func PrepareTournamentEvent(log *Log, bootstrap DeviceID, t EventType, payload any, initials string, supersedes *EventID) (any, error) {
	if needsMatchContext(t) {
		return FoldTournament(log, bootstrap).PrepareMatchPayload(t, payload, initials, supersedes)
	}
	return payload, nil
}

func needsMatchContext(t EventType) bool {
	// Only match entries need additional author-time context.
	//exhaustive:ignore
	switch t {
	case MatchCalled, MatchStarted, PointAwarded, HansokuGiven, EnchoStarted, HanteiDecided,
		MatchEnded, Fusen, Kiken, ResultVoided, ScorecardCorrected, ResultCorrected,
		PaperVerified, BoutStartCancelled, ParticipantCorrected, MedicalClearanceRecorded:
		return true
	default:
		return false
	}
}

// AdmitTournamentEvent checks a new local append against verified history.
// Imports use Log.Add, retaining authentic out-of-authority reports for review.
// A valid out-of-rules match decision applies and may produce advisory diagnostics.
func AdmitTournamentEvent(log *Log, bootstrap DeviceID, e Event) error {
	if err := validateLocalEnvelope(log, bootstrap, e, log.MaxAuthoringHLC()); err != nil {
		return err
	}
	if isClubHistory(log, bootstrap) || (e.Type == ClubCreated && FoldTournament(log, bootstrap).Tournament.ID == "") {
		club := FoldClub(log, bootstrap)
		return club.apply(e, club.Authority.Main, log.keys)
	}
	state := FoldTournament(log, bootstrap)
	return state.applyVerified(e, state.Authority.Main, fieldHistory{}, log.keys)
}

func validateLocalEnvelope(log *Log, bootstrap DeviceID, e Event, maximum HLC) error {
	if bootstrap == "" || !e.ID.Valid() {
		return errors.New("missing bootstrap identity or invalid proposed ID")
	}
	if !e.HLC.Valid() {
		return errors.New("event timestamp exceeds maximum allowed HLC ceiling")
	}
	if err := Verify(e, log.keys[e.ID.Device]); err != nil {
		return fmt.Errorf("verify proposed entry: %w", err)
	}
	if _, ok := log.accepted[e.ID]; ok {
		return ErrIDConflict
	}
	if _, ok := log.quarantined[e.ID]; ok {
		return ErrIDConflict
	}
	if log.Len() > 0 && e.HLC.Compare(maximum) <= 0 {
		return errors.New("local entry must follow accepted history")
	}
	// Validate local role changes against the locally enrolled public identities.
	// Imported history can arrive before its enrollment manifest.
	var target DeviceID
	// Only role changes introduce a new signing identity.
	//exhaustive:ignore
	switch e.Type {
	case MainChanged:
		p, err := decode[MainHandoff](e)
		if err != nil {
			return err
		}
		target = p.Successor
	case BackupMainDesignated:
		p, err := decode[BackupDesignation](e)
		if err != nil {
			return err
		}
		target = p.Backup
	case CourtDeviceChanged:
		p, err := decode[CourtReassignment](e)
		if err != nil {
			return err
		}
		target = p.Device
	case CourtDefined:
		p, err := decode[Court](e)
		if err != nil {
			return err
		}
		target = p.DeviceID
	}
	if target != "" && log.keys[target] == nil {
		return fmt.Errorf("device %q must be enrolled before assigning authority", target)
	}
	return nil
}
