package core

import (
	"encoding/json"
	"fmt"
	"strings"
)

// EntityID uses the lowercase hyphenated UUID representation so a map has one key per identity.
type EntityID string

// Valid reports whether id is a nonzero canonical UUID.
func (id EntityID) Valid() bool {
	if len(id) != 36 || id == "00000000-0000-0000-0000-000000000000" {
		return false
	}
	for i, c := range id {
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !strings.ContainsRune("0123456789abcdef", c) {
				return false
			}
		}
	}
	return true
}

// Name preserves the spelling and order chosen by the competitor.
type Name struct {
	Full      string `json:"full"`
	Nafuda    string `json:"nafuda"`
	Family    string `json:"family,omitempty"`
	Given     string `json:"given,omitempty"`
	Romanized string `json:"romanized,omitempty"`
	Reading   string `json:"reading,omitempty"`
	SortKey   string `json:"sort_key,omitempty"`
}

func (n Name) valid() bool {
	return strings.TrimSpace(n.Full) != "" && strings.TrimSpace(n.Nafuda) != ""
}

// ExternalID identifies a competitor within a named external system.
type ExternalID struct {
	Scheme string `json:"scheme"`
	Value  string `json:"value"`
}

// Club is the persistent organization referenced by its session tournaments.
type Club struct {
	ID   EntityID `json:"id"`
	Name string   `json:"name"`
}

// ClubMember records a member’s current name and quick level.
type ClubMember struct {
	ID    EntityID `json:"id"`
	Name  Name     `json:"name"`
	Level string   `json:"level,omitempty"`
}

// ClubSession links a separate tournament log by its tournament UUID.
type ClubSession struct {
	TournamentID EntityID `json:"tournament_id"`
}

// Diagnostic identifies the event responsible for a projection warning.
type Diagnostic struct {
	EventID EventID
	Message string
}

// ClubState contains the club record reconstructed from one verified log.
type ClubState struct {
	Authority   TableAuthority
	Club        Club
	Members     map[EntityID]ClubMember
	Sessions    map[EntityID]ClubSession
	Diagnostics []Diagnostic
}

// RecordOfAuthority identifies the organizer's official record for this event.
type RecordOfAuthority string

// Organizers can run the software alongside paper or designate it as the record.
const (
	PaperRecord      RecordOfAuthority = "paper"
	ElectronicRecord RecordOfAuthority = "electronic"
)

// Tournament identifies a tournament or practice session and its optional club.
type Tournament struct {
	OfficialRecord    RecordOfAuthority  `json:"official_record,omitempty"`
	ProtocolVersion   int                `json:"protocol_version,omitempty"`
	ID                EntityID           `json:"id"`
	Name              string             `json:"name"`
	Date              string             `json:"date,omitempty"`
	ClubID            EntityID           `json:"club_id,omitempty"`
	Mode              string             `json:"mode,omitempty"`
	Practice          bool               `json:"practice,omitempty"`
	ActiveDivision    EntityID           `json:"active_division,omitempty"`
	AttributionPolicy AttributionPolicy  `json:"attribution_policy,omitempty"`
	Display           DisplayPreferences `json:"display,omitzero"`
	Timing            *TimingBudget      `json:"timing,omitempty"`
}

// Dojo identifies a competitor’s dojo within the tournament.
type Dojo struct {
	ID   EntityID `json:"id"`
	Name string   `json:"name"`
}

// Court binds a physical court to its authorized signing device.
type Court struct {
	ID              EntityID `json:"id"`
	Name            string   `json:"name"`
	DeviceID        DeviceID `json:"device_id"`
	AssignmentEvent EventID  `json:"assignment_event,omitzero"`
}

// CourtRename updates a physical court's display name.
type CourtRename struct {
	CourtID EntityID `json:"court_id"`
	Name    string   `json:"name"`
}

// Competitor is one tournament registration, optionally linked to a club member.
type Competitor struct {
	RegistrationOrder int    `json:"registration_order,omitempty"`
	DivisionGroup     string `json:"division_group,omitempty"`
	NotReady          bool   `json:"not_ready,omitempty"`

	ID           EntityID     `json:"id"`
	Name         Name         `json:"name"`
	DojoID       EntityID     `json:"dojo_id,omitempty"`
	ClubMemberID EntityID     `json:"club_member_id,omitempty"`
	ExternalIDs  []ExternalID `json:"external_ids,omitempty"`
	Rank         string       `json:"rank,omitempty"`
	Withdrawn    bool         `json:"-"`
	ExpectedLate bool         `json:"expected_late,omitempty"`
	CheckedIn    bool         `json:"-"`
}

// Division groups competitors by eligibility and supplies match and pool rules.
type Division struct {
	ID            EntityID         `json:"id"`
	Name          string           `json:"name"`
	CourtID       EntityID         `json:"court_id,omitempty"`
	Order         int              `json:"order,omitempty"`
	PlannedFormat string           `json:"planned_format,omitempty"`
	RankBand      string           `json:"rank_band,omitempty"`
	AgeBand       string           `json:"age_band,omitempty"`
	Gender        string           `json:"gender,omitempty"`
	TeamFormat    TeamFormat       `json:"team_format,omitempty"`
	Team          bool             `json:"team,omitempty"`
	Rules         RuleOverride     `json:"rules"`
	PoolRules     PoolRules        `json:"pool_rules"`
	Consolation   ConsolationRules `json:"consolation,omitzero"`
}

// StageKind identifies the format of an activity in a division.
type StageKind string

// Supported stage formats.
const (
	RoundRobin   StageKind = "round_robin"
	Elimination  StageKind = "elimination"
	FreeMatches  StageKind = "free_matches"
	TeamActivity StageKind = "team"
)

// Stage defines an activity, participant list and rule overrides.
type Stage struct {
	// ConsolationOf places this elimination stage after the opening round of the named ladder.
	ConsolationOf EntityID             `json:"consolation_of,omitempty"`
	ID            EntityID             `json:"id"`
	DivisionID    EntityID             `json:"division_id"`
	Name          string               `json:"name"`
	Kind          StageKind            `json:"kind"`
	CompetitorIDs []EntityID           `json:"competitor_ids"`
	Rules         RuleOverride         `json:"rules"`
	RoundRules    map[int]RuleOverride `json:"round_rules,omitempty"`
}

// Pool groups round-robin participants and optionally assigns their court.
type Pool struct {
	ID            EntityID   `json:"id"`
	StageID       EntityID   `json:"stage_id"`
	CourtID       EntityID   `json:"court_id,omitempty"`
	CompetitorIDs []EntityID `json:"competitor_ids"`
}

// Team names a roster of registered competitors.
type Team struct {
	ID            EntityID   `json:"id"`
	Name          string     `json:"name"`
	CompetitorIDs []EntityID `json:"competitor_ids"`
}

// MatchDefinition pairs two registered competitors in a stage.
type MatchDefinition struct {
	PoolID    EntityID `json:"pool_id,omitempty"`
	ID        EntityID `json:"id"`
	StageID   EntityID `json:"stage_id"`
	CourtID   EntityID `json:"court_id,omitempty"`
	RedID     EntityID `json:"red_id"`
	WhiteID   EntityID `json:"white_id"`
	Round     int      `json:"round"`
	MatchCode string   `json:"match_code,omitempty"`
}

// Match combines the scheduled pairing, live tally and confirmed decision.
type Match struct {
	StartEvent          EventID
	StartHLC            HLC
	FirstResultEvent    EventID
	FirstResultHLC      HLC
	ResultHLC           HLC
	ConfirmedOperator   string
	LatestOperator      string
	MatchCode           string
	PaperVerifiedResult EventID
	PaperVerifiedBy     string
	PaperVerifiedNote   string

	ResultSource                                 string      // Reported source of the current official score.
	RulesRecorded                                bool        // The court signed its effective rules for this bout.
	Scorecard                                    []ScoreMark // Live marks in scoring order, including waved-off points.
	ScorecardEvent                               EventID     // Latest edit or live mark, used to reject stale edits.
	OfficialScorecard                            []ScoreMark // Nil when only paper totals are known.
	Corrections                                  []ScoreCorrection
	LiveScore                                    BoutScore // Tally from point, penalty and extension events before confirmation.
	ID, StageID, PoolID, CourtID, RedID, WhiteID EntityID
	OwnerGeneration                              EventID
	InterruptedTakeover                          bool
	InterruptedFromCourt                         EntityID
	Round                                        int
	Called, Started, KeepOrder                   bool
	Score                                        BoutScore
	Rules                                        *MatchRules
	Outcome                                      *RecordedOutcome
	Result                                       *MatchResult
	InjuryEvent                                  EventID // First result recording the currently affected competitor in this bout.
	ResultEvent                                  EventID
}

// TournamentState contains tournament entities and event diagnostics in canonical order.
type TournamentState struct {
	PlayoffDecisions []PoolPlayoff
	OmittedMatches   map[EntityID]bool
	PoolExclusions   map[EntityID][]EntityID

	changedMatches     map[EntityID]struct{} // Set only while collecting durable projection updates.
	deletedMatches     bool                  // True when the latest admitted event removed a match.
	Clearances         map[EntityID]EventID
	Encounters         map[EntityID]TeamEncounterDefinition
	Representatives    map[EntityID][]BoutParticipants
	TeamBouts          map[EntityID]EntityID
	TeamForfeits       map[EntityID]TeamBout
	TeamRemainders     map[EntityID]TeamRemainder
	TeamCalls          map[EntityID]bool
	LatePlacements     []LatePlacement
	Authority          TableAuthority
	Devices            map[DeviceID]DeviceEnrollment
	Invites            map[EntityID]IssuedInvite
	ReviewInbox        []InboxItem
	AdoptedSources     map[string]EventID
	PendingTransfers   map[EntityID]PendingTransfer
	MoveNotices        []CourtMoveNotice
	Announcements      map[EntityID]Announcement
	SpiritAwards       map[EntityID]SpiritAward
	cutoffs            authorityCutoffs
	emittedCutoffs     *authorityCutoffs // Populated only during pre-pass to record valid cutoffs without retaining invalidated ones.
	discoverForceCands bool              // True only during Pass 1 of refineForceCutoffs to propose candidate cutoffs before Pass 2 validates them.
	Schedule           map[EntityID]ScheduledMatch
	Lineups            map[EntityID]TeamLineup
	Pools              map[EntityID]Pool
	Tournament         Tournament
	Dojos              map[EntityID]Dojo
	Courts             map[EntityID]Court
	Competitors        map[EntityID]Competitor
	Divisions          map[EntityID]Division
	Stages             map[EntityID]Stage
	Teams              map[EntityID]Team
	Matches            map[EntityID]Match
	AcceptedEvents     map[EventID]bool
	Diagnostics        []Diagnostic
}

// MatchRef identifies the subject of a match action.
type MatchRef struct {
	MatchID EntityID `json:"match_id"`
}

// CompetitorRef identifies the subject of a roster action.
type CompetitorRef struct {
	CompetitorID EntityID `json:"competitor_id"`
}

// CompetitorPatch replaces only the named registration fields.
type CompetitorPatch struct {
	CompetitorID  EntityID      `json:"competitor_id"`
	Full          *string       `json:"full,omitempty"`
	Nafuda        *string       `json:"nafuda,omitempty"`
	Family        *string       `json:"family,omitempty"`
	Given         *string       `json:"given,omitempty"`
	Reading       *string       `json:"reading,omitempty"`
	Romanized     *string       `json:"romanized,omitempty"`
	SortKey       *string       `json:"sort_key,omitempty"`
	Rank          *string       `json:"rank,omitempty"`
	DojoID        *EntityID     `json:"dojo_id,omitempty"`
	DivisionGroup *string       `json:"division_group,omitempty"`
	NotReady      *bool         `json:"not_ready,omitempty"`
	Withdrawn     *bool         `json:"withdrawn,omitempty"`
	ExternalIDs   *[]ExternalID `json:"external_ids,omitempty"`
}

// TeamPatch updates team fields independently.
type TeamPatch struct {
	TeamID        EntityID    `json:"team_id"`
	Name          *string     `json:"name,omitempty"`
	CompetitorIDs *[]EntityID `json:"competitor_ids,omitempty"`
}

// DivisionRuleChange replaces each supplied group of settings. An empty override restores inheritance.
type DivisionRuleChange struct {
	DivisionID    EntityID          `json:"division_id"`
	Rules         *RuleOverride     `json:"rules,omitempty"`
	TeamFormat    *TeamFormat       `json:"team_format,omitempty"`
	PoolRules     *PoolRules        `json:"pool_rules,omitempty"`
	Consolation   *ConsolationRules `json:"consolation,omitempty"`
	PlannedFormat *string           `json:"planned_format,omitempty"`
}

// StageRuleChange replaces rules for a stage or one numbered round.
type StageRuleChange struct {
	StageID EntityID     `json:"stage_id"`
	Round   int          `json:"round,omitempty"`
	Rules   RuleOverride `json:"rules"`
}

// ResultPayload confirms a decision using the supplied score or the live tally.
type ResultPayload struct {
	ScoreUnreported bool            `json:"score_unreported,omitempty"`
	Source          string          `json:"source,omitempty"`
	Note            string          `json:"note,omitempty"`
	Scorecard       *[]ScoreMark    `json:"scorecard,omitempty"`
	MatchID         EntityID        `json:"match_id"`
	Outcome         RecordedOutcome `json:"outcome"`
	Score           *BoutScore      `json:"score,omitempty"`
}

// ScoreAction identifies the competitor receiving a point or committing a foul.
type ScoreAction struct {
	MatchID      EntityID `json:"match_id"`
	CompetitorID EntityID `json:"competitor_id"`
	Target       string   `json:"target,omitempty"`
}

// ParticipantCorrection updates the red and white competitors on an unconfirmed bout
// (for example, when competitors lined up in the wrong tasuki).
type ParticipantCorrection struct {
	MatchID           EntityID `json:"match_id"`
	RedID             EntityID `json:"red_id"`
	WhiteID           EntityID `json:"white_id"`
	KeepMarksWithSide bool     `json:"keep_marks_with_side,omitempty"`
	Note              string   `json:"note,omitempty"`
}

// BoutStartCancellation returns a mistakenly started unconfirmed bout to the queue.
type BoutStartCancellation struct {
	MatchID EntityID `json:"match_id"`
	Note    string   `json:"note,omitempty"`
}

// DrawDiscard removes a division's draw when no bouts in that division have started.
type DrawDiscard struct {
	DivisionID EntityID `json:"division_id"`
	Note       string   `json:"note,omitempty"`
}

// PaperVerification records that a confirmed result revision was checked against the paper sheet.
type PaperVerification struct {
	MatchID     EntityID `json:"match_id"`
	ResultEvent EventID  `json:"result_event"`
	Note        string   `json:"note,omitempty"`
}

func decode[T any](event Event) (T, error) {
	var value T
	if len(event.Payload) == 0 || strings.TrimSpace(string(event.Payload)) == "null" {
		return value, fmt.Errorf("%s needs a payload", event.Type)
	}
	if err := json.Unmarshal(event.Payload, &value); err != nil {
		return value, fmt.Errorf("decode %s: %w", event.Type, err)
	}
	return value, nil
}

func setNew[T any](records map[EntityID]T, id EntityID, value T) error {
	if !id.Valid() {
		return fmt.Errorf("invalid entity ID %q", id)
	}
	if _, ok := records[id]; ok {
		return fmt.Errorf("ID %s already defined", id)
	}
	records[id] = value
	return nil
}
