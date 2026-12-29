package core

import (
	"fmt"
	"slices"
)

// WriteReducer holds verified, canonically ordered state for local appends.
// Its owner serializes access and discards it after a failed Admit, a rolled
// back append, or any change to external history or trust.
type WriteReducer struct {
	log        *Log
	bootstrap  DeviceID
	maximum    HLC
	club       *ClubState
	tournament TournamentState
	receipts   appliedRequests
	edits      fieldHistory
	changed    map[EntityID]struct{}
	deleted    bool
}

// NewWriteReducer takes exclusive ownership of log and replays accepted events.
func NewWriteReducer(log *Log, bootstrap DeviceID) *WriteReducer {
	r := &WriteReducer{log: log, bootstrap: bootstrap, maximum: log.MaxAuthoringHLC(), receipts: appliedRequests{}, edits: fieldHistory{}}
	if isClubHistory(log, bootstrap) {
		state := replayClub(log, bootstrap, r.receipts)
		r.club = &state
	} else {
		r.tournament = replayTournament(log, bootstrap, r.receipts, r.edits)
	}
	return r
}

// MaxHLC returns the latest accepted event clock.
func (r *WriteReducer) MaxHLC() HLC { return r.maximum }

// AppliedRequest returns an independent copy of the canonical applied receipt.
func (r *WriteReducer) AppliedRequest(id string) (Event, bool) {
	e, ok := r.receipts.lookup(id)
	return cloneEvent(e), ok
}

// AppliedRequestFor returns an independent copy of the canonical applied receipt
// scoped to device under Phase 3 (ProtocolVersion >= 2) so another writer cannot
// suppress this device's local writes by reusing a request ID.
func (r *WriteReducer) AppliedRequestFor(device DeviceID, id string) (Event, bool) {
	if r.club == nil && r.tournament.Tournament.ProtocolVersion >= 2 {
		if e, ok := r.receipts[string(device)+"\x00"+id]; ok {
			return cloneEvent(e), true
		}
		return Event{}, false
	}
	return r.AppliedRequest(id)
}

// Prepare captures the current participants and effective rules before signing.
func (r *WriteReducer) Prepare(t EventType, payload any, initials string, supersedes *EventID) (any, error) {
	if needsMatchContext(t) {
		return r.tournament.PrepareMatchPayload(t, payload, initials, supersedes)
	}
	return payload, nil
}

// Admit verifies and applies a fresh local envelope to the tentative state.
// Callers resolve retries via AppliedRequest before admitting a fresh event.
func (r *WriteReducer) Admit(e Event) error {
	if err := validateLocalEnvelope(r.log, r.bootstrap, e, r.maximum); err != nil {
		return err
	}
	scoped := r.club == nil && r.tournament.Tournament.ProtocolVersion >= 2
	if dup, err := r.receipts.duplicateScoped(e, scoped); dup {
		if err != nil {
			return err
		}
		return fmt.Errorf("request %q already applied", e.Request.ID)
	}
	if r.club == nil && e.Type == ClubCreated && r.tournament.Tournament.ID == "" {
		state := replayClub(r.log, r.bootstrap, r.receipts)
		r.club = &state
	}
	e = cloneEvent(e)
	clear(r.changed)
	r.deleted = false
	if r.club != nil {
		if err := r.club.apply(e, r.club.Authority.Main, r.log.keys); err != nil {
			return err
		}
	} else {
		if r.changed == nil {
			r.changed = make(map[EntityID]struct{})
		}
		r.tournament.changedMatches = r.changed
		r.tournament.deletedMatches = false
		err := r.tournament.applyVerified(e, r.tournament.Authority.Main, r.edits, r.log.keys)
		r.deleted = r.tournament.deletedMatches
		r.tournament.changedMatches = nil
		r.tournament.deletedMatches = false
		if err != nil {
			return err
		}
		if r.tournament.AcceptedEvents == nil {
			r.tournament.AcceptedEvents = map[EventID]bool{}
		}
		r.tournament.AcceptedEvents[e.ID] = true
	}
	r.log.accepted[e.ID] = e
	if e.HLC.Wall <= MaxImportedHLCWall && e.HLC.Compare(r.maximum) > 0 {
		r.maximum = e.HLC
	}
	r.receipts.recordScoped(e, r.club == nil && r.tournament.Tournament.ProtocolVersion >= 2)
	return nil
}

func (s *TournamentState) setMatch(m Match) {
	s.Matches[m.ID] = m
	if s.changedMatches != nil {
		s.changedMatches[m.ID] = struct{}{}
	}
}

func (s *TournamentState) deleteMatch(id EntityID) {
	if _, ok := s.Matches[id]; ok {
		delete(s.Matches, id)
		s.deletedMatches = true
	}
}

// HasDeletions reports whether the latest admitted event removed any match from Matches.
func (r *WriteReducer) HasDeletions() bool { return r.deleted }

// VisitMatches supplies independent copies of all actual bouts, including
// confirmed team forfeits. Visit order is unspecified.
func (r *WriteReducer) VisitMatches(visit func(Match) error) error {
	for _, m := range r.tournament.Matches {
		if err := visit(cloneMatch(m)); err != nil {
			return err
		}
	}
	return nil
}

// VisitChangedMatches visits only actual bouts touched by the latest Admit.
func (r *WriteReducer) VisitChangedMatches(visit func(Match) error) error {
	for id := range r.changed {
		if err := visit(cloneMatch(r.tournament.Matches[id])); err != nil {
			return err
		}
	}
	return nil
}

func clonePointer[T any](p *T) *T {
	if p == nil {
		return nil
	}
	value := *p
	return &value
}

func cloneMatch(m Match) Match {
	m.Rules = clonePointer(m.Rules)
	m.Outcome = clonePointer(m.Outcome)
	m.Result = clonePointer(m.Result)
	if m.Result != nil {
		m.Result.Flags = slices.Clone(m.Result.Flags)
	}
	m.Scorecard = slices.Clone(m.Scorecard)
	m.OfficialScorecard = slices.Clone(m.OfficialScorecard)
	m.Corrections = slices.Clone(m.Corrections)
	for i := range m.Corrections {
		c := &m.Corrections[i]
		c.Attribution = c.Attribution.clone()
		c.Before.Marks = slices.Clone(c.Before.Marks)
		c.Before.Outcome = clonePointer(c.Before.Outcome)
		c.After.Marks = slices.Clone(c.After.Marks)
		c.After.Outcome = clonePointer(c.After.Outcome)
	}
	return m
}
