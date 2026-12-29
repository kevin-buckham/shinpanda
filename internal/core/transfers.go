package core

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// OwnershipTransferRequest is the payload of OwnershipTransferRequested.
// Any active non-display, non-spare enrolled station (or Main) may request
// moving pending bouts from FromCourtID to ToCourtID (D35).
type OwnershipTransferRequest struct {
	TransferID          EntityID             `json:"transfer_id"`
	MatchIDs            []EntityID           `json:"match_ids"`
	FromCourtID         EntityID             `json:"from_court_id"`
	ToCourtID           EntityID             `json:"to_court_id"`
	ExpectedGenerations map[EntityID]EventID `json:"expected_generations,omitempty"`
	Note                string               `json:"note,omitempty"`
	InstructedBy        string               `json:"instructed_by,omitempty"`
}

// OwnershipTransferAck is the payload of OwnershipTransferAcked, authored by
// the currently authorized owner of FromCourtID in response to a specific
// OwnershipTransferRequested event.
type OwnershipTransferAck struct {
	TransferID       EntityID            `json:"transfer_id"`
	RequestEvent     EventID             `json:"request_event"`
	FromCourtID      EntityID            `json:"from_court_id"`
	ToCourtID        EntityID            `json:"to_court_id"`
	AcceptedMatchIDs []EntityID          `json:"accepted_match_ids,omitempty"`
	DeclinedMatchIDs map[EntityID]string `json:"declined_match_ids,omitempty"`
	Assignment       EventID             `json:"assignment,omitzero"`
}

// OwnershipForce is the payload of OwnershipForced, authored exclusively by
// active Main to move pending or interrupted bouts off an offline/busy court.
// SourceDevice + ThroughSeq establish a deterministic generation-scoped cutoff
// so unseen offline results with earlier HLCs cannot silently beat the force.
type OwnershipForce struct {
	TransferID          EntityID             `json:"transfer_id,omitempty"`
	MatchIDs            []EntityID           `json:"match_ids"`
	FromCourtID         EntityID             `json:"from_court_id"`
	ToCourtID           EntityID             `json:"to_court_id"`
	ExpectedGenerations map[EntityID]EventID `json:"expected_generations,omitempty"`
	SourceDevice        DeviceID             `json:"source_device,omitempty"`
	ThroughSeq          uint64               `json:"through_seq,omitempty"`
	Note                string               `json:"note,omitempty"`
	InstructedBy        string               `json:"instructed_by,omitempty"`
}

// PendingTransfer tracks the deterministic lifecycle of one court transfer request.
type PendingTransfer struct {
	TransferID          EntityID             `json:"transfer_id"`
	RequestEvent        EventID              `json:"request_event"`
	RequestHLC          HLC                  `json:"request_hlc"`
	RequestedBy         DeviceID             `json:"requested_by"`
	Operator            string               `json:"operator,omitempty"`
	FromCourtID         EntityID             `json:"from_court_id"`
	ToCourtID           EntityID             `json:"to_court_id"`
	MatchIDs            []EntityID           `json:"match_ids"`
	ExpectedGenerations map[EntityID]EventID `json:"expected_generations,omitempty"`
	Note                string               `json:"note,omitempty"`
	InstructedBy        string               `json:"instructed_by,omitempty"`
	MatchStatuses       map[EntityID]string  `json:"match_statuses"`
	DeclineReasons      map[EntityID]string  `json:"decline_reasons,omitempty"`
	Closed              bool                 `json:"closed"`
	ResolutionEvent     EventID              `json:"resolution_event,omitzero"`
	ResolutionHLC       HLC                  `json:"resolution_hlc,omitzero"`
	ResolutionKind      string               `json:"resolution_kind,omitempty"`
}

// CourtMoveNotice records one completed match move between courts for desk
// notifications and calm public TV callouts (public projections strip Operator).
type CourtMoveNotice struct {
	EventID     EventID  `json:"event_id"`
	HLC         HLC      `json:"hlc"`
	MatchID     EntityID `json:"match_id"`
	MatchCode   string   `json:"match_code,omitempty"`
	FromCourtID EntityID `json:"from_court_id"`
	ToCourtID   EntityID `json:"to_court_id"`
	Operator    string   `json:"operator,omitempty"`
	Forced      bool     `json:"forced,omitempty"`
	Interrupted bool     `json:"interrupted,omitempty"`
}

// AnnouncementPayload is the signed payload of AnnouncementPublished (Main-only).
type AnnouncementPayload struct {
	ID            EntityID `json:"id"`
	Text          string   `json:"text"`
	TargetCourtID EntityID `json:"target_court_id,omitempty"`
	Active        bool     `json:"active"`
}

// Announcement is a derived hall-wide or court-targeted public display banner.
type Announcement struct {
	ID            EntityID `json:"id"`
	Text          string   `json:"text"`
	TargetCourtID EntityID `json:"target_court_id,omitempty"`
	Active        bool     `json:"active"`
	UpdatedAt     HLC      `json:"updated_at"`
	EventID       EventID  `json:"event_id"`
}

// SpiritAwardPayload is the signed payload of SpiritAwardRecorded (Main-only).
// An empty CompetitorID clears the division's Spirit award.
type SpiritAwardPayload struct {
	DivisionID   EntityID `json:"division_id"`
	CompetitorID EntityID `json:"competitor_id,omitempty"`
	SelectedBy   string   `json:"selected_by,omitempty"`
	Note         string   `json:"note,omitempty"`
}

// SpiritAward records an optional division Spirit (Kantosho) award independently
// of match results. Public projections expose only DivisionID and CompetitorID.
type SpiritAward struct {
	DivisionID   EntityID `json:"division_id"`
	CompetitorID EntityID `json:"competitor_id"`
	SelectedBy   string   `json:"selected_by,omitempty"`
	Note         string   `json:"note,omitempty"`
	Operator     string   `json:"operator,omitempty"`
	EventID      EventID  `json:"event_id"`
}

func (s *TournamentState) matchForceCutOff(matchID EntityID, gen EventID, dev DeviceID, seq uint64) bool {
	if cutoff, ok := s.cutoffs.matchForceCutoffs[matchForceCutoffKey{matchID: matchID, ownerGeneration: gen, device: dev}]; ok && seq > cutoff {
		return true
	}
	return false
}

func (s *TournamentState) matchOwnershipInfo(matchID EntityID) (courtID EntityID, gen EventID, code string, called, started, completed, exists bool) {
	if s.OmittedMatches[matchID] {
		return "", EventID{}, "", false, false, false, false
	}
	if m, ok := s.Matches[matchID]; ok {
		return m.CourtID, m.OwnerGeneration, m.MatchCode, m.Called, m.Started, m.Result != nil, true
	}
	if sm, ok := s.Schedule[matchID]; ok {
		return sm.CourtID, sm.OwnerGeneration, sm.MatchCode, sm.Called, false, false, true
	}
	return "", EventID{}, "", false, false, false, false
}

func (s *TournamentState) canRequestTransfer(e Event, main DeviceID) bool {
	if s.deviceRevoked(e.ID.Device, e.ID.Seq) {
		return false
	}
	if e.ID.Device == main {
		return !s.mainCutOff(e.ID.Device, e.ID.Seq)
	}
	if s.Tournament.ProtocolVersion >= 2 {
		if !s.isEnrolledActive(e.ID.Device) {
			return false
		}
		role := s.deviceRole(e.ID.Device)
		if role == RoleDisplay || role == RoleSpare {
			return false
		}
		if s.roleCutOff(e.ID.Device, role, e.ID.Seq) {
			return false
		}
		return true
	}
	return s.courtDevice(e.ID.Device)
}

func (s *TournamentState) applyOwnershipTransferRequested(e Event, main DeviceID) error {
	if s.deviceRevoked(e.ID.Device, e.ID.Seq) {
		reason := "Revoked station attempted court transfer request"
		s.recordInbox(e, "", "", reason)
		return fmt.Errorf("%s", reason)
	}
	if !s.canRequestTransfer(e, main) {
		if e.ID.Device == main && s.mainCutOff(e.ID.Device, e.ID.Seq) {
			reason := "Main authority moved; transfer request exceeded handoff cutoff"
			s.recordInbox(e, "", "", reason)
			return fmt.Errorf("%s", reason)
		}
		return fmt.Errorf("transfer request requires an active court, helper, standby or main station")
	}
	p, err := decode[OwnershipTransferRequest](e)
	if err != nil {
		return err
	}
	if !p.TransferID.Valid() {
		return fmt.Errorf("transfer request requires a valid transfer ID")
	}
	if _, exists := s.PendingTransfers[p.TransferID]; exists {
		return fmt.Errorf("transfer ID %s already exists", p.TransferID)
	}
	if !p.FromCourtID.Valid() || !p.ToCourtID.Valid() || p.FromCourtID == p.ToCourtID {
		return fmt.Errorf("transfer request requires two distinct valid courts")
	}
	if s.Courts[p.FromCourtID].ID == "" || s.Courts[p.ToCourtID].ID == "" {
		return fmt.Errorf("transfer request references an unknown court")
	}
	if len(p.MatchIDs) == 0 {
		return fmt.Errorf("transfer request requires at least one match")
	}
	seen := make(map[EntityID]bool, len(p.MatchIDs))
	statuses := make(map[EntityID]string, len(p.MatchIDs))
	expGens := make(map[EntityID]EventID, len(p.MatchIDs))
	for _, mid := range p.MatchIDs {
		if !mid.Valid() || seen[mid] {
			return fmt.Errorf("transfer request contains invalid or duplicate match ID %q", mid)
		}
		seen[mid] = true
		_, _, _, _, _, _, exists := s.matchOwnershipInfo(mid)
		if !exists {
			return fmt.Errorf("transfer request references unknown match %q", mid)
		}
		statuses[mid] = "pending"
		if p.ExpectedGenerations != nil {
			expGens[mid] = p.ExpectedGenerations[mid]
		}
	}
	if s.PendingTransfers == nil {
		s.PendingTransfers = make(map[EntityID]PendingTransfer)
	}
	s.PendingTransfers[p.TransferID] = PendingTransfer{
		TransferID:          p.TransferID,
		RequestEvent:        e.ID,
		RequestHLC:          e.HLC,
		RequestedBy:         e.ID.Device,
		Operator:            strings.TrimSpace(e.Operator),
		FromCourtID:         p.FromCourtID,
		ToCourtID:           p.ToCourtID,
		MatchIDs:            slices.Clone(p.MatchIDs),
		ExpectedGenerations: expGens,
		Note:                strings.TrimSpace(p.Note),
		InstructedBy:        strings.TrimSpace(p.InstructedBy),
		MatchStatuses:       statuses,
		DeclineReasons:      make(map[EntityID]string),
	}
	return nil
}

func (s *TournamentState) applyOwnershipTransferAcked(e Event, main DeviceID) error {
	if s.deviceRevoked(e.ID.Device, e.ID.Seq) {
		reason := "Revoked station attempted transfer acknowledgement"
		s.recordInbox(e, "", "", reason)
		return fmt.Errorf("%s", reason)
	}
	p, err := decode[OwnershipTransferAck](e)
	if err != nil {
		return err
	}
	tr, ok := s.PendingTransfers[p.TransferID]
	if !ok {
		return fmt.Errorf("unknown transfer request %q", p.TransferID)
	}
	if tr.Closed {
		return fmt.Errorf("transfer %s is already closed", p.TransferID)
	}
	if p.RequestEvent != tr.RequestEvent || p.FromCourtID != tr.FromCourtID || p.ToCourtID != tr.ToCourtID {
		return fmt.Errorf("transfer ack does not match pending request %s", p.TransferID)
	}

	court := s.Courts[tr.FromCourtID]
	isActiveMain := e.ID.Device == main && !s.mainCutOff(e.ID.Device, e.ID.Seq)
	isSourceOwner := court.DeviceID == e.ID.Device
	if !isSourceOwner {
		reason := "Transfer acknowledgement from non-owning device"
		s.recordInbox(e, "", tr.FromCourtID, reason)
		return fmt.Errorf("%s", reason)
	}
	if !isActiveMain {
		assignCheck := p.Assignment
		if !assignCheck.Valid() {
			assignCheck = court.AssignmentEvent
		}
		if cutoff, ok := s.cutoffs.courtCutoffs[courtCutoffKey{courtID: tr.FromCourtID, assignment: assignCheck, device: e.ID.Device}]; ok && e.ID.Seq > cutoff {
			reason := "Court assignment changed; transfer ack exceeded handoff cutoff"
			s.recordInbox(e, "", tr.FromCourtID, reason)
			return fmt.Errorf("%s", reason)
		}
		if s.Tournament.ProtocolVersion >= 2 {
			role := s.deviceRole(e.ID.Device)
			if !s.isEnrolledActive(e.ID.Device) || role == RoleDisplay || role == RoleSpare || s.roleCutOff(e.ID.Device, role, e.ID.Seq) {
				reason := "Unenrolled, downgraded, display or spare station cannot acknowledge transfers"
				s.recordInbox(e, "", tr.FromCourtID, reason)
				return fmt.Errorf("%s", reason)
			}
			if !p.Assignment.Valid() || p.Assignment != court.AssignmentEvent {
				reason := "Stale court assignment on transfer acknowledgement"
				s.recordInbox(e, "", tr.FromCourtID, reason)
				return fmt.Errorf("%s", reason)
			}
		}
	}

	// Enforce exact, disjoint membership covering every match in the pending transfer.
	reqSet := make(map[EntityID]bool, len(tr.MatchIDs))
	for _, mid := range tr.MatchIDs {
		reqSet[mid] = true
	}
	seen := make(map[EntityID]bool, len(tr.MatchIDs))
	for _, mid := range p.AcceptedMatchIDs {
		if !reqSet[mid] || seen[mid] {
			return fmt.Errorf("transfer ack accepted invalid or duplicate match %q", mid)
		}
		seen[mid] = true
	}
	for mid := range p.DeclinedMatchIDs {
		if !reqSet[mid] || seen[mid] {
			return fmt.Errorf("transfer ack declined invalid or duplicate match %q", mid)
		}
		seen[mid] = true
	}
	if len(seen) != len(reqSet) {
		return fmt.Errorf("transfer ack must account for every requested match")
	}

	// Fail-closed before mutating any match or closing the transfer: if ANY match
	// in this transfer (accepted OR declined) is superseded by a force cutoff on
	// this device, reject the delayed acknowledgement so the linked OwnershipForced
	// closes the transfer cleanly!
	for _, mid := range tr.MatchIDs {
		expGen := tr.ExpectedGenerations[mid]
		if s.matchForceCutOff(mid, expGen, e.ID.Device, e.ID.Seq) {
			reason := "Transfer acknowledgement superseded by forced move"
			s.recordInbox(e, mid, tr.FromCourtID, reason)
			return fmt.Errorf("%s", reason)
		}
	}

	statuses := maps.Clone(tr.MatchStatuses)
	if statuses == nil {
		statuses = make(map[EntityID]string, len(tr.MatchIDs))
	}
	reasons := maps.Clone(tr.DeclineReasons)
	if reasons == nil {
		reasons = make(map[EntityID]string)
	}

	for _, mid := range p.AcceptedMatchIDs {
		curCourt, curGen, code, called, started, completed, exists := s.matchOwnershipInfo(mid)
		expGen := tr.ExpectedGenerations[mid]
		switch {
		case !exists:
			statuses[mid] = "declined"
			reasons[mid] = "missing_match"
		case curCourt != tr.FromCourtID:
			statuses[mid] = "declined"
			reasons[mid] = "court_changed"
		case curGen != expGen:
			statuses[mid] = "declined"
			reasons[mid] = "generation_mismatch"
		case completed:
			statuses[mid] = "declined"
			reasons[mid] = "already_completed"
		case started:
			statuses[mid] = "declined"
			reasons[mid] = "already_started"
		case called:
			statuses[mid] = "declined"
			reasons[mid] = "already_called"
		default:
			if sm, ok := s.Schedule[mid]; ok {
				sm.CourtID = tr.ToCourtID
				sm.OwnerGeneration = e.ID
				s.Schedule[mid] = sm
			}
			if m, ok := s.Matches[mid]; ok {
				m.CourtID = tr.ToCourtID
				m.OwnerGeneration = e.ID
				s.setMatch(m)
			}
			statuses[mid] = "accepted"
			delete(reasons, mid)
			s.MoveNotices = append(s.MoveNotices, CourtMoveNotice{
				EventID:     e.ID,
				HLC:         e.HLC,
				MatchID:     mid,
				MatchCode:   code,
				FromCourtID: tr.FromCourtID,
				ToCourtID:   tr.ToCourtID,
				Operator:    tr.Operator,
				Forced:      false,
			})
		}
	}
	for _, mid := range slices.Sorted(maps.Keys(p.DeclinedMatchIDs)) {
		statuses[mid] = "declined"
		reason := strings.TrimSpace(p.DeclinedMatchIDs[mid])
		if reason == "" {
			reason = "declined"
		}
		reasons[mid] = reason
	}

	tr.MatchStatuses = statuses
	tr.DeclineReasons = reasons
	tr.Closed = true
	tr.ResolutionEvent = e.ID
	tr.ResolutionHLC = e.HLC
	tr.ResolutionKind = "acked"
	s.PendingTransfers[p.TransferID] = tr
	return nil
}

func (s *TournamentState) applyOwnershipForced(e Event, main DeviceID) error {
	if e.ID.Device != main {
		reason := "Only active Main may force a court transfer"
		s.recordInbox(e, "", "", reason)
		return fmt.Errorf("%s", reason)
	}
	if s.deviceRevoked(e.ID.Device, e.ID.Seq) || s.mainCutOff(e.ID.Device, e.ID.Seq) {
		reason := "Main authority moved; forced transfer exceeded handoff cutoff"
		s.recordInbox(e, "", "", reason)
		return fmt.Errorf("%s", reason)
	}
	p, err := decode[OwnershipForce](e)
	if err != nil {
		return err
	}
	if !p.FromCourtID.Valid() || !p.ToCourtID.Valid() || p.FromCourtID == p.ToCourtID {
		return fmt.Errorf("forced transfer requires two distinct valid courts")
	}
	if s.Courts[p.FromCourtID].ID == "" || s.Courts[p.ToCourtID].ID == "" {
		return fmt.Errorf("forced transfer references an unknown court")
	}
	if len(p.MatchIDs) == 0 {
		return fmt.Errorf("forced transfer requires at least one match")
	}
	seen := make(map[EntityID]bool, len(p.MatchIDs))
	for _, mid := range p.MatchIDs {
		if !mid.Valid() || seen[mid] {
			return fmt.Errorf("forced transfer contains invalid or duplicate match ID %q", mid)
		}
		seen[mid] = true
	}

	if p.TransferID != "" && !p.TransferID.Valid() {
		return fmt.Errorf("forced transfer has malformed transfer ID %q", p.TransferID)
	}

	// During Pass 1 candidate discovery, an unseen earlier-HLC event from SourceDevice
	// (Seq > ThroughSeq) may have mutated the match or closed the transfer before this
	// OwnershipForced replayed. Propose candidate cutoffs here; Pass 2 will replay
	// with these cutoffs active and retain ONLY cutoffs from forces that pass full validation!
	if s.discoverForceCands && s.emittedCutoffs != nil {
		if p.TransferID != "" {
			tr, ok := s.PendingTransfers[p.TransferID]
			if !ok || tr.FromCourtID != p.FromCourtID || tr.ToCourtID != p.ToCourtID {
				return fmt.Errorf("forced transfer references unknown or mismatched transfer %s", p.TransferID)
			}
		}
		if p.SourceDevice != "" && p.SourceDevice == s.Courts[p.FromCourtID].DeviceID {
			for _, mid := range p.MatchIDs {
				var expGen EventID
				if p.ExpectedGenerations != nil {
					expGen = p.ExpectedGenerations[mid]
				}
				s.emittedCutoffs.setMatchForceCutoff(mid, expGen, p.SourceDevice, p.ThroughSeq)
			}
		}
		return nil
	}

	var linkedTransfer *PendingTransfer
	if p.TransferID != "" {
		tr, ok := s.PendingTransfers[p.TransferID]
		if !ok || tr.Closed {
			return fmt.Errorf("forced transfer references unknown or already-closed transfer %s", p.TransferID)
		}
		if tr.FromCourtID != p.FromCourtID || tr.ToCourtID != p.ToCourtID {
			return fmt.Errorf("forced transfer courts do not match transfer %s", p.TransferID)
		}
		reqSet := make(map[EntityID]bool, len(tr.MatchIDs))
		for _, mid := range tr.MatchIDs {
			reqSet[mid] = true
		}
		for _, mid := range p.MatchIDs {
			if !reqSet[mid] {
				return fmt.Errorf("forced transfer match %s is not part of transfer %s", mid, p.TransferID)
			}
			var gotGen EventID
			if p.ExpectedGenerations != nil {
				gotGen = p.ExpectedGenerations[mid]
			}
			if gotGen != tr.ExpectedGenerations[mid] {
				return fmt.Errorf("forced transfer expected generation for %s differs from transfer %s", mid, p.TransferID)
			}
		}
		cp := tr
		cp.MatchStatuses = maps.Clone(tr.MatchStatuses)
		cp.DeclineReasons = maps.Clone(tr.DeclineReasons)
		if cp.MatchStatuses == nil {
			cp.MatchStatuses = make(map[EntityID]string)
		}
		if cp.DeclineReasons == nil {
			cp.DeclineReasons = make(map[EntityID]string)
		}
		linkedTransfer = &cp
	}

	// Pre-validate that no forced live takeover collides with an already active bout on ToCourtID.
	destHasActive := false
	for _, existing := range s.Matches {
		if !s.OmittedMatches[existing.ID] && existing.CourtID == p.ToCourtID && existing.Started && existing.Result == nil {
			destHasActive = true
			break
		}
	}
	liveTakeovers := 0
	for _, mid := range p.MatchIDs {
		curCourt, curGen, _, _, started, completed, exists := s.matchOwnershipInfo(mid)
		var expGen EventID
		if p.ExpectedGenerations != nil {
			expGen = p.ExpectedGenerations[mid]
		}
		if exists && curCourt == p.FromCourtID && curGen == expGen && !completed && started {
			liveTakeovers++
			if destHasActive || liveTakeovers > 1 {
				return fmt.Errorf("destination court %s already has a live bout underway — finish or cancel it before taking over another live bout", p.ToCourtID)
			}
		}
	}

	movedCount := 0
	var movedMatches []struct {
		id     EntityID
		expGen EventID
	}
	for _, mid := range p.MatchIDs {
		curCourt, curGen, code, _, started, completed, exists := s.matchOwnershipInfo(mid)
		var expGen EventID
		if p.ExpectedGenerations != nil {
			expGen = p.ExpectedGenerations[mid]
		}
		if !exists || curCourt != p.FromCourtID || curGen != expGen || completed {
			if linkedTransfer != nil {
				linkedTransfer.MatchStatuses[mid] = "declined"
				if completed {
					linkedTransfer.DeclineReasons[mid] = "already_completed"
				} else if curCourt != p.FromCourtID {
					linkedTransfer.DeclineReasons[mid] = "court_changed"
				} else if curGen != expGen {
					linkedTransfer.DeclineReasons[mid] = "generation_mismatch"
				} else {
					linkedTransfer.DeclineReasons[mid] = "missing_match"
				}
			}
			continue
		}
		if sm, ok := s.Schedule[mid]; ok {
			sm.CourtID = p.ToCourtID
			sm.OwnerGeneration = e.ID
			s.Schedule[mid] = sm
		}
		if m, ok := s.Matches[mid]; ok {
			m.CourtID = p.ToCourtID
			m.OwnerGeneration = e.ID
			if m.Started && m.Result == nil {
				// Preserve full live scorecard & history; flag destination court to reconcile before resuming.
				m.InterruptedTakeover = true
				m.InterruptedFromCourt = p.FromCourtID
				s.Diagnostics = append(s.Diagnostics, Diagnostic{
					EventID: e.ID,
					Message: fmt.Sprintf("Forced move transferred live bout %s with scorecard intact; destination court must review before resuming.", mid),
				})
			}
			s.setMatch(m)
		}
		movedCount++
		movedMatches = append(movedMatches, struct {
			id     EntityID
			expGen EventID
		}{id: mid, expGen: expGen})
		if linkedTransfer != nil {
			linkedTransfer.MatchStatuses[mid] = "forced"
			delete(linkedTransfer.DeclineReasons, mid)
		}
		s.MoveNotices = append(s.MoveNotices, CourtMoveNotice{
			EventID:     e.ID,
			HLC:         e.HLC,
			MatchID:     mid,
			MatchCode:   code,
			FromCourtID: p.FromCourtID,
			ToCourtID:   p.ToCourtID,
			Operator:    strings.TrimSpace(e.Operator),
			Forced:      true,
			Interrupted: started,
		})
	}
	if movedCount == 0 && linkedTransfer == nil {
		return fmt.Errorf("no eligible uncompleted matches could be moved by forced transfer")
	}
	if linkedTransfer != nil {
		linkedTransfer.Closed = true
		linkedTransfer.ResolutionEvent = e.ID
		linkedTransfer.ResolutionHLC = e.HLC
		linkedTransfer.ResolutionKind = "forced"
		s.PendingTransfers[p.TransferID] = *linkedTransfer
	}
	// Only install generation-scoped force cutoffs AFTER full validation succeeds
	// and strictly for matches that actually moved (zero cutoffs when closing a dead transfer)!
	if len(movedMatches) > 0 && p.SourceDevice != "" && p.SourceDevice == s.Courts[p.FromCourtID].DeviceID {
		for _, mm := range movedMatches {
			if s.emittedCutoffs != nil {
				s.emittedCutoffs.setMatchForceCutoff(mm.id, mm.expGen, p.SourceDevice, p.ThroughSeq)
			}
			s.cutoffs.setMatchForceCutoff(mm.id, mm.expGen, p.SourceDevice, p.ThroughSeq)
		}
	}
	return nil
}

func (s *TournamentState) applyAnnouncementPublished(e Event, main DeviceID) error {
	if e.ID.Device != main {
		return fmt.Errorf("main table required for %s", e.Type)
	}
	if s.deviceRevoked(e.ID.Device, e.ID.Seq) || s.mainCutOff(e.ID.Device, e.ID.Seq) {
		reason := "Main authority moved; announcement exceeded handoff cutoff"
		s.recordInbox(e, "", "", reason)
		return fmt.Errorf("%s", reason)
	}
	p, err := decode[AnnouncementPayload](e)
	if err != nil {
		return err
	}
	if !p.ID.Valid() {
		return fmt.Errorf("announcement requires a valid ID")
	}
	if p.TargetCourtID != "" && s.Courts[p.TargetCourtID].ID == "" {
		return fmt.Errorf("announcement references an unknown court")
	}
	text := strings.TrimSpace(p.Text)
	if p.Active {
		if text == "" {
			return fmt.Errorf("active announcement requires message text")
		}
		if len([]rune(text)) > 240 {
			return fmt.Errorf("announcement text exceeds 240 characters")
		}
	}
	if s.Announcements == nil {
		s.Announcements = make(map[EntityID]Announcement)
	}
	s.Announcements[p.ID] = Announcement{
		ID:            p.ID,
		Text:          text,
		TargetCourtID: p.TargetCourtID,
		Active:        p.Active,
		UpdatedAt:     e.HLC,
		EventID:       e.ID,
	}
	return nil
}

func (s *TournamentState) applySpiritAwardRecorded(e Event, main DeviceID) error {
	if e.ID.Device != main {
		return fmt.Errorf("main table required for %s", e.Type)
	}
	if s.deviceRevoked(e.ID.Device, e.ID.Seq) || s.mainCutOff(e.ID.Device, e.ID.Seq) {
		reason := "Main authority moved; spirit award exceeded handoff cutoff"
		s.recordInbox(e, "", "", reason)
		return fmt.Errorf("%s", reason)
	}
	p, err := decode[SpiritAwardPayload](e)
	if err != nil {
		return err
	}
	if !p.DivisionID.Valid() || s.Divisions[p.DivisionID].ID == "" {
		return fmt.Errorf("spirit award requires a known division")
	}
	if s.SpiritAwards == nil {
		s.SpiritAwards = make(map[EntityID]SpiritAward)
	}
	if p.CompetitorID == "" {
		delete(s.SpiritAwards, p.DivisionID)
		return nil
	}
	if !p.CompetitorID.Valid() || s.Competitors[p.CompetitorID].ID == "" {
		return fmt.Errorf("spirit award requires a registered competitor")
	}
	s.SpiritAwards[p.DivisionID] = SpiritAward{
		DivisionID:   p.DivisionID,
		CompetitorID: p.CompetitorID,
		SelectedBy:   strings.TrimSpace(p.SelectedBy),
		Note:         strings.TrimSpace(p.Note),
		Operator:     strings.TrimSpace(e.Operator),
		EventID:      e.ID,
	}
	return nil
}
