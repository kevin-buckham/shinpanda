//go:build linux

package sync

import (
	"os"
	"path/filepath"
	"strings"
)

// ScanRemovableDrives performs an on-demand scan of standard Linux desktop
// removable mount locations (/media/<user>, /run/media/<user>, /mnt).
func ScanRemovableDrives() ([]USBDrive, error) {
	user := os.Getenv("USER")
	roots := []string{"/mnt"}
	if user != "" {
		roots = append([]string{
			filepath.Join("/run/media", user),
			filepath.Join("/media", user),
		}, roots...)
	}
	seen := map[string]bool{}
	var drives []USBDrive
	for _, base := range roots {
		entries, err := os.ReadDir(base)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
				continue
			}
			full := filepath.Join(base, entry.Name())
			if seen[full] {
				continue
			}
			seen[full] = true
			drives = append(drives, USBDrive{
				Name:  entry.Name(),
				Path:  full,
				Files: scanDriveFiles(full),
			})
		}
	}
	return drives, nil
}
