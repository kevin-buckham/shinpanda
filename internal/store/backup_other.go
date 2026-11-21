//go:build !linux && !darwin && !windows

package store

import "os"

func publishBackup(path, dest string) error {
	return os.Link(path, dest)
}
