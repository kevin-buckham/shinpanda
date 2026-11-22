package store

import (
	"database/sql"
	"fmt"
)

const schemaV1 = `
CREATE TABLE IF NOT EXISTS events (
	device      TEXT    NOT NULL,
	seq         INTEGER NOT NULL,
	hlc_wall    INTEGER NOT NULL,
	hlc_logical INTEGER NOT NULL,
	wall_time   INTEGER NOT NULL,
	operator    TEXT    NOT NULL,
	type        TEXT    NOT NULL,
	payload     BLOB    NOT NULL,
	supersedes  TEXT,
	sig         BLOB    NOT NULL,
	PRIMARY KEY (device, seq)
);
CREATE INDEX IF NOT EXISTS events_order ON events (hlc_wall, hlc_logical, device, seq);
PRAGMA user_version = 1;
`

const schemaV2 = `
ALTER TABLE events ADD COLUMN attribution BLOB;
CREATE TABLE trust (device TEXT PRIMARY KEY, public_key BLOB NOT NULL UNIQUE);
CREATE TABLE log_config (id INTEGER PRIMARY KEY CHECK(id=1), bootstrap TEXT, active_writer TEXT, initial_writer TEXT, recovered INTEGER NOT NULL DEFAULT 0);
INSERT INTO log_config (id) VALUES (1);
CREATE TABLE requests (request_id TEXT PRIMARY KEY, digest BLOB NOT NULL, device TEXT NOT NULL, seq INTEGER NOT NULL);
PRAGMA user_version = 2;
`

func initializeSchema(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin schema transaction: %w", err)
	}
	defer rollback(tx)

	var version int
	if err := tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	switch version {
	case 0:
		if _, err := tx.Exec(schemaV1); err != nil {
			return fmt.Errorf("create schema: %w", err)
		}
		fallthrough
	case 1:
		if _, err := tx.Exec(schemaV2); err != nil {
			return fmt.Errorf("create writer schema: %w", err)
		}
		// Version-one files have no record of whether they are a stale backup.
		if version == 1 {
			if _, err := tx.Exec("UPDATE log_config SET recovered=1"); err != nil {
				return fmt.Errorf("mark legacy writer high-water unknown: %w", err)
			}
		}
	case 2:
	default:
		return fmt.Errorf("unsupported schema version %d", version)
	}
	rows, err := tx.Query("SELECT " + eventColumns + " FROM events LIMIT 0")
	if err != nil {
		return fmt.Errorf("check events table: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close schema check: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit schema: %w", err)
	}
	return nil
}
