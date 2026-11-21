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
