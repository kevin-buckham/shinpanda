package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Backup writes a SQLite snapshot and publishes it at a new destination.
func (s *Store) Backup(dest string) error {
	return writeBackup(dest, func(path string) error {
		if _, err := s.db.Exec("VACUUM INTO ?", path); err != nil {
			return fmt.Errorf("write SQLite snapshot: %w", err)
		}
		// VACUUM INTO produces a standalone database. Disable local writing on
		// that snapshot using a rollback journal before publishing the file.
		uri, err := databaseURI(path)
		if err != nil {
			return err
		}
		uri.RawQuery = ""
		db, err := sql.Open("sqlite", uri.String())
		if err != nil {
			return fmt.Errorf("open recovery snapshot: %w", err)
		}
		_, err = db.Exec("PRAGMA journal_mode=DELETE; PRAGMA synchronous=FULL; UPDATE log_config SET active_writer=NULL, initial_writer=NULL, recovered=1")
		if err = errors.Join(err, db.Close()); err != nil {
			return fmt.Errorf("seal recovery snapshot: %w", err)
		}
		return nil
	})
}

func writeBackup(dest string, write func(string) error) (result error) {
	if dest == "" {
		return errors.New("backup destination is empty")
	}
	absolute, err := filepath.Abs(dest)
	if err != nil {
		return fmt.Errorf("resolve backup destination: %w", err)
	}
	if _, err := os.Lstat(absolute); !errors.Is(err, os.ErrNotExist) {
		if err == nil {
			err = os.ErrExist
		}
		return fmt.Errorf("check backup destination: %w", err)
	}
	file, err := os.CreateTemp(filepath.Dir(absolute), ".shinpanda-backup-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary backup: %w", err)
	}
	path := file.Name()
	defer func() {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			result = errors.Join(result, fmt.Errorf("remove temporary backup: %w", err))
		}
	}()
	if err := file.Close(); err != nil {
		return fmt.Errorf("close temporary backup before writing: %w", err)
	}
	if err := write(path); err != nil {
		return err
	}

	// Open for writing because Windows requires write access to flush a file.
	file, err = os.OpenFile(path, os.O_WRONLY, 0) // #nosec G304 -- The path comes from os.CreateTemp above.
	if err != nil {
		return fmt.Errorf("open snapshot for sync: %w", err)
	}
	if err := errors.Join(file.Sync(), file.Close()); err != nil {
		return fmt.Errorf("sync and close snapshot: %w", err)
	}
	if err := publishBackup(path, absolute); err != nil {
		return fmt.Errorf("publish backup: %w", err)
	}
	if err := syncBackupDir(filepath.Dir(absolute)); err != nil {
		return fmt.Errorf("sync backup directory: %w", err)
	}
	return nil
}
