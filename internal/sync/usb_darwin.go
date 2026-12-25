//go:build darwin

package sync

import (
	"os"
	"path/filepath"
	"strings"
)

// ScanRemovableDrives performs an on-demand scan of mounted volumes under
// /Volumes (excluding the root filesystem and Time Machine volumes).
// No background watchers run, avoiding macOS startup permission prompts.
func ScanRemovableDrives() ([]USBDrive, error) {
	entries, err := os.ReadDir("/Volumes")
	if err != nil {
		return nil, nil
	}
	rootInfo, _ := os.Stat("/")
	var drives []USBDrive
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") || strings.EqualFold(name, "Macintosh HD") || strings.Contains(strings.ToLower(name), "timemachine") {
			continue
		}
		full := filepath.Join("/Volumes", name)
		fi, err := os.Stat(full)
		if err != nil || !fi.IsDir() {
			continue
		}
		if rootInfo != nil && os.SameFile(fi, rootInfo) {
			continue
		}
		drives = append(drives, USBDrive{
			Name:  name,
			Path:  full,
			Files: scanDriveFiles(full),
		})
	}
	return drives, nil
}
