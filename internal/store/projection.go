package store

import (
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/kevin-buckham/shinpanda/internal/core"
)

func projectionRevision(tx *sql.Tx) (int64, int64, error) {
	var revision, saved int64
	err := tx.QueryRow("SELECT revision,saved FROM bout_projection WHERE id=1").Scan(&revision, &saved)
	if err != nil {
		return 0, 0, fmt.Errorf("read bout projection revision: %w", err)
	}
	return revision, saved, nil
}

// verifiedReducer is called within a consistent database transaction with reducerMu held.
func (s *Store) verifiedReducer(tx *sql.Tx, revision int64, main core.DeviceID, keys core.KeyRing) (*core.WriteReducer, error) {
	if s.reducer != nil && s.revision == revision {
		return s.reducer, nil
	}
	events, err := eventsFrom(tx)
	if err != nil {
		return nil, err
	}
	log, _ := rebuildLog(events, keys)
	s.reducer = core.NewWriteReducer(log, main)
	s.revision = revision
	return s.reducer, nil
}

func saveBouts(tx *sql.Tx, reducer *core.WriteReducer, full bool) error {
	visit := reducer.VisitChangedMatches
	if full {
		if _, err := tx.Exec("DELETE FROM current_bouts"); err != nil {
			return fmt.Errorf("clear current bouts: %w", err)
		}
		visit = reducer.VisitMatches
	}
	err := visit(func(m core.Match) error {
		data, err := json.Marshal(m)
		if err != nil {
			return fmt.Errorf("encode bout %s: %w", m.ID, err)
		}
		_, err = tx.Exec("INSERT INTO current_bouts(bout_id,match_json) VALUES(?,?) ON CONFLICT(bout_id) DO UPDATE SET match_json=excluded.match_json", m.ID, data)
		if err != nil {
			return fmt.Errorf("save bout %s: %w", m.ID, err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE bout_projection SET saved=revision WHERE id=1"); err != nil {
		return fmt.Errorf("mark current bouts saved: %w", err)
	}
	return nil
}

// CurrentBout returns the saved live and official scorecards and result for an
// actual bout. Imports or changed enrollment can alter earlier decisions. The
// first reader after such a change repairs all rows from verified history.
func (s *Store) CurrentBout(id core.EntityID) (core.Match, bool, error) {
	const query = "SELECT p.saved=p.revision,b.match_json FROM bout_projection p LEFT JOIN current_bouts b ON b.bout_id=? WHERE p.id=1"
	var current bool
	var data []byte
	if err := s.db.QueryRow(query, id).Scan(&current, &data); err != nil {
		return core.Match{}, false, fmt.Errorf("read current bout: %w", err)
	}
	if !current {
		// Reread the row in the transaction that repairs it. Another handle
		// may have imported additional events since the initial SELECT.
		var err error
		data, err = s.rebuildCurrentBout(id)
		if err != nil {
			return core.Match{}, false, err
		}
	}
	if data == nil {
		return core.Match{}, false, nil
	}
	var match core.Match
	if err := json.Unmarshal(data, &match); err != nil {
		return core.Match{}, false, fmt.Errorf("decode saved bout %s: %w", id, err)
	}
	return match, true, nil
}

func (s *Store) rebuildCurrentBout(id core.EntityID) ([]byte, error) {
	s.reducerMu.Lock()
	defer s.reducerMu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return nil, fmt.Errorf("begin current bout rebuild: %w", err)
	}
	defer rollback(tx)
	revision, saved, err := projectionRevision(tx)
	if err != nil {
		return nil, err
	}
	if revision != saved {
		main, keys, err := publicTrust(tx)
		if err != nil {
			return nil, err
		}
		reducer, err := s.verifiedReducer(tx, revision, main, keys)
		if err != nil {
			return nil, err
		}
		if err := saveBouts(tx, reducer, true); err != nil {
			return nil, err
		}
	}
	var data []byte
	// A scalar subquery produces NULL for a bout absent from replay.
	if err := tx.QueryRow("SELECT (SELECT match_json FROM current_bouts WHERE bout_id=?)", id).Scan(&data); err != nil {
		return nil, fmt.Errorf("read rebuilt bout: %w", err)
	}
	if err := commit(tx); err != nil {
		return nil, err
	}
	return data, nil
}
