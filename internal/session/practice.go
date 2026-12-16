package session

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/kevin-buckham/shinpanda/internal/core"
)

// OpenPractice opens the existing Practice Mode sandbox session, or creates/resets
// a fresh sandbox preloaded with fictional competitors, draws, and one completed bout.
func (s *Service) OpenPractice(requestID string, reset bool) (View, error) {
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return View{}, validationError("missing request ID")
	}
	s.practiceMu.Lock()
	defer s.practiceMu.Unlock()

	createReq := "practice-create/" + requestID
	var existingID string
	err := func() error {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.closed {
			return errors.New("session service is closed")
		}
		// Idempotent replay: if this exact requestID already created a healthy practice
		// sandbox (even with reset=true), reuse it instead of wiping and regenerating.
		var sameReqID string
		err := s.catalog.QueryRow("SELECT id FROM sessions WHERE practice=1 AND request=? LIMIT 1", createReq).Scan(&sameReqID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if sameReqID != "" {
			existingID = sameReqID
			return nil
		}

		var id string
		err = s.catalog.QueryRow("SELECT id FROM sessions WHERE practice=1 ORDER BY rowid DESC LIMIT 1").Scan(&id)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if id != "" && !reset {
			existingID = id
			return nil
		}
		if id != "" && reset {
			if err := s.deletePracticeSessionsLocked(); err != nil {
				return err
			}
		}
		return nil
	}()
	if err != nil {
		return View{}, err
	}
	if existingID != "" {
		if v, err := s.Get(existingID); err == nil {
			return v, nil
		}
		// If the existing practice sandbox file was damaged/removed, recreate it cleanly.
		s.mu.Lock()
		_ = s.deletePracticeSessionsLocked()
		s.mu.Unlock()
	}

	cleanupPartial := func() {
		s.mu.Lock()
		_ = s.deletePracticeSessionsLocked()
		s.mu.Unlock()
	}

	v, err := s.CreateWithOptions(createReq, CreateOptions{
		Name:              "Practice Mode · Club Sandbox",
		Mode:              "practice",
		Practice:          true,
		AttributionPolicy: core.AttributionNone,
	})
	if err != nil {
		return View{}, err
	}
	id := v.ID
	if _, err := s.Prepare(id, "register", "practice-juniors/"+requestID, "", PreparationCommand{
		Group: "Juniors",
		Dojo:  "UVIC",
		Names: []string{"Hana Sato", "Leo Park", "Maya Chen", "Noah Patel"},
	}); err != nil {
		cleanupPartial()
		return View{}, err
	}
	if _, err := s.Prepare(id, "register", "practice-adults/"+requestID, "", PreparationCommand{
		Group: "Adults",
		Dojo:  "RNB",
		Names: []string{"Kenji Mori", "Clara Vance", "Sora Tanaka", "Devon Brooks"},
	}); err != nil {
		cleanupPartial()
		return View{}, err
	}
	if _, err := s.Prepare(id, "prepare", "practice-draw-juniors/"+requestID, "", PreparationCommand{
		Group:  "Juniors",
		Format: "round-robin",
	}); err != nil {
		cleanupPartial()
		return View{}, err
	}
	v, err = s.Prepare(id, "prepare", "practice-draw-adults/"+requestID, "", PreparationCommand{
		Group:  "Adults",
		Format: "opening-split",
	})
	if err != nil {
		cleanupPartial()
		return View{}, err
	}
	// Complete one sample bout so Results, Corrections, and Pool Standings have live examples.
	for _, row := range v.Queue {
		if row.Group == "Juniors" && row.Ready {
			if _, err := s.StartScheduledWithOptions(id, "practice-call/"+requestID, string(row.ID), string(row.RedID), string(row.WhiteID), false); err != nil {
				cleanupPartial()
				return View{}, err
			}
			if _, err := s.Mark(id, "practice-m1/"+requestID, string(row.ID), "red", "men", "Practice Guide"); err != nil {
				cleanupPartial()
				return View{}, err
			}
			if _, err := s.Mark(id, "practice-m2/"+requestID, string(row.ID), "red", "kote", "Practice Guide"); err != nil {
				cleanupPartial()
				return View{}, err
			}
			v, err = s.Confirm(id, "practice-end/"+requestID, string(row.ID), "red", "Practice Guide")
			if err != nil {
				cleanupPartial()
				return View{}, err
			}
			break
		}
	}
	return v, nil
}

func (s *Service) deletePracticeSessionsLocked() error {
	rows, err := s.catalog.Query("SELECT id FROM sessions WHERE practice=1")
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, id := range ids {
		if l, ok := s.logs[id]; ok {
			_ = l.db.Close()
			delete(s.logs, id)
		}
		if idx := slices.Index(s.lru, id); idx >= 0 {
			s.lru = slices.Delete(s.lru, idx, idx+1)
		}
		for _, suffix := range []string{".sqlite", ".sqlite-wal", ".sqlite-shm"} {
			_ = os.Remove(filepath.Join(s.dir, id+suffix))
		}
	}
	tx, err := s.catalog.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, id := range ids {
		if _, err := tx.Exec("DELETE FROM summaries WHERE id=?", id); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM sessions WHERE id=?", id); err != nil {
			return err
		}
	}
	return tx.Commit()
}
