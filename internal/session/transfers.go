package session

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/kevin-buckham/shinpanda/internal/core"
	"github.com/kevin-buckham/shinpanda/internal/store"
)

// MoveNoticeView summarizes a completed court transfer for desk notifications.
type MoveNoticeView struct {
	EventID       string        `json:"eventID"`
	MatchID       core.EntityID `json:"matchID"`
	MatchCode     string        `json:"matchCode,omitempty"`
	FromCourtID   core.EntityID `json:"fromCourtID"`
	FromCourtName string        `json:"fromCourtName"`
	ToCourtID     core.EntityID `json:"toCourtID"`
	ToCourtName   string        `json:"toCourtName"`
	Operator      string        `json:"operator,omitempty"`
	Forced        bool          `json:"forced,omitempty"`
	Interrupted   bool          `json:"interrupted,omitempty"`
	TimestampMs   int64         `json:"timestampMs,omitempty"`
}

// RequestMatchTransfer requests moving one or more uncompleted matches from
// fromCourtID to toCourtID. If this laptop currently owns fromCourtID, it
// immediately emits OwnershipTransferAcked for all uncalled, unstarted bouts
// inside the same serialized session operation.
func (s *Service) RequestMatchTransfer(sessionID, requestID, operator string, fromCourtID, toCourtID core.EntityID, matchIDs []core.EntityID, note, instructedBy string) (View, error) {
	if strings.TrimSpace(requestID) == "" {
		return View{}, validationError("missing request ID")
	}
	if !fromCourtID.Valid() || !toCourtID.Valid() || fromCourtID == toCourtID {
		return View{}, validationError("choose two different courts")
	}
	if len(matchIDs) == 0 {
		return View{}, validationError("select at least one bout to move")
	}
	return s.change(sessionID, func(l *local) error {
		st, err := l.state()
		if err != nil {
			return err
		}
		if st.Courts[fromCourtID].ID == "" || st.Courts[toCourtID].ID == "" {
			return notFoundError("unknown court", nil)
		}
		expGens := make(map[core.EntityID]core.EventID, len(matchIDs))
		uniqueIDs := make([]core.EntityID, 0, len(matchIDs))
		seen := make(map[core.EntityID]bool, len(matchIDs))
		for _, mid := range matchIDs {
			if !mid.Valid() || seen[mid] {
				continue
			}
			seen[mid] = true
			if m, ok := st.Matches[mid]; ok {
				if m.Result != nil {
					return conflictError("completed bouts cannot be moved to another court")
				}
				if m.CourtID != fromCourtID {
					return conflictError("selected bout is no longer assigned to the source court")
				}
				expGens[mid] = m.OwnerGeneration
				uniqueIDs = append(uniqueIDs, mid)
				continue
			}
			if sm, ok := st.Schedule[mid]; ok {
				if sm.CourtID != fromCourtID {
					return conflictError("selected bout is no longer assigned to the source court")
				}
				expGens[mid] = sm.OwnerGeneration
				uniqueIDs = append(uniqueIDs, mid)
				continue
			}
			return notFoundError("unknown bout "+string(mid), nil)
		}
		if len(uniqueIDs) == 0 {
			return validationError("select at least one valid bout to move")
		}
		transferID := stable(sessionID, "transfer", requestID)
		reqPayload := core.OwnershipTransferRequest{
			TransferID:          transferID,
			MatchIDs:            uniqueIDs,
			FromCourtID:         fromCourtID,
			ToCourtID:           toCourtID,
			ExpectedGenerations: expGens,
			Note:                strings.TrimSpace(note),
			InstructedBy:        strings.TrimSpace(instructedBy),
		}
		reqWrite := store.WriteRequest{
			ID: "transfer-req/" + requestID,
			Draft: store.EventDraft{
				Type:     core.OwnershipTransferRequested,
				Payload:  reqPayload,
				Operator: strings.TrimSpace(operator),
			},
		}

		// If THIS laptop owns the source court, commit Request + Ack in ONE atomic
		// SQLite WriteBatch transaction so a crash can never leave an unacked request.
		if st.Courts[fromCourtID].DeviceID == l.device {
			if applied, err := l.hasAppliedRequest(reqWrite.ID); err == nil && applied {
				// Route retry through WriteBatch so request-digest conflicts still fail cleanly!
				return l.writeBatch([]store.WriteRequest{reqWrite})
			}
			lastSeq, err := l.db.LastSeq(l.device)
			if err != nil {
				return err
			}
			reqEvtID := core.EventID{Device: l.device, Seq: lastSeq + 1}
			accepted, declined := classifyAckMatches(st, fromCourtID, uniqueIDs, expGens)
			ackWrite := store.WriteRequest{
				ID: "ack-transfer/" + string(transferID),
				Draft: store.EventDraft{
					Type: core.OwnershipTransferAcked,
					Payload: core.OwnershipTransferAck{
						TransferID:       transferID,
						RequestEvent:     reqEvtID,
						FromCourtID:      fromCourtID,
						ToCourtID:        toCourtID,
						AcceptedMatchIDs: accepted,
						DeclinedMatchIDs: declined,
						Assignment:       st.Courts[fromCourtID].AssignmentEvent,
					},
					Operator: strings.TrimSpace(operator),
				},
			}
			return l.writeBatch([]store.WriteRequest{reqWrite, ackWrite})
		}
		return l.writeBatch([]store.WriteRequest{reqWrite})
	})
}

func classifyAckMatches(st core.TournamentState, fromCourtID core.EntityID, matchIDs []core.EntityID, expGens map[core.EntityID]core.EventID) (accepted []core.EntityID, declined map[core.EntityID]string) {
	declined = make(map[core.EntityID]string)
	for _, mid := range matchIDs {
		expGen := expGens[mid]
		if st.OmittedMatches[mid] {
			declined[mid] = "missing_match"
			continue
		}
		if m, ok := st.Matches[mid]; ok {
			switch {
			case m.CourtID != fromCourtID:
				declined[mid] = "court_changed"
			case m.OwnerGeneration != expGen:
				declined[mid] = "generation_mismatch"
			case m.Result != nil:
				declined[mid] = "already_completed"
			case m.Started:
				declined[mid] = "already_started"
			case m.Called:
				declined[mid] = "already_called"
			default:
				accepted = append(accepted, mid)
			}
			continue
		}
		if sm, ok := st.Schedule[mid]; ok {
			switch {
			case sm.CourtID != fromCourtID:
				declined[mid] = "court_changed"
			case sm.OwnerGeneration != expGen:
				declined[mid] = "generation_mismatch"
			case sm.Called:
				declined[mid] = "already_called"
			default:
				accepted = append(accepted, mid)
			}
			continue
		}
		declined[mid] = "missing_match"
	}
	if len(declined) == 0 {
		declined = nil
	}
	return accepted, declined
}

func (l *local) ackTransferLocked(st core.TournamentState, tr core.PendingTransfer, operator string) error {
	court := st.Courts[tr.FromCourtID]
	if court.DeviceID != l.device {
		return nil
	}
	accepted, declined := classifyAckMatches(st, tr.FromCourtID, tr.MatchIDs, tr.ExpectedGenerations)
	return l.write("ack-transfer/"+string(tr.TransferID), store.EventDraft{
		Type: core.OwnershipTransferAcked,
		Payload: core.OwnershipTransferAck{
			TransferID:       tr.TransferID,
			RequestEvent:     tr.RequestEvent,
			FromCourtID:      tr.FromCourtID,
			ToCourtID:        tr.ToCourtID,
			AcceptedMatchIDs: accepted,
			DeclinedMatchIDs: declined,
			Assignment:       court.AssignmentEvent,
		},
		Operator: strings.TrimSpace(operator),
	})
}

// ReconcilePendingTransfers inspects open transfer requests targeting any court
// owned by this laptop and atomically emits OwnershipTransferAcked for all
// uncalled, unstarted bouts inside the transactional store write path.
func (s *Service) ReconcilePendingTransfers(sessionID string) (int, error) {
	acked := 0
	var errs []error
	_, err := s.change(sessionID, func(l *local) error {
		st, err := l.state()
		if err != nil {
			return err
		}
		for _, tid := range slices.Sorted(maps.Keys(st.PendingTransfers)) {
			tr := st.PendingTransfers[tid]
			if tr.Closed {
				continue
			}
			if st.Courts[tr.FromCourtID].DeviceID != l.device {
				continue
			}
			if err := l.ackTransferLocked(st, tr, ""); err != nil {
				errs = append(errs, fmt.Errorf("ack transfer %s: %w", tid, err))
				continue
			}
			acked++
			// Refresh state snapshot after each committed ack.
			st, err = l.state()
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return acked, err
	}
	return acked, errors.Join(errs...)
}

// ForceMatchTransfer lets active Main force-move pending or interrupted bouts
// off an offline or busy court, recording SourceDevice + ThroughSeq so unseen
// offline results with earlier HLCs cannot silently beat the forced move.
func (s *Service) ForceMatchTransfer(sessionID, requestID, operator string, transferID, fromCourtID, toCourtID core.EntityID, matchIDs []core.EntityID, note, instructedBy string) (View, error) {
	if strings.TrimSpace(requestID) == "" {
		return View{}, validationError("missing request ID")
	}
	return s.change(sessionID, func(l *local) error {
		st, err := l.state()
		if err != nil {
			return err
		}
		if st.Authority.Main != l.device {
			return conflictError("only the active Head Table can force a court move")
		}
		if transferID != "" && !transferID.Valid() {
			return validationError("invalid transfer ID")
		}
		var lockedGens map[core.EntityID]core.EventID
		if transferID != "" {
			tr, ok := st.PendingTransfers[transferID]
			if !ok || tr.Closed {
				return conflictError("this court move request is already closed or no longer exists")
			}
			if fromCourtID != "" && fromCourtID != tr.FromCourtID {
				return conflictError("source court does not match the pending move request")
			}
			if toCourtID != "" && toCourtID != tr.ToCourtID {
				return conflictError("destination court does not match the pending move request")
			}
			fromCourtID = tr.FromCourtID
			toCourtID = tr.ToCourtID
			if len(matchIDs) == 0 {
				matchIDs = tr.MatchIDs
			} else {
				reqSet := make(map[core.EntityID]bool, len(tr.MatchIDs))
				for _, mid := range tr.MatchIDs {
					reqSet[mid] = true
				}
				for _, mid := range matchIDs {
					if !reqSet[mid] {
						return conflictError("selected bout is not part of this pending move request")
					}
				}
			}
			// Strictly preserve the original request's expected generations to defeat ABA!
			lockedGens = tr.ExpectedGenerations
		}
		if !fromCourtID.Valid() || !toCourtID.Valid() || fromCourtID == toCourtID {
			return validationError("choose two different courts")
		}
		if st.Courts[fromCourtID].ID == "" || st.Courts[toCourtID].ID == "" {
			return notFoundError("unknown court", nil)
		}
		expGens := make(map[core.EntityID]core.EventID, len(matchIDs))
		eligible := make([]core.EntityID, 0, len(matchIDs))
		seen := make(map[core.EntityID]bool, len(matchIDs))
		for _, mid := range matchIDs {
			if !mid.Valid() || seen[mid] {
				continue
			}
			seen[mid] = true
			if m, ok := st.Matches[mid]; ok {
				if m.Result != nil || m.CourtID != fromCourtID {
					continue
				}
				if lockedGens != nil && m.OwnerGeneration != lockedGens[mid] {
					continue
				}
				expGens[mid] = m.OwnerGeneration
				eligible = append(eligible, mid)
				continue
			}
			if sm, ok := st.Schedule[mid]; ok {
				if sm.CourtID != fromCourtID {
					continue
				}
				if lockedGens != nil && sm.OwnerGeneration != lockedGens[mid] {
					continue
				}
				expGens[mid] = sm.OwnerGeneration
				eligible = append(eligible, mid)
			}
		}
		if len(eligible) == 0 {
			if transferID != "" {
				// Allow Main to close a dead pending transfer whose bouts were already
				// resolved/moved (installing zero force cutoffs).
				eligible = slices.Clone(matchIDs)
				expGens = maps.Clone(lockedGens)
			} else {
				return conflictError("no eligible uncompleted bouts at the expected ownership generation remain on the source court")
			}
		}
		sourceDevice := st.Courts[fromCourtID].DeviceID
		throughSeq, err := contiguousSeq(l.db, sourceDevice)
		if err != nil {
			return fmt.Errorf("read source court contiguous sequence: %w", err)
		}
		return l.write("transfer-force/"+requestID, store.EventDraft{
			Type: core.OwnershipForced,
			Payload: core.OwnershipForce{
				TransferID:          transferID,
				MatchIDs:            eligible,
				FromCourtID:         fromCourtID,
				ToCourtID:           toCourtID,
				ExpectedGenerations: expGens,
				SourceDevice:        sourceDevice,
				ThroughSeq:          throughSeq,
				Note:                strings.TrimSpace(note),
				InstructedBy:        strings.TrimSpace(instructedBy),
			},
			Operator: strings.TrimSpace(operator),
		})
	})
}

// PublishAnnouncement publishes or clears a Main-signed hall or court notice.
func (s *Service) PublishAnnouncement(sessionID, requestID, operator string, annID core.EntityID, text string, targetCourtID core.EntityID, active bool) (View, error) {
	if strings.TrimSpace(requestID) == "" {
		return View{}, validationError("missing request ID")
	}
	if !annID.Valid() {
		annID = stable(sessionID, "announcement", requestID)
	}
	return s.change(sessionID, func(l *local) error {
		st, err := l.state()
		if err != nil {
			return err
		}
		if st.Authority.Main != l.device {
			return conflictError("only the active Head Table can publish announcements")
		}
		return l.write("announcement/"+requestID, store.EventDraft{
			Type: core.AnnouncementPublished,
			Payload: core.AnnouncementPayload{
				ID:            annID,
				Text:          strings.TrimSpace(text),
				TargetCourtID: targetCourtID,
				Active:        active,
			},
			Operator: strings.TrimSpace(operator),
		})
	})
}

// RecordSpiritAward records or clears a division's optional Spirit (Kantosho) award.
func (s *Service) RecordSpiritAward(sessionID, requestID, operator string, divisionID, competitorID core.EntityID, selectedBy, note string) (View, error) {
	if strings.TrimSpace(requestID) == "" {
		return View{}, validationError("missing request ID")
	}
	if !divisionID.Valid() {
		return View{}, validationError("choose a division")
	}
	return s.change(sessionID, func(l *local) error {
		st, err := l.state()
		if err != nil {
			return err
		}
		if st.Authority.Main != l.device {
			return conflictError("only the active Head Table can record Spirit awards")
		}
		return l.write("spirit-award/"+requestID, store.EventDraft{
			Type: core.SpiritAwardRecorded,
			Payload: core.SpiritAwardPayload{
				DivisionID:   divisionID,
				CompetitorID: competitorID,
				SelectedBy:   strings.TrimSpace(selectedBy),
				Note:         strings.TrimSpace(note),
			},
			Operator: strings.TrimSpace(operator),
		})
	})
}
