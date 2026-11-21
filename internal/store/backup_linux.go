package store

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func publishBackup(path, dest string) error {
	err := unix.Renameat2(unix.AT_FDCWD, path, unix.AT_FDCWD, dest, unix.RENAME_NOREPLACE)
	if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EINVAL) || errors.Is(err, unix.EOPNOTSUPP) {
		return os.Link(path, dest)
	}
	return err
}
