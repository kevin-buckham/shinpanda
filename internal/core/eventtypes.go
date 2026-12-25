package core

// ReducerVersion identifies the canonical event-replay semantics supported by
// this build. Sync handshakes and packs refuse incompatible reducer versions
// in plain language instead of silently diverging.
const ReducerVersion = 3

// EventType identifies the kind of change recorded in an event.
type EventType string

// These event types are defined by the current event model.
const (
	TournamentSettingsChanged   EventType = "TournamentSettingsChanged"
	CourtRenamed                EventType = "CourtRenamed"
	WithdrawalRevised           EventType = "WithdrawalRevised"
	PoolPlayoffRecorded         EventType = "PoolPlayoffRecorded"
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
	DeviceInviteIssued   EventType = "DeviceInviteIssued"
	DeviceInviteClaimed  EventType = "DeviceInviteClaimed"
	ResultAdopted        EventType = "ResultAdopted"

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
	BoutStartCancelled   EventType = "BoutStartCancelled"
	DrawDiscarded        EventType = "DrawDiscarded"
	PaperVerified        EventType = "PaperVerified"

	CheckIn               EventType = "CheckIn"
	NoShowCalled          EventType = "NoShowCalled"
	Note                  EventType = "Note"
	AnnouncementPublished EventType = "AnnouncementPublished"
	SpiritAwardRecorded   EventType = "SpiritAwardRecorded"
)

// Known reports whether this version recognizes the event type.
func (t EventType) Known() bool {
	switch t {
	case TournamentSettingsChanged, CourtRenamed, WithdrawalRevised, PoolPlayoffRecorded, TeamForfeitsConfirmed, MedicalClearanceRecorded, TeamEncounterDefined, TeamRepresentativesSelected, LateArrivalPlaced, MainChanged, BackupMainDesignated, CourtDeviceChanged, ScorecardCorrected, ResultCorrected, ScheduledMatchDefined, ScheduleSlotChanged, TeamLineupDefined,
		ClubCreated, ClubMemberDefined, ClubSessionLinked, DojoDefined, PoolDefined, StageDefined, MatchDefined, DivisionRulesChanged, StageRulesChanged, TeamEdited, TournamentCreated, DivisionDefined, CompetitorRegistered, TeamDefined, CourtDefined, DeviceEnrolled, DeviceInviteIssued, DeviceInviteClaimed, ResultAdopted,
		PoolsDrawn, BracketGenerated, SeedingOverride, FeedRuleDefined,
		OwnershipTransferRequested, OwnershipTransferAcked, OwnershipForced,
		MatchCalled, MatchStarted, PointAwarded, HansokuGiven, EnchoStarted, HanteiDecided, MatchEnded, Fusen, Kiken,
		CompetitorEdited, CompetitorWithdrawn, Substitution, ParticipantCorrected, ResultVoided,
		BoutStartCancelled, DrawDiscarded, PaperVerified,
		CheckIn, NoShowCalled, Note, AnnouncementPublished, SpiritAwardRecorded:
		return true
	default:
		return false
	}
}
