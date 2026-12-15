package store

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func publishBackup(path, dest string) error {
	err := unix.RenameatxNp(unix.AT_FDCWD, path, unix.AT_FDCWD, dest, unix.RENAME_EXCL)
	if errors.Is(err, unix.ENOTSUP) {
		return os.Link(path, dest)
	}
	return err
}

func syncBackupDir(dir string) error {
	f, err := os.Open(dir) // #nosec G304 -- dir is the parent of the operator-selected backup destination.
	if err != nil {
		return err
	}
	syncErr := f.Sync()
	if errors.Is(syncErr, unix.EINVAL) || errors.Is(syncErr, unix.ENOTSUP) || errors.Is(syncErr, unix.EBADF) {
		syncErr = nil
	}
	return errors.Join(syncErr, f.Close())
}
