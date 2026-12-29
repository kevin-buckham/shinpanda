package core

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// FoldTournament replays only accepted events. The identity supplied for the main table
// is a trust anchor established when opening the log, independent of event payloads.
func FoldTournament(log *Log, main DeviceID) TournamentState {
	return replayTournament(log, main, appliedRequests{}, fieldHistory{})
}

func replayTournament(log *Log, main DeviceID, receipts appliedRequests, edits fieldHistory) TournamentState {
	ordered := log.Ordered()
	cutoffs := discoverAuthorityCutoffs(ordered, main, log.keys)
	// When OwnershipForced events exist, validate them through a full replay pass
	// so ONLY forces that pass full match/transfer/eligibility validation install
	// matchForceCutoffs, and rejected forces leave zero effective cutoffs!
	if slices.ContainsFunc(ordered, func(e Event) bool { return e.Type == OwnershipForced }) {
		cutoffs = refineForceCutoffs(ordered, main, log.keys, cutoffs)
	}
	state := newTournamentState(main, cutoffs)
	for _, event := range ordered {
		scoped := state.Tournament.ProtocolVersion >= 2
		duplicate, err := receipts.duplicateScoped(event, scoped)
		if !duplicate {
			err = state.applyVerified(event, state.Authority.Main, edits, log.keys)
			if err == nil {
				receipts.recordScoped(event, state.Tournament.ProtocolVersion >= 2)
				state.AcceptedEvents[event.ID] = true
			}
		}
		if err != nil {
			state.Diagnostics = append(state.Diagnostics, Diagnostic{event.ID, err.Error()})
		}
	}
	return state
}

func refineForceCutoffs(ordered []Event, main DeviceID, keys KeyRing, base authorityCutoffs) authorityCutoffs {
	run := func(initial authorityCutoffs, discoverCandidates bool) authorityCutoffs {
		s := newTournamentState(main, initial)
		emitted := base.clone()
		emitted.matchForceCutoffs = nil
		s.emittedCutoffs = &emitted
		s.discoverForceCands = discoverCandidates
		receipts := appliedRequests{}
		edits := fieldHistory{}
		for _, e := range ordered {
			scoped := s.Tournament.ProtocolVersion >= 2
			dup, err := receipts.duplicateScoped(e, scoped)
			if dup || err != nil {
				continue
			}
			if err := s.applyVerified(e, s.Authority.Main, edits, keys); err == nil {
				receipts.recordScoped(e, s.Tournament.ProtocolVersion >= 2)
			}
		}
		return emitted
	}
	// Pass 1 proposes candidate force cutoffs for syntactically/authority-valid
	// OwnershipForced events (even when an unseen offline event with earlier HLC
	// ran first in Pass 1). Subsequent passes iterate monotonically — each step
	// only removes unconfirmed keys or relaxes a key's ThroughSeq upward to
	// max(cur[k], next[k]) (for example, when a rejected force had ThroughSeq=2
	// and a later valid retry had ThroughSeq=3) — until exact stability next == cur!
	cur := run(base, true)
	if len(cur.matchForceCutoffs) == 0 {
		return cur
	}
	forcedEvents := 0
	for _, e := range ordered {
		if e.Type == OwnershipForced {
			forcedEvents++
		}
	}
	maxPasses := len(cur.matchForceCutoffs) + forcedEvents + 2
	for i := 0; i < maxPasses; i++ {
		next := run(cur, false)
		if mapsEqualCutoffs(next.matchForceCutoffs, cur.matchForceCutoffs) {
			return next
		}
		// Monotonic relaxation: keep only keys present in both cur and next,
		// taking max(cur[k], next[k]) so cutoffs only ever loosen (never tighten
		// back to a rejected force's smaller ThroughSeq).
		relaxed := base.clone()
		relaxed.matchForceCutoffs = make(map[matchForceCutoffKey]uint64)
		for k, v := range next.matchForceCutoffs {
			if cv, ok := cur.matchForceCutoffs[k]; ok {
				if v > cv {
					relaxed.matchForceCutoffs[k] = v
				} else {
					relaxed.matchForceCutoffs[k] = cv
				}
			}
		}
		if mapsEqualCutoffs(relaxed.matchForceCutoffs, cur.matchForceCutoffs) {
			// Stability was not reached despite no further monotonic relaxation: fail closed.
			return base
		}
		cur = relaxed
		if len(cur.matchForceCutoffs) == 0 {
			return cur
		}
	}
	// Fail-closed: if stability could somehow not be verified, retain zero force cutoffs.
	return base
}

func mapsEqualCutoffs(a, b map[matchForceCutoffKey]uint64) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if bv, ok := b[k]; !ok || bv != v {
			return false
		}
	}
	return true
}

func newTournamentState(main DeviceID, cutoffs authorityCutoffs) TournamentState {
	return TournamentState{
		AcceptedEvents:   map[EventID]bool{},
		Authority:        TableAuthority{Main: main},
		Devices:          make(map[DeviceID]DeviceEnrollment),
		Invites:          make(map[EntityID]IssuedInvite),
		AdoptedSources:   make(map[string]EventID),
		PendingTransfers: make(map[EntityID]PendingTransfer),
		Announcements:    make(map[EntityID]Announcement),
		SpiritAwards:     make(map[EntityID]SpiritAward),
		cutoffs:          cutoffs.clone(),
		Clearances:       make(map[EntityID]EventID),
		Encounters:       make(map[EntityID]TeamEncounterDefinition),
		Representatives:  make(map[EntityID][]BoutParticipants),
		TeamBouts:        make(map[EntityID]EntityID),
		TeamForfeits:     make(map[EntityID]TeamBout),
		TeamRemainders:   make(map[EntityID]TeamRemainder),
		TeamCalls:        make(map[EntityID]bool),
		Schedule:         make(map[EntityID]ScheduledMatch),
		Lineups:          make(map[EntityID]TeamLineup),
		Pools:            make(map[EntityID]Pool),
		Courts:           make(map[EntityID]Court),
		Dojos:            make(map[EntityID]Dojo),
		Competitors:      make(map[EntityID]Competitor),
		Divisions:        make(map[EntityID]Division),
		Stages:           make(map[EntityID]Stage),
		Teams:            make(map[EntityID]Team),
		Matches:          make(map[EntityID]Match),
	}
}

func isAuthorityPrePassEvent(t EventType) bool {
	switch t {
	case TournamentCreated, DeviceEnrolled, DeviceInviteIssued, DeviceInviteClaimed,
		BackupMainDesignated, MainChanged, CourtDefined, CourtDeviceChanged:
		return true
	default:
		return false
	}
}

// discoverAuthorityCutoffs executes a deterministic 2-pass authority pre-pass
// over canonically ordered events. Pass 2 collects ONLY cutoffs emitted by
// transitions that actually succeeded under Pass 1's cutoffs, ensuring no
// invalidated intermediate transition can leave behind a stale cutoff.
func discoverAuthorityCutoffs(ordered []Event, main DeviceID, keys KeyRing) authorityCutoffs {
	run := func(initial authorityCutoffs) authorityCutoffs {
		s := newTournamentState(main, initial)
		emitted := authorityCutoffs{}
		s.emittedCutoffs = &emitted
		receipts := appliedRequests{}
		for _, e := range ordered {
			if !isAuthorityPrePassEvent(e.Type) {
				continue
			}
			scoped := s.Tournament.ProtocolVersion >= 2
			dup, err := receipts.duplicateScoped(e, scoped)
			if dup || err != nil {
				continue
			}
			if err := s.applyVerified(e, s.Authority.Main, fieldHistory{}, keys); err == nil {
				receipts.recordScoped(e, s.Tournament.ProtocolVersion >= 2)
			}
		}
		return emitted
	}
	pass1 := run(authorityCutoffs{})
	if len(pass1.mainCutoffs) == 0 && len(pass1.courtCutoffs) == 0 && len(pass1.deviceCutoffs) == 0 && len(pass1.roleCutoffs) == 0 && len(pass1.supersededAssignments) == 0 && len(pass1.matchForceCutoffs) == 0 {
		return pass1
	}
	return run(pass1)
}

func (s *TournamentState) apply(e Event, main DeviceID, edits fieldHistory) error {
	return s.applyVerified(e, main, edits, nil)
}

func (s *TournamentState) applyVerified(e Event, main DeviceID, edits fieldHistory, keys KeyRing) error {
	if s.Tournament.ID == "" && e.Type != TournamentCreated {
		return fmt.Errorf("tournament must be created first")
	}
	if e.Supersedes != nil && !isResultEvent(e.Type) && e.Type != ScorecardCorrected && e.Type != ResultAdopted {
		return fmt.Errorf("unsupported correction for %s", e.Type)
	}
	switch e.Type {
	case MainChanged, BackupMainDesignated:
		return s.Authority.changeChecked(s.Tournament.ID, e, keys, s)
	case DeviceEnrolled:
		return s.applyDeviceEnrolled(e, main)
	case DeviceInviteIssued:
		return s.applyInviteIssued(e, main)
	case DeviceInviteClaimed:
		return s.applyInviteClaimed(e)
	case ResultAdopted:
		return s.applyResultAdoption(e, main)
	case TeamForfeitsConfirmed:
		return s.confirmTeamForfeits(e)
	case MedicalClearanceRecorded:
		return s.clearInjury(e, main)
	case ClubCreated, ClubMemberDefined, ClubSessionLinked:
		return fmt.Errorf("%s belongs to a club log", e.Type)
	case TournamentSettingsChanged, CourtRenamed, WithdrawalRevised, PoolPlayoffRecorded, DrawDiscarded, TournamentCreated, DojoDefined, CourtDefined, CourtDeviceChanged, DivisionDefined, PoolDefined, StageDefined, TeamDefined, MatchDefined, DivisionRulesChanged, StageRulesChanged,
		ScheduledMatchDefined, ScheduleSlotChanged, TeamLineupDefined, LateArrivalPlaced, TeamEncounterDefined, TeamRepresentativesSelected, PoolsDrawn, BracketGenerated, FeedRuleDefined:
		if e.ID.Device != main {
			return fmt.Errorf("main table required for %s", e.Type)
		}
		if s.deviceRevoked(e.ID.Device, e.ID.Seq) || s.mainCutOff(e.ID.Device, e.ID.Seq) {
			reason := fmt.Sprintf("Main authority moved; %s exceeded handoff cutoff", e.Type)
			s.recordInbox(e, "", "", reason)
			return fmt.Errorf("%s", reason)
		}
		return s.structureWithKeys(e, keys)
	case CompetitorRegistered, CompetitorEdited, CompetitorWithdrawn, CheckIn, TeamEdited:
		if s.deviceRevoked(e.ID.Device, e.ID.Seq) {
			reason := "Revoked station attempted roster edit"
			s.recordInbox(e, "", "", reason)
			return fmt.Errorf("%s", reason)
		}
		if !s.canRegisterOrEditRoster(e, main) {
			if e.ID.Device == main && s.mainCutOff(e.ID.Device, e.ID.Seq) {
				reason := fmt.Sprintf("Main authority moved; %s exceeded handoff cutoff", e.Type)
				s.recordInbox(e, "", "", reason)
				return fmt.Errorf("%s", reason)
			}
			return fmt.Errorf("roster edit requires a court, helper, standby or main table")
		}
		return s.roster(e, edits, main)
	case ResultCorrected, ScorecardCorrected, MatchCalled, MatchStarted, PointAwarded, HansokuGiven, EnchoStarted, HanteiDecided, MatchEnded, Fusen, Kiken, ResultVoided, ParticipantCorrected, BoutStartCancelled, PaperVerified:
		return s.matchEvent(e, main)
	case OwnershipTransferRequested:
		return s.applyOwnershipTransferRequested(e, main)
	case OwnershipTransferAcked:
		return s.applyOwnershipTransferAcked(e, main)
	case OwnershipForced:
		return s.applyOwnershipForced(e, main)
	case AnnouncementPublished:
		return s.applyAnnouncementPublished(e, main)
	case SpiritAwardRecorded:
		return s.applySpiritAwardRecorded(e, main)
	case SeedingOverride, Substitution, NoShowCalled:
		return fmt.Errorf("%s has no projection in this version", e.Type)
	case Note:
		if s.deviceRevoked(e.ID.Device, e.ID.Seq) {
			return fmt.Errorf("revoked station cannot record notes")
		}
		if s.Tournament.ProtocolVersion >= 2 && (!s.isEnrolledActive(e.ID.Device) || s.deviceRole(e.ID.Device) == RoleDisplay) {
			return fmt.Errorf("note requires an active non-display enrolled station")
		}
		return nil // Notes remain in the signed history.
	default:
		return fmt.Errorf("unknown event type %q", e.Type)
	}
}

func (s *TournamentState) courtDevice(device DeviceID) bool {
	for _, court := range s.Courts {
		if court.DeviceID == device {
			return true
		}
	}
	return false
}

func (s *TournamentState) structure(e Event) error {
	return s.structureWithKeys(e, nil)
}

func (s *TournamentState) structureWithKeys(e Event, keys KeyRing) error {
	// Only structural events reach this helper.
	//exhaustive:ignore
	switch e.Type {
	case TournamentSettingsChanged:
		return s.applyTournamentSettings(e)
	case CourtRenamed:
		return s.applyCourtRename(e)
	case WithdrawalRevised:
		return s.applyWithdrawalRevision(e)
	case DrawDiscarded:
		return s.applyDrawDiscard(e)
	case PoolPlayoffRecorded:
		p, err := decode[PoolPlayoffPlacement](e)
		if err != nil {
			return err
		}
		return s.recordPoolPlacement(e, p)
	case ScheduledMatchDefined, ScheduleSlotChanged, TeamLineupDefined:
		return s.scheduleEvent(e)
	case LateArrivalPlaced:
		return s.placeLate(e)
	case TeamEncounterDefined, TeamRepresentativesSelected:
		return s.teamEncounterEvent(e)
	case PoolsDrawn, BracketGenerated, FeedRuleDefined:
		return s.drawEvent(e)
	case TournamentCreated:
		p, err := decode[Tournament](e)
		if err != nil {
			return err
		}
		if s.Tournament.ID != "" || !p.ID.Valid() || strings.TrimSpace(p.Name) == "" || (p.ClubID != "" && !p.ClubID.Valid()) {
			return fmt.Errorf("invalid or duplicate tournament")
		}
		if p.Date != "" {
			if _, err := time.Parse(time.DateOnly, p.Date); err != nil {
				return fmt.Errorf("invalid tournament date %q", p.Date)
			}
		}
		if err := p.Display.Validate(); err != nil {
			return err
		}
		if err := p.AttributionPolicy.Validate(); err != nil {
			return err
		}
		if err := ValidateSessionMode(p.Mode); err != nil {
			return err
		}
		if p.Timing != nil {
			if err := p.Timing.Validate(); err != nil {
				return err
			}
		}
		switch p.OfficialRecord {
		case "":
			p.OfficialRecord = PaperRecord
		case PaperRecord, ElectronicRecord:
		default:
			return fmt.Errorf("unknown official record %q", p.OfficialRecord)
		}
		p.Name = strings.TrimSpace(p.Name)
		s.Tournament = p
		s.Authority = TableAuthority{Main: e.ID.Device, Revision: e.ID, Tenure: e.ID}
		if s.Devices == nil {
			s.Devices = map[DeviceID]DeviceEnrollment{}
		}
		s.Devices[e.ID.Device] = DeviceEnrollment{
			DeviceID:  e.ID.Device,
			PublicKey: slices.Clone(keys[e.ID.Device]),
			Name:      "Head Table",
			Role:      RoleMain,
			Revision:  e.ID,
		}
	case DojoDefined:
		p, err := decode[Dojo](e)
		if err != nil {
			return err
		}
		if strings.TrimSpace(p.Name) == "" {
			return fmt.Errorf("missing dojo name")
		}
		return setNew(s.Dojos, p.ID, p)
	case CourtDeviceChanged:
		p, err := decode[CourtReassignment](e)
		if err != nil {
			return err
		}
		c, ok := s.Courts[p.CourtID]
		if !ok || p.Device == "" {
			return fmt.Errorf("unknown court, stale assignment or invalid replacement")
		}
		if s.Tournament.ProtocolVersion >= 2 {
			if !s.isEnrolledActive(p.Device) || s.deviceRole(p.Device) == RoleDisplay {
				return fmt.Errorf("replacement device must be an active non-display enrolled station")
			}
		} else if s.deviceRevoked(p.Device, 0) {
			return fmt.Errorf("cannot assign a court to a revoked station")
		}
		// During pre-pass, record Main's explicit reassignment intent ONLY if
		// the replacement is valid and either matches the current court owner
		// or targets an assignment that was preempted by a slow-clock invite claim.
		if s.emittedCutoffs != nil && p.ExpectedAssignment.Valid() && p.Device != p.Previous {
			preemptedByInvite := false
			for _, inv := range s.Invites {
				if inv.ClaimEvt == c.AssignmentEvent && inv.Invite.AssignCourtID == p.CourtID && inv.Invite.ExpectedAssignment == p.ExpectedAssignment {
					preemptedByInvite = true
					break
				}
			}
			if (p.Previous == c.DeviceID && p.ExpectedAssignment == c.AssignmentEvent) || preemptedByInvite {
				s.emittedCutoffs.markAssignmentSuperseded(p.CourtID, p.ExpectedAssignment)
			}
		}
		if p.Previous != c.DeviceID || p.Device == c.DeviceID {
			return fmt.Errorf("unknown court, stale assignment or invalid replacement")
		}
		if p.ExpectedAssignment.Valid() && c.AssignmentEvent.Valid() && p.ExpectedAssignment != c.AssignmentEvent {
			return fmt.Errorf("stale court assignment revision")
		}
		if s.Tournament.ProtocolVersion >= 2 && (!p.ExpectedAssignment.Valid() || p.ExpectedAssignment != c.AssignmentEvent) {
			return fmt.Errorf("Phase 3 court reassignment requires current expected_assignment")
		}
		s.cutoffs.setCourtCutoff(c.ID, c.AssignmentEvent, c.DeviceID, p.ThroughSeq, s.Tournament.ProtocolVersion >= 2)
		s.cutoffs.markAssignmentSuperseded(c.ID, c.AssignmentEvent)
		if s.emittedCutoffs != nil {
			s.emittedCutoffs.setCourtCutoff(c.ID, c.AssignmentEvent, c.DeviceID, p.ThroughSeq, s.Tournament.ProtocolVersion >= 2)
			s.emittedCutoffs.markAssignmentSuperseded(c.ID, c.AssignmentEvent)
		}
		c.DeviceID = p.Device
		c.AssignmentEvent = e.ID
		s.Courts[c.ID] = c
		if dev, ok := s.Devices[p.Device]; ok && !dev.Revoked && dev.Role == RoleSpare {
			dev.Role = RoleCourt
			dev.Revision = e.ID
			s.Devices[p.Device] = dev
		}
	case CourtDefined:
		p, err := decode[Court](e)
		if err != nil {
			return err
		}
		if p.DeviceID == "" || strings.TrimSpace(p.Name) == "" {
			return fmt.Errorf("court requires name and device")
		}
		if s.Tournament.ProtocolVersion >= 2 && (!s.isEnrolledActive(p.DeviceID) || s.deviceRole(p.DeviceID) == RoleDisplay) {
			return fmt.Errorf("court device must be an active non-display enrolled station")
		}
		p.AssignmentEvent = e.ID
		return setNew(s.Courts, p.ID, p)

	case DivisionDefined:
		p, err := decode[Division](e)
		if err != nil {
			return err
		}
		if strings.TrimSpace(p.Name) == "" || (p.CourtID != "" && s.Courts[p.CourtID].ID == "") {
			return fmt.Errorf("invalid division name or court")
		}
		if p.TeamFormat != "" && p.TeamFormat != PointMatch && p.TeamFormat != Kachinuki {
			return fmt.Errorf("unknown team format %q", p.TeamFormat)
		}
		if p.PlannedFormat != "" {
			switch p.PlannedFormat {
			case "round-robin", "opening-split", "single", "team":
			default:
				return fmt.Errorf("unknown planned format %q", p.PlannedFormat)
			}
		}
		if err := p.Rules.Validate(); err != nil {
			return err
		}
		if err := p.PoolRules.Validate(); err != nil {
			return err
		}
		if p.Order == 0 {
			p.Order = len(s.Divisions) + 1
		}
		return setNew(s.Divisions, p.ID, p)
	case StageDefined:
		p, err := decode[Stage](e)
		if err != nil {
			return err
		}
		if s.Divisions[p.DivisionID].ID == "" || strings.TrimSpace(p.Name) == "" || !s.validRoster(p.CompetitorIDs) {
			return fmt.Errorf("invalid stage division, name or roster")
		}
		if p.ConsolationOf != "" {
			main := s.Stages[p.ConsolationOf]
			if p.Kind != Elimination || main.Kind != Elimination || main.DivisionID != p.DivisionID || main.ConsolationOf != "" {
				return fmt.Errorf("consolation requires a main elimination stage in the same division")
			}
		}
		switch p.Kind {
		case RoundRobin, Elimination, FreeMatches, TeamActivity:
		default:
			return fmt.Errorf("invalid stage kind %q", p.Kind)
		}
		if err := p.Rules.Validate(); err != nil {
			return err
		}
		for round, rules := range p.RoundRules {
			if round <= 0 || rules.Validate() != nil {
				return fmt.Errorf("invalid round override")
			}
		}
		return setNew(s.Stages, p.ID, p)
	case PoolDefined:
		p, err := decode[Pool](e)
		if err != nil {
			return err
		}
		stage := s.Stages[p.StageID]
		if stage.Kind != RoundRobin || !s.validRoster(p.CompetitorIDs) || (p.CourtID != "" && s.Courts[p.CourtID].ID == "") {
			return fmt.Errorf("invalid pool stage, roster or court")
		}
		for _, id := range p.CompetitorIDs {
			if len(stage.CompetitorIDs) > 0 && !slices.Contains(stage.CompetitorIDs, id) {
				return fmt.Errorf("pool competitor outside stage roster")
			}
			for _, other := range s.Pools {
				if other.StageID == stage.ID && slices.Contains(other.CompetitorIDs, id) {
					return fmt.Errorf("competitor already assigned to a pool in this stage")
				}
			}
		}
		return setNew(s.Pools, p.ID, p)
	case TeamDefined:
		p, err := decode[Team](e)
		if err != nil {
			return err
		}
		if strings.TrimSpace(p.Name) == "" || !s.validRoster(p.CompetitorIDs) {
			return fmt.Errorf("invalid team name or roster")
		}
		return setNew(s.Teams, p.ID, p)
	case MatchDefined:
		p, err := decode[MatchDefinition](e)
		if err != nil {
			return err
		}
		if s.matchIDUsed(p.ID) {
			return fmt.Errorf("match %s already scheduled", p.ID)
		}
		stage := s.Stages[p.StageID]
		if stage.ID == "" || p.Round < 0 || p.RedID == p.WhiteID || s.Competitors[p.RedID].ID == "" || s.Competitors[p.WhiteID].ID == "" {
			return fmt.Errorf("invalid match stage, round or participants")
		}
		if stage.Kind == RoundRobin {
			pool := s.Pools[p.PoolID]
			if pool.StageID != stage.ID || !slices.Contains(pool.CompetitorIDs, p.RedID) || !slices.Contains(pool.CompetitorIDs, p.WhiteID) {
				return fmt.Errorf("match participants outside pool roster or unknown pool")
			}
			if p.CourtID == "" {
				p.CourtID = pool.CourtID
			}
		} else if p.PoolID != "" {
			return fmt.Errorf("pool match needs round robin stage")
		}
		if len(stage.CompetitorIDs) > 0 {
			if !slices.Contains(stage.CompetitorIDs, p.RedID) || !slices.Contains(stage.CompetitorIDs, p.WhiteID) {
				return fmt.Errorf("match participants outside stage roster")
			}
		}
		if p.CourtID == "" {
			p.CourtID = s.Divisions[stage.DivisionID].CourtID
		}
		if s.Courts[p.CourtID].ID == "" {
			return fmt.Errorf("match needs an owning court")
		}
		if !p.ID.Valid() {
			return fmt.Errorf("invalid entity ID %q", p.ID)
		}
		s.setMatch(Match{ID: p.ID, PoolID: p.PoolID, StageID: p.StageID, CourtID: p.CourtID, MatchCode: p.MatchCode, RedID: p.RedID, WhiteID: p.WhiteID, Round: p.Round})
		return nil
	case DivisionRulesChanged:
		p, err := decode[DivisionRuleChange](e)
		if err != nil {
			return err
		}
		d, ok := s.Divisions[p.DivisionID]
		if !ok {
			return fmt.Errorf("unknown division")
		}
		if p.Rules != nil {
			if err := p.Rules.Validate(); err != nil {
				return err
			}
			d.Rules = *p.Rules
		}
		if p.PoolRules != nil {
			if err := p.PoolRules.Validate(); err != nil {
				return err
			}
			d.PoolRules = *p.PoolRules
		}
		if p.TeamFormat != nil {
			if *p.TeamFormat != "" && *p.TeamFormat != PointMatch && *p.TeamFormat != Kachinuki {
				return fmt.Errorf("unknown team format %q", *p.TeamFormat)
			}
			d.TeamFormat = *p.TeamFormat
		}
		if p.Consolation != nil {
			d.Consolation = *p.Consolation
		}
		if p.PlannedFormat != nil {
			switch *p.PlannedFormat {
			case "round-robin", "opening-split", "single", "team":
			default:
				return fmt.Errorf("unknown planned format %q", *p.PlannedFormat)
			}
			for _, stage := range s.Stages {
				if stage.DivisionID == d.ID && stage.Kind != FreeMatches {
					return fmt.Errorf("this division already has a draw")
				}
			}
			d.PlannedFormat = *p.PlannedFormat
		}
		s.Divisions[d.ID] = d
		s.refreshSchedule(e.ID)
	case StageRulesChanged:
		p, err := decode[StageRuleChange](e)
		if err != nil {
			return err
		}
		stage, ok := s.Stages[p.StageID]
		if !ok || p.Round < 0 {
			return fmt.Errorf("invalid stage or round")
		}
		if err := p.Rules.Validate(); err != nil {
			return err
		}
		if p.Round == 0 {
			stage.Rules = p.Rules
		} else {
			if stage.RoundRules == nil {
				stage.RoundRules = map[int]RuleOverride{}
			}
			stage.RoundRules[p.Round] = p.Rules
		}
		s.Stages[stage.ID] = stage
	default:
		return fmt.Errorf("unsupported structural event %s", e.Type)
	}
	return nil
}

func (s *TournamentState) validRoster(ids []EntityID) bool {
	seen := make(map[EntityID]bool, len(ids))
	for _, id := range ids {
		if seen[id] || s.Competitors[id].ID == "" {
			return false
		}
		seen[id] = true
	}
	return true
}

func (s *TournamentState) applyDrawDiscard(e Event) error {
	p, err := decode[DrawDiscard](e)
	if err != nil {
		return err
	}
	if s.Divisions[p.DivisionID].ID == "" {
		return fmt.Errorf("unknown division")
	}
	stageIDs := map[EntityID]bool{}
	for id, st := range s.Stages {
		if st.DivisionID == p.DivisionID && st.Kind != FreeMatches {
			stageIDs[id] = true
		}
	}
	if len(stageIDs) == 0 {
		return fmt.Errorf("division has no draw to discard")
	}
	for _, m := range s.Matches {
		if stageIDs[m.StageID] && (m.Started || m.Result != nil || len(m.Scorecard) > 0) {
			return fmt.Errorf("cannot discard a draw after a bout has started")
		}
	}
	for id, m := range s.Matches {
		if stageIDs[m.StageID] {
			s.deleteMatch(id)
			delete(s.OmittedMatches, id)
		}
	}
	for id, sm := range s.Schedule {
		if stageIDs[sm.StageID] {
			delete(s.Schedule, id)
			delete(s.OmittedMatches, id)
		}
	}
	for id, pool := range s.Pools {
		if stageIDs[pool.StageID] {
			delete(s.Pools, id)
			delete(s.PoolExclusions, id)
		}
	}
	for id := range stageIDs {
		delete(s.Stages, id)
	}
	var kept []LatePlacement
	for _, lp := range s.LatePlacements {
		if !stageIDs[lp.StageID] {
			kept = append(kept, lp)
		}
	}
	s.LatePlacements = kept
	s.refreshSchedule(e.ID)
	return nil
}
