package store

import (
	"github.com/kevin-buckham/shinpanda/internal/core"
)

// CurrentTournament returns an independent snapshot of the verified writer
// projection. The first read after reopening or an import rebuilds the reducer.
func (s *Store) CurrentTournament() (core.TournamentState, error) {
	var state core.TournamentState
	s.reducerMu.Lock()
	defer s.reducerMu.Unlock()
	tx, err := s.beginRead()
	if err != nil {
		return state, err
	}
	defer rollback(tx)
	revision, _, err := projectionRevision(tx)
	if err != nil {
		return state, err
	}
	main, keys, err := publicTrust(tx)
	if err != nil {
		return state, err
	}
	r, err := s.verifiedReducer(tx, revision, main, keys)
	if err != nil {
		return state, err
	}
	return r.TournamentSnapshot()
}

// AppliedRequest reports whether a request ID has already been applied in the
// verified canonical log (including across synced or recovered writers).
func (s *Store) AppliedRequest(id string) (core.Event, bool, error) {
	s.reducerMu.Lock()
	defer s.reducerMu.Unlock()
	tx, err := s.beginRead()
	if err != nil {
		return core.Event{}, false, err
	}
	defer rollback(tx)
	revision, _, err := projectionRevision(tx)
	if err != nil {
		return core.Event{}, false, err
	}
	main, keys, err := publicTrust(tx)
	if err != nil {
		return core.Event{}, false, err
	}
	r, err := s.verifiedReducer(tx, revision, main, keys)
	if err != nil {
		return core.Event{}, false, err
	}
	e, ok := r.AppliedRequest(id)
	return e, ok, nil
}

// AppliedRequestFor reports whether request ID has already been applied by
// device in canonical replay (scoped per writer under Phase 3 ProtocolVersion >= 2).
func (s *Store) AppliedRequestFor(device core.DeviceID, id string) (core.Event, bool, error) {
	s.reducerMu.Lock()
	defer s.reducerMu.Unlock()
	tx, err := s.beginRead()
	if err != nil {
		return core.Event{}, false, err
	}
	defer rollback(tx)
	revision, _, err := projectionRevision(tx)
	if err != nil {
		return core.Event{}, false, err
	}
	main, keys, err := publicTrust(tx)
	if err != nil {
		return core.Event{}, false, err
	}
	r, err := s.verifiedReducer(tx, revision, main, keys)
	if err != nil {
		return core.Event{}, false, err
	}
	e, ok := r.AppliedRequestFor(device, id)
	return e, ok, nil
}

// RecordedEvent reads a signed envelope by its identity for attribution.
func (s *Store) RecordedEvent(id core.EventID) (core.Event, error) {
	return scanEvent(s.db.QueryRow("SELECT "+eventColumns+" FROM events WHERE device=? AND seq=?", id.Device, id.Seq))
}

// HasLocalRequestFor reports whether device committed its durable receipt locally.
func (s *Store) HasLocalRequestFor(device core.DeviceID, id string) (bool, error) {
	var found bool
	err := s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM requests WHERE request_id=? AND device=?)", id, device).Scan(&found)
	return found, err
}

// HasLocalRequest reports whether a local write committed its durable receipt.
// Callers still submit the original draft to Write to check its intent digest.
func (s *Store) HasLocalRequest(id string) (bool, error) {
	var found bool
	err := s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM requests WHERE request_id=?)", id).Scan(&found)
	return found, err
}

// Revision changes after every change to the event stream or its trust data.
func (s *Store) Revision() (int64, error) {
	var revision int64
	err := s.db.QueryRow("SELECT revision FROM bout_projection WHERE id=1").Scan(&revision)
	return revision, err
}
