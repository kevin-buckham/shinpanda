package store

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/kevin-buckham/shinpanda/internal/core"
)

// EventDraft is the operator's intent before the current rules and clock are applied.
type EventDraft struct {
	Type        core.EventType
	Payload     any
	Operator    string
	Supersedes  *core.EventID
	Attribution *core.Attribution
}

// ErrRequestConflict indicates that another intent used this request ID.
var ErrRequestConflict = errors.New("request ID already used for different input")

// ErrRejected indicates that the core domain model rejected the event during
// preparation or admission (as opposed to a SQLite/storage failure).
var ErrRejected = errors.New("event rejected")

type rejectedError struct {
	err error
}

func (e rejectedError) Error() string { return e.err.Error() }
func (e rejectedError) Unwrap() error { return e.err }
func (e rejectedError) Is(target error) bool {
	return target == ErrRejected
}

// Write acknowledges an action only after its signed event and retry receipt
// commit together. Request IDs are stable across operators' retries and log
// recovery. The physical timestamp is sampled again on each attempt.
func (s *Store) Write(device core.DeviceID, key ed25519.PrivateKey, requestID string, draft EventDraft, physical int64) (core.Event, error) {
	events, err := s.WriteBatch(device, key, []WriteRequest{{ID: requestID, Draft: draft}}, physical)
	if err != nil {
		return core.Event{}, err
	}
	return events[0], nil
}

// WriteRequest binds a stable retry ID to one event in an operator action.
type WriteRequest struct {
	ID    string
	Draft EventDraft
}

// WriteBatch commits all signed events, receipts and bout projections together.
// A later draft in the command sees the earlier drafts' tentative state.
func (s *Store) WriteBatch(device core.DeviceID, key ed25519.PrivateKey, requests []WriteRequest, physical int64) ([]core.Event, error) {
	return s.WriteBatchChecked(device, key, requests, physical, nil)
}

// WriteBatchChecked runs check atomically inside the store write lock and SQLite
// transaction against the current durable log and folded state before committing.
func (s *Store) WriteBatchChecked(
	device core.DeviceID,
	key ed25519.PrivateKey,
	requests []WriteRequest,
	physical int64,
	check func(log *core.Log, st core.TournamentState) error,
) ([]core.Event, error) {
	if len(requests) == 0 {
		return nil, nil
	}
	s.reducerMu.Lock()
	defer s.reducerMu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return nil, fmt.Errorf("begin durable write: %w", err)
	}
	defer rollback(tx)
	if check != nil {
		// Preserve idempotent retries: if every request in the batch already has a
		// persisted local receipt for this writer, skip re-running check so a retry
		// after a dropped response returns the original committed event.
		allCached := true
		for _, r := range requests {
			var existingSeq uint64
			err := tx.QueryRow("SELECT seq FROM requests WHERE request_id=? AND device=?", r.ID, device).Scan(&existingSeq)
			if err != nil {
				allCached = false
				break
			}
		}
		if !allCached {
			bootstrap, keys, err := publicTrust(tx)
			if err != nil {
				return nil, err
			}
			rawEvents, err := eventsFrom(tx)
			if err != nil {
				return nil, fmt.Errorf("load durable events for write check: %w", err)
			}
			log, _ := rebuildLog(rawEvents, keys)
			st := core.FoldTournament(log, bootstrap)
			if err := check(log, st); err != nil {
				return nil, err
			}
		}
	}
	events := make([]core.Event, 0, len(requests))
	for _, r := range requests {
		event, err := s.writeTx(tx, device, key, r.ID, r.Draft, physical)
		if err != nil {
			s.reducer = nil
			return nil, err
		}
		events = append(events, event)
	}
	if err := commit(tx); err != nil {
		s.reducer = nil
		return nil, err
	}
	return events, nil
}

func (s *Store) writeTx(tx *sql.Tx, device core.DeviceID, key ed25519.PrivateKey, requestID string, draft EventDraft, physical int64) (core.Event, error) {
	if strings.TrimSpace(requestID) == "" {
		return core.Event{}, errors.New("empty request ID")
	}
	if len(key) != ed25519.PrivateKeySize || !bytes.Equal(key, ed25519.NewKeyFromSeed(key.Seed())) {
		return core.Event{}, core.ErrBadSignature
	}
	intent, err := json.Marshal(draft)
	if err != nil {
		return core.Event{}, fmt.Errorf("encode intent: %w", err)
	}
	digest := sha256.Sum256(intent)
	var active sql.NullString
	if err := tx.QueryRow("SELECT active_writer FROM log_config").Scan(&active); err != nil {
		return core.Event{}, fmt.Errorf("read active writer: %w", err)
	}
	if !active.Valid || active.String != string(device) {
		return core.Event{}, errors.New("device is not the active local writer")
	}
	bootstrap, keys, err := publicTrust(tx)
	if err != nil {
		return core.Event{}, err
	}
	if !bytes.Equal(keys[device], key.Public().(ed25519.PublicKey)) {
		return core.Event{}, core.ErrBadSignature
	}

	var previous []byte
	var id core.EventID
	err = tx.QueryRow("SELECT digest,device,seq FROM requests WHERE request_id=? AND device=?", requestID, device).Scan(&previous, &id.Device, &id.Seq)
	cached := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return core.Event{}, fmt.Errorf("read request receipt: %w", err)
	}
	// The index includes incoming and quarantined envelopes. Only replay can
	// determine which of those receipts actually contributed to the log.
	var imported bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM events WHERE request_id=? AND NOT(device=? AND seq=?))", requestID, id.Device, id.Seq).Scan(&imported); err != nil {
		return core.Event{}, fmt.Errorf("find signed receipts: %w", err)
	}
	getCached := func() (core.Event, error) {
		if !bytes.Equal(previous, digest[:]) {
			return core.Event{}, ErrRequestConflict
		}
		return scanEvent(tx.QueryRow("SELECT "+eventColumns+" FROM events WHERE device=? AND seq=?", id.Device, id.Seq))
	}
	if cached && !imported {
		return getCached()
	}

	revision, saved, err := projectionRevision(tx)
	if err != nil {
		return core.Event{}, err
	}
	reducer, err := s.verifiedReducer(tx, revision, bootstrap, keys)
	if err != nil {
		return core.Event{}, err
	}
	if imported {
		if first, ok := reducer.AppliedRequestFor(device, requestID); ok {
			if first.Request.Digest != digest || (cached && !bytes.Equal(previous, digest[:])) {
				return core.Event{}, ErrRequestConflict
			}
			return first, nil
		}
	}
	if cached {
		// Version-two local receipts predate signed request references. They
		// still acknowledge their original action after migration.
		event, err := getCached()
		if err == nil && event.Request != nil {
			return core.Event{}, ErrRequestConflict
		}
		return event, err
	}
	payload, err := reducer.Prepare(draft.Type, draft.Payload, draft.Operator, draft.Supersedes)
	if err != nil {
		return core.Event{}, rejectedError{err: err}
	}
	var seq uint64
	if err := tx.QueryRow("SELECT COALESCE(MAX(seq),0) FROM events WHERE device=?", device).Scan(&seq); err != nil {
		return core.Event{}, fmt.Errorf("read writer sequence: %w", err)
	}
	author := core.NewAuthor(device, key, seq, core.NewClock(reducer.MaxHLC()))
	event, err := author.NewAttributed(draft.Type, payload, draft.Operator, draft.Supersedes, physical, draft.Attribution)
	if err != nil {
		return core.Event{}, fmt.Errorf("author event: %w", err)
	}
	event.Request = &core.RequestReceipt{ID: requestID, Digest: digest}
	event = core.Sign(event, key)
	// Admission mutates the reducer. The batch owns it until commit and discards it on rollback.
	s.reducer = nil
	if err := reducer.Admit(event); err != nil {
		return core.Event{}, rejectedError{err: err}
	}
	if _, err := appendEvent(tx, event); err != nil {
		return core.Event{}, fmt.Errorf("persist event: %w", err)
	}
	if _, err := tx.Exec("INSERT INTO requests(request_id,digest,device,seq) VALUES(?,?,?,?)", requestID, digest[:], device, event.ID.Seq); err != nil {
		return core.Event{}, fmt.Errorf("persist receipt: %w", err)
	}
	if err := saveBouts(tx, reducer, saved != revision || reducer.HasDeletions()); err != nil {
		return core.Event{}, err
	}
	s.reducer = reducer
	s.revision = revision + 1 // The INSERT trigger advanced this transaction's revision.
	return event, nil
}
