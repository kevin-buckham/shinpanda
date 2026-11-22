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

// Write acknowledges an action only after its signed event and retry receipt
// commit together. Request IDs are stable across operators' retries and log
// recovery. The physical timestamp is sampled again on each attempt.
func (s *Store) Write(device core.DeviceID, key ed25519.PrivateKey, requestID string, draft EventDraft, physical int64) (core.Event, error) {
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
	tx, err := s.db.Begin()
	if err != nil {
		return core.Event{}, fmt.Errorf("begin durable write: %w", err)
	}
	defer rollback(tx)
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
	err = tx.QueryRow("SELECT digest,device,seq FROM requests WHERE request_id=?", requestID).Scan(&previous, &id.Device, &id.Seq)
	switch {
	case err == nil:
		if !bytes.Equal(previous, digest[:]) {
			return core.Event{}, ErrRequestConflict
		}
		return scanEvent(tx.QueryRow("SELECT "+eventColumns+" FROM events WHERE device=? AND seq=?", id.Device, id.Seq))
	case !errors.Is(err, sql.ErrNoRows):
		return core.Event{}, fmt.Errorf("read request receipt: %w", err)
	}

	events, err := eventsFrom(tx)
	if err != nil {
		return core.Event{}, err
	}
	log, _ := rebuildLog(events, keys)
	payload, err := core.PrepareTournamentEvent(log, bootstrap, draft.Type, draft.Payload, draft.Operator, draft.Supersedes)
	if err != nil {
		return core.Event{}, fmt.Errorf("prepare event: %w", err)
	}
	var seq uint64
	if err := tx.QueryRow("SELECT COALESCE(MAX(seq),0) FROM events WHERE device=?", device).Scan(&seq); err != nil {
		return core.Event{}, fmt.Errorf("read writer sequence: %w", err)
	}
	author := core.NewAuthor(device, key, seq, core.NewClock(log.MaxHLC()))
	event, err := author.NewAttributed(draft.Type, payload, draft.Operator, draft.Supersedes, physical, draft.Attribution)
	if err != nil {
		return core.Event{}, fmt.Errorf("author event: %w", err)
	}
	if err := core.AdmitTournamentEvent(log, bootstrap, event); err != nil {
		return core.Event{}, fmt.Errorf("admit event: %w", err)
	}
	if _, err := appendEvent(tx, event); err != nil {
		return core.Event{}, fmt.Errorf("persist event: %w", err)
	}
	if _, err := tx.Exec("INSERT INTO requests(request_id,digest,device,seq) VALUES(?,?,?,?)", requestID, digest[:], device, event.ID.Seq); err != nil {
		return core.Event{}, fmt.Errorf("persist receipt: %w", err)
	}
	if err := commit(tx); err != nil {
		return core.Event{}, err
	}
	return event, nil
}
