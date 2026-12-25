package store

import (
	"bytes"
	"crypto/ed25519"
	"database/sql"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/kevin-buckham/shinpanda/internal/core"
)

// Bootstrap records the original main table and its public key for this log.
// For legacy databases with existing history, activate a fresh writer.
func (s *Store) Bootstrap(main core.DeviceID, key ed25519.PublicKey) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin bootstrap: %w", err)
	}
	defer rollback(tx)
	var bootstrap sql.NullString
	if err := tx.QueryRow("SELECT bootstrap FROM log_config").Scan(&bootstrap); err != nil {
		return fmt.Errorf("read bootstrap: %w", err)
	}
	if bootstrap.Valid && bootstrap.String != string(main) {
		return fmt.Errorf("bootstrap already set to %q", bootstrap.String)
	}
	if err := enroll(tx, main, key); err != nil {
		return err
	}
	if !bootstrap.Valid {
		_, err = tx.Exec("UPDATE log_config SET bootstrap=?, initial_writer=CASE WHEN recovered=0 AND NOT EXISTS(SELECT 1 FROM events) THEN ? END", main, main)
		if err != nil {
			return fmt.Errorf("record bootstrap: %w", err)
		}
	}
	return commit(tx)
}

// Enroll records a public verification key. Device IDs and keys are immutable.
func (s *Store) Enroll(device core.DeviceID, key ed25519.PublicKey) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin enrollment: %w", err)
	}
	defer rollback(tx)
	if err := enroll(tx, device, key); err != nil {
		return err
	}
	return commit(tx)
}

func enroll(tx *sql.Tx, device core.DeviceID, key ed25519.PublicKey) error {
	if device == "" || !utf8.ValidString(string(device)) || len(key) != ed25519.PublicKeySize {
		return errors.New("invalid device or public key")
	}
	if _, err := tx.Exec("INSERT INTO trust(device,public_key) VALUES(?,?) ON CONFLICT(device) DO NOTHING", device, []byte(key)); err != nil {
		return fmt.Errorf("enroll %q: %w", device, err)
	}
	var saved []byte
	if err := tx.QueryRow("SELECT public_key FROM trust WHERE device=?", device).Scan(&saved); err != nil {
		return fmt.Errorf("read enrolled key: %w", err)
	}
	if !bytes.Equal(saved, key) {
		return fmt.Errorf("different key already enrolled for %q", device)
	}
	return nil
}

// ActivateWriter provisions a newly generated identity for local signing. A
// backup retains every public key and drops its permission to resume signing.
// Supply a fresh log-scoped identity on recovery, with its private key held outside SQLite.
func (s *Store) ActivateWriter(device core.DeviceID, key ed25519.PublicKey) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin writer activation: %w", err)
	}
	defer rollback(tx)
	var active, initial, bootstrap sql.NullString
	var known bool
	if err := tx.QueryRow(`SELECT active_writer, initial_writer, bootstrap,
		EXISTS(SELECT 1 FROM trust WHERE device=?) OR EXISTS(SELECT 1 FROM events WHERE device=?)
		FROM log_config`, device, device).Scan(&active, &initial, &bootstrap, &known); err != nil {
		return fmt.Errorf("read writer config: %w", err)
	}
	if !bootstrap.Valid {
		return errors.New("bootstrap required")
	}
	if known && string(device) != active.String && string(device) != initial.String {
		return fmt.Errorf("writer %q requires a fresh identity", device)
	}
	if err := enroll(tx, device, key); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE log_config SET active_writer=?,initial_writer=NULL", device); err != nil {
		return fmt.Errorf("activate writer: %w", err)
	}
	return commit(tx)
}

// ResumeTrustedWriter restores local signing on a recovered backup ONLY when
// the supplied device and public key exactly match an already-enrolled trusted
// identity in this log. Unknown or mismatched keys are rejected.
func (s *Store) ResumeTrustedWriter(device core.DeviceID, key ed25519.PublicKey) error {
	if device == "" || !utf8.ValidString(string(device)) || len(key) != ed25519.PublicKeySize {
		return errors.New("invalid device or public key")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin resume writer: %w", err)
	}
	defer rollback(tx)
	var saved []byte
	if err := tx.QueryRow("SELECT public_key FROM trust WHERE device=?", device).Scan(&saved); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("this backup belongs to a different laptop key and cannot be resumed for scoring")
		}
		return fmt.Errorf("read trusted writer key: %w", err)
	}
	if !bytes.Equal(saved, key) {
		return errors.New("this backup belongs to a different laptop key and cannot be resumed for scoring")
	}
	if _, err := tx.Exec("UPDATE log_config SET active_writer=?,initial_writer=NULL", device); err != nil {
		return fmt.Errorf("resume trusted writer: %w", err)
	}
	return commit(tx)
}

func commit(tx *sql.Tx) error {
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit store transaction: %w", err)
	}
	return nil
}

// ProvisionStation atomically initializes a fresh joining station's database
// with the tournament's bootstrap Main key and this laptop's locally generated
// signing identity, activating it as the local writer in one transaction.
// Unlike Bootstrap -> Enroll -> ActivateWriter, this cleanly provisions a
// station without tripping ActivateWriter's recovery-identity guard while
// preserving all safeguards against resurrecting a recovered backup.
func (s *Store) ProvisionStation(bootstrapMain core.DeviceID, bootstrapPub ed25519.PublicKey, stationDevice core.DeviceID, stationPub ed25519.PublicKey) error {
	if bootstrapMain == "" || len(bootstrapPub) != ed25519.PublicKeySize ||
		stationDevice == "" || len(stationPub) != ed25519.PublicKeySize {
		return errors.New("invalid bootstrap or station identity")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin station provisioning: %w", err)
	}
	defer rollback(tx)
	var existingBootstrap, active sql.NullString
	var recovered int
	var stationEvents int
	if err := tx.QueryRow(`SELECT bootstrap, active_writer, recovered,
		(SELECT COUNT(1) FROM events WHERE device=?)
		FROM log_config`, stationDevice).Scan(&existingBootstrap, &active, &recovered, &stationEvents); err != nil {
		return fmt.Errorf("read station config: %w", err)
	}
	if recovered != 0 || stationEvents > 0 {
		return fmt.Errorf("station %q already has history; use a fresh identity", stationDevice)
	}
	if existingBootstrap.Valid && existingBootstrap.String != string(bootstrapMain) {
		return fmt.Errorf("bootstrap already set to %q", existingBootstrap.String)
	}
	if active.Valid && active.String != string(stationDevice) {
		return fmt.Errorf("active writer already set to %q", active.String)
	}
	if err := enroll(tx, bootstrapMain, bootstrapPub); err != nil {
		return err
	}
	if err := enroll(tx, stationDevice, stationPub); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE log_config SET bootstrap=?, active_writer=?, initial_writer=NULL", bootstrapMain, stationDevice); err != nil {
		return fmt.Errorf("provision station writer: %w", err)
	}
	return commit(tx)
}

// ActiveWriter returns the currently activated local signing device ID, or empty if none.
func (s *Store) ActiveWriter() (core.DeviceID, error) {
	var active sql.NullString
	if err := s.db.QueryRow("SELECT active_writer FROM log_config").Scan(&active); err != nil {
		return "", fmt.Errorf("read active writer: %w", err)
	}
	return core.DeviceID(active.String), nil
}

// PublicTrust returns the original main table and enrolled verification keys.
func (s *Store) PublicTrust() (core.DeviceID, core.KeyRing, error) {
	tx, err := s.beginRead()
	if err != nil {
		return "", nil, fmt.Errorf("begin public trust read: %w", err)
	}
	defer rollback(tx)
	return publicTrust(tx)
}

func publicTrust(db queryer) (core.DeviceID, core.KeyRing, error) {
	var main core.DeviceID
	if err := db.QueryRow("SELECT COALESCE(bootstrap,'') FROM log_config").Scan(&main); err != nil {
		return "", nil, fmt.Errorf("read bootstrap: %w", err)
	}
	rows, err := db.Query("SELECT device,public_key FROM trust")
	if err != nil {
		return "", nil, fmt.Errorf("read trust: %w", err)
	}
	defer closeRows(rows)
	keys := core.KeyRing{}
	for rows.Next() {
		var device core.DeviceID
		var key []byte
		if err := rows.Scan(&device, &key); err != nil {
			return "", nil, fmt.Errorf("read public key: %w", err)
		}
		keys[device] = key
	}
	if err := rows.Err(); err != nil {
		return "", nil, fmt.Errorf("iterate public keys: %w", err)
	}
	return main, keys, nil
}
