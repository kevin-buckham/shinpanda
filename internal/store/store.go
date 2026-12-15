// Package store persists tournament and club event logs in SQLite.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"sync"

	"github.com/kevin-buckham/shinpanda/internal/core"
	_ "modernc.org/sqlite" // Registers the SQLite driver.
)

const eventColumns = "device, seq, hlc_wall, hlc_logical, wall_time, operator, type, payload, supersedes, sig, attribution, request_id, request_digest"

// Store persists the events for one log in a SQLite database.
type Store struct {
	db        *sql.DB
	reducerMu sync.Mutex
	reducer   *core.WriteReducer
	revision  int64
}

// Open opens or creates an event database.
func Open(path string) (*Store, error) { return openDatabase(path, false) }

// OpenExisting opens a previously created event log, failing if its file was lost.
func OpenExisting(path string) (*Store, error) { return openDatabase(path, true) }

func openDatabase(path string, existing bool) (*Store, error) {
	uri, err := databaseURI(path)
	if err != nil {
		return nil, err
	}
	if existing {
		q := uri.Query()
		q.Set("mode", "rw")
		uri.RawQuery = q.Encode()
	}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, fmt.Errorf("open event database: %w", err)
	}
	db.SetMaxOpenConns(1)
	if err := initializeSchema(db); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return &Store{db: db}, nil
}

func databaseURI(path string) (*url.URL, error) {
	if path == "" {
		return nil, errors.New("database path is empty")
	}
	if strings.ContainsRune(path, 0) {
		return nil, errors.New("database path contains a NUL byte")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve database path: %w", err)
	}
	slashPath := filepath.ToSlash(absolute)
	if !strings.HasPrefix(slashPath, "/") {
		slashPath = "/" + slashPath
	}
	query := make(url.Values)
	query.Add("_pragma", "busy_timeout(5000)")
	query.Add("_pragma", "journal_mode(WAL)")
	query.Add("_pragma", "synchronous(FULL)")
	query.Set("_txlock", "immediate")
	return &url.URL{Scheme: "file", Path: slashPath, RawQuery: query.Encode()}, nil
}

// Close closes the database handle.
func (s *Store) Close() error {
	if err := s.db.Close(); err != nil {
		return fmt.Errorf("close event database: %w", err)
	}
	return nil
}

// Append persists an incoming envelope, including data awaiting enrollment.
// Local operator actions use Write for admission, sequencing and a durable receipt.
func (s *Store) Append(e core.Event) (inserted bool, err error) {
	count, err := s.AppendBatch([]core.Event{e})
	return count != 0, err
}

// AppendBatch inserts events atomically and counts newly inserted rows.
func (s *Store) AppendBatch(events []core.Event) (inserted int, err error) {
	if len(events) == 0 {
		return 0, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, fmt.Errorf("begin event batch: %w", err)
	}
	defer rollback(tx)

	for _, e := range events {
		added, err := appendEvent(tx, e)
		if err != nil {
			return 0, fmt.Errorf("append event %s: %w", e.ID, err)
		}
		if added {
			inserted++
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit event batch: %w", err)
	}
	return inserted, nil
}

func appendEvent(tx *sql.Tx, e core.Event) (bool, error) {
	if !e.ID.Valid() {
		return false, errors.New("invalid event ID")
	}
	var supersedes sql.NullString
	if e.Supersedes != nil {
		if !e.Supersedes.Valid() {
			return false, fmt.Errorf("invalid supersedes ID %s", e.Supersedes)
		}
		supersedes = sql.NullString{String: e.Supersedes.String(), Valid: true}
	}

	// Preserve JSON bytes for quarantine, and store present but empty blobs
	// when a payload or signature is absent.
	payload := []byte(e.Payload)
	if payload == nil {
		payload = []byte{}
	}
	signature := e.Sig
	if signature == nil {
		signature = []byte{}
	}

	var attribution []byte
	if e.Attribution != nil {
		encoded, err := json.Marshal(e.Attribution)
		if err != nil {
			return false, fmt.Errorf("encode attribution: %w", err)
		}
		attribution = encoded
	}
	var requestID sql.NullString
	var digest []byte
	if e.Request != nil {
		requestID = sql.NullString{String: e.Request.ID, Valid: true}
		digest = e.Request.Digest[:]
	}
	result, err := tx.Exec("INSERT INTO events ("+eventColumns+") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(device, seq) DO NOTHING",
		e.ID.Device, e.ID.Seq, e.HLC.Wall, e.HLC.Logical, e.WallTime, e.Operator, e.Type, payload, supersedes, signature, attribution, requestID, digest)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	if err != nil || count != 0 {
		return count != 0, err
	}

	existing, err := scanEvent(tx.QueryRow("SELECT "+eventColumns+" FROM events WHERE device = ? AND seq = ?", e.ID.Device, e.ID.Seq))
	if err != nil {
		return false, err
	}
	if !existing.SameContent(e) {
		return false, core.ErrIDConflict
	}
	return false, nil
}

// Events returns all persisted events in canonical log order.
func (s *Store) Events() ([]core.Event, error) {
	return eventsFrom(s.db)
}

type queryer interface {
	Query(string, ...any) (*sql.Rows, error)
	QueryRow(string, ...any) *sql.Row
}

func eventsFrom(db queryer) ([]core.Event, error) {
	rows, err := db.Query("SELECT " + eventColumns + " FROM events ORDER BY hlc_wall, hlc_logical, device, seq")
	if err != nil {
		return nil, fmt.Errorf("query events: %w", err)
	}
	defer closeRows(rows)

	var events []core.Event
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, fmt.Errorf("read event: %w", err)
		}
		events = append(events, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate events: %w", err)
	}
	return events, nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanEvent(row scanner) (core.Event, error) {
	var e core.Event
	var payload, attribution, digest []byte
	var requestID sql.NullString
	var supersedes sql.NullString
	err := row.Scan(&e.ID.Device, &e.ID.Seq, &e.HLC.Wall, &e.HLC.Logical,
		&e.WallTime, &e.Operator, &e.Type, &payload, &supersedes, &e.Sig, &attribution, &requestID, &digest)
	if err != nil {
		return core.Event{}, fmt.Errorf("scan event: %w", err)
	}
	if requestID.Valid {
		e.Request = &core.RequestReceipt{ID: requestID.String}
		if len(digest) != len(e.Request.Digest) {
			return core.Event{}, fmt.Errorf("invalid stored request digest length %d", len(digest))
		}
		copy(e.Request.Digest[:], digest)
	}
	if attribution != nil {
		if err := json.Unmarshal(attribution, &e.Attribution); err != nil {
			return core.Event{}, fmt.Errorf("decode attribution: %w", err)
		}
	}
	e.Payload = payload
	if !e.ID.Valid() {
		return core.Event{}, fmt.Errorf("invalid stored event ID %s", e.ID)
	}
	if supersedes.Valid {
		id, err := core.ParseEventID(supersedes.String)
		if err != nil {
			return core.Event{}, fmt.Errorf("parse stored supersedes ID: %w", err)
		}
		e.Supersedes = &id
	}
	return e, nil
}

// LastSeq returns the highest persisted sequence for device, or zero if absent.
func (s *Store) LastSeq(device core.DeviceID) (uint64, error) {
	var seq uint64
	err := s.db.QueryRow("SELECT COALESCE(MAX(seq), 0) FROM events WHERE device = ?", device).Scan(&seq)
	if err != nil {
		return 0, fmt.Errorf("read last event sequence for %q: %w", device, err)
	}
	return seq, nil
}

// MaxHLC returns the highest persisted timestamp, including quarantined events.
func (s *Store) MaxHLC() (core.HLC, error) {
	var hlc core.HLC
	err := s.db.QueryRow("SELECT hlc_wall, hlc_logical FROM events ORDER BY hlc_wall DESC, hlc_logical DESC LIMIT 1").Scan(&hlc.Wall, &hlc.Logical)
	if errors.Is(err, sql.ErrNoRows) {
		return core.HLC{}, nil
	}
	if err != nil {
		return core.HLC{}, fmt.Errorf("read maximum event timestamp: %w", err)
	}
	return hlc, nil
}

func (s *Store) beginRead() (*sql.Tx, error) {
	return s.db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
}

func rollback(tx *sql.Tx) {
	// Rollback is only cleanup here. The caller reports the operation's error.
	_ = tx.Rollback()
}

func closeRows(rows *sql.Rows) {
	// Exhausting rows closes them and surfaces any error through Rows.Err.
	_ = rows.Close()
}
