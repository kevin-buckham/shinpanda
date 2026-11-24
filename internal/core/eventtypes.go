package core

// EventType identifies the kind of change recorded in an event.
type EventType string

// These event types are defined by the current event model.
const (
	PracticeSettingsChanged     EventType = "PracticeSettingsChanged"
	PracticeDivisionChanged     EventType = "PracticeDivisionChanged"
	PracticeAbsenceApplied      EventType = "PracticeAbsenceApplied"
	PracticeRosterChanged       EventType = "PracticeRosterChanged"
	PracticePoolRanked          EventType = "PracticePoolRanked"
	PracticeActivityPrepared    EventType = "PracticeActivityPrepared"
	PracticeTimingChanged       EventType = "PracticeTimingChanged"
	TeamForfeitsConfirmed       EventType = "TeamForfeitsConfirmed"
	MedicalClearanceRecorded    EventType = "MedicalClearanceRecorded"
	TeamEncounterDefined        EventType = "TeamEncounterDefined"
	TeamRepresentativesSelected EventType = "TeamRepresentativesSelected"
	LateArrivalPlaced           EventType = "LateArrivalPlaced"
	MainChanged                 EventType = "MainChanged"
	BackupMainDesignated        EventType = "BackupMainDesignated"
	CourtDeviceChanged          EventType = "CourtDeviceChanged"
	ScorecardCorrected          EventType = "ScorecardCorrected"
	ResultCorrected             EventType = "ResultCorrected"
	ScheduledMatchDefined       EventType = "ScheduledMatchDefined"
	ScheduleSlotChanged         EventType = "ScheduleSlotChanged"
	TeamLineupDefined           EventType = "TeamLineupDefined"
	ClubCreated                 EventType = "ClubCreated"
	ClubMemberDefined           EventType = "ClubMemberDefined"
	ClubSessionLinked           EventType = "ClubSessionLinked"
	DojoDefined                 EventType = "DojoDefined"
	PoolDefined                 EventType = "PoolDefined"
	StageDefined                EventType = "StageDefined"
	MatchDefined                EventType = "MatchDefined"
	DivisionRulesChanged        EventType = "DivisionRulesChanged"
	StageRulesChanged           EventType = "StageRulesChanged"
	TeamEdited                  EventType = "TeamEdited"

	TournamentCreated    EventType = "TournamentCreated"
	DivisionDefined      EventType = "DivisionDefined"
	CompetitorRegistered EventType = "CompetitorRegistered"
	TeamDefined          EventType = "TeamDefined"
	CourtDefined         EventType = "CourtDefined"
	DeviceEnrolled       EventType = "DeviceEnrolled"

	PoolsDrawn       EventType = "PoolsDrawn"
	BracketGenerated EventType = "BracketGenerated"
	SeedingOverride  EventType = "SeedingOverride"
	FeedRuleDefined  EventType = "FeedRuleDefined"

	OwnershipTransferRequested EventType = "OwnershipTransferRequested"
	OwnershipTransferAcked     EventType = "OwnershipTransferAcked"
	OwnershipForced            EventType = "OwnershipForced"

	MatchCalled   EventType = "MatchCalled"
	MatchStarted  EventType = "MatchStarted"
	PointAwarded  EventType = "PointAwarded"
	HansokuGiven  EventType = "HansokuGiven"
	EnchoStarted  EventType = "EnchoStarted"
	HanteiDecided EventType = "HanteiDecided"
	MatchEnded    EventType = "MatchEnded"
	Fusen         EventType = "Fusen"
	Kiken         EventType = "Kiken"

	CompetitorEdited     EventType = "CompetitorEdited"
	CompetitorWithdrawn  EventType = "CompetitorWithdrawn"
	Substitution         EventType = "Substitution"
	ParticipantCorrected EventType = "ParticipantCorrected"
	ResultVoided         EventType = "ResultVoided"

	CheckIn      EventType = "CheckIn"
	NoShowCalled EventType = "NoShowCalled"
	Note         EventType = "Note"
)

// Known reports whether this version recognizes the event type.
func (t EventType) Known() bool {
	switch t {
	case PracticeSettingsChanged, PracticeDivisionChanged, PracticePoolRanked, PracticeAbsenceApplied, PracticeRosterChanged, PracticeActivityPrepared, PracticeTimingChanged, TeamForfeitsConfirmed, MedicalClearanceRecorded, TeamEncounterDefined, TeamRepresentativesSelected, LateArrivalPlaced, MainChanged, BackupMainDesignated, CourtDeviceChanged, ScorecardCorrected, ResultCorrected, ScheduledMatchDefined, ScheduleSlotChanged, TeamLineupDefined,
		ClubCreated, ClubMemberDefined, ClubSessionLinked, DojoDefined, PoolDefined, StageDefined, MatchDefined, DivisionRulesChanged, StageRulesChanged, TeamEdited, TournamentCreated, DivisionDefined, CompetitorRegistered, TeamDefined, CourtDefined, DeviceEnrolled,
		PoolsDrawn, BracketGenerated, SeedingOverride, FeedRuleDefined,
		OwnershipTransferRequested, OwnershipTransferAcked, OwnershipForced,
		MatchCalled, MatchStarted, PointAwarded, HansokuGiven, EnchoStarted, HanteiDecided, MatchEnded, Fusen, Kiken,
		CompetitorEdited, CompetitorWithdrawn, Substitution, ParticipantCorrected, ResultVoided,
		CheckIn, NoShowCalled, Note:
		return true
	default:
		return false
	}
}
