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

const schemaV3 = `
ALTER TABLE events ADD COLUMN request_id TEXT;
ALTER TABLE events ADD COLUMN request_digest BLOB;
CREATE INDEX event_requests ON events(request_id) WHERE request_id IS NOT NULL;
PRAGMA user_version = 3;
`

// The signed inputs and derived rows have distinct revisions so a different
// connection, a restored backup, or a newly enrolled key cannot bypass replay.
const schemaV4 = `
CREATE TABLE bout_projection (id INTEGER PRIMARY KEY CHECK(id=1), revision INTEGER NOT NULL, saved INTEGER NOT NULL);
INSERT INTO bout_projection VALUES(1,0,-1);
CREATE TABLE current_bouts (bout_id TEXT PRIMARY KEY, match_json BLOB NOT NULL);
CREATE TRIGGER bout_bootstrap_changed AFTER UPDATE OF bootstrap ON log_config
WHEN NEW.bootstrap IS NOT OLD.bootstrap
BEGIN UPDATE bout_projection SET revision=revision+1 WHERE id=1; END;
PRAGMA user_version = 4;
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
		fallthrough
	case 2:
		if _, err := tx.Exec(schemaV3); err != nil {
			return fmt.Errorf("create signed receipt columns: %w", err)
		}
		fallthrough
	case 3:
		if _, err := tx.Exec(schemaV4); err != nil {
			return fmt.Errorf("create current bout schema: %w", err)
		}
		for _, table := range []string{"events", "trust"} {
			for _, action := range []string{"INSERT", "UPDATE", "DELETE"} {
				query := fmt.Sprintf("CREATE TRIGGER bout_%s_%s AFTER %s ON %s BEGIN UPDATE bout_projection SET revision=revision+1 WHERE id=1; END", table, action, action, table) // #nosec G201 -- both identifiers come from the fixed migration lists above.
				if _, err := tx.Exec(query); err != nil {
					return fmt.Errorf("create bout invalidation trigger: %w", err)
				}
			}
		}
	case 4:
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
