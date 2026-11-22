//go:build darwin || linux

package storagecheck

import (
	"errors"
	"golang.org/x/sys/unix"
)

func availableSpace(dir string) (uint64, error) {
	var stat unix.Statfs_t
	if err := unix.Statfs(dir, &stat); err != nil {
		return 0, err
	}
	return uint64(stat.Bavail) * uint64(stat.Bsize), nil
}

func diskFull(err error) bool { return errors.Is(err, unix.ENOSPC) || errors.Is(err, unix.EDQUOT) }
func readOnly(err error) bool { return errors.Is(err, unix.EROFS) }
