//go:build !linux && !darwin && !windows

package store

import (
	"errors"
	"os"
)

func publishBackup(path, dest string) error {
	return os.Link(path, dest)
}

func syncBackupDir(dir string) error {
	f, err := os.Open(dir) // #nosec G304 -- dir is the parent of the operator-selected backup destination.
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}
