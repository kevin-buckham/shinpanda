//go:build windows

package sync

import (
	"os"
	"strings"

	"golang.org/x/sys/windows"
)

// ScanRemovableDrives performs an on-demand scan of Windows DRIVE_REMOVABLE
// volumes using golang.org/x/sys/windows (pure Go, CGO_ENABLED=0).
func ScanRemovableDrives() ([]USBDrive, error) {
	var drives []USBDrive
	for letter := 'D'; letter <= 'Z'; letter++ {
		root := string(letter) + `:\`
		ptr, err := windows.UTF16PtrFromString(root)
		if err != nil {
			continue
		}
		if windows.GetDriveType(ptr) != windows.DRIVE_REMOVABLE {
			continue
		}
		if _, err := os.Stat(root); err != nil {
			continue
		}
		drives = append(drives, USBDrive{
			Name:  strings.TrimSuffix(root, `\`),
			Path:  root,
			Files: scanDriveFiles(root),
		})
	}
	return drives, nil
}
