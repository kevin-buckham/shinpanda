//go:build darwin || linux

package storagecheck

import (
	"os"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestSaveWarning(t *testing.T) {
	for _, tc := range []struct {
		err  error
		part string
	}{
		{unix.ENOSPC, "ran out of space"},
		{unix.EDQUOT, "ran out of space"},
		{unix.EROFS, "does not allow writes"},
		{unix.EACCES, "does not allow writes"},
		{unix.EIO, "Could not finish"},
	} {
		t.Run(tc.err.Error(), func(t *testing.T) {
			got := saveWarning(&os.PathError{Op: "write", Path: "probe", Err: tc.err})
			if !strings.Contains(got, tc.part) {
				t.Fatalf("warning = %q", got)
			}
		})
	}
}
