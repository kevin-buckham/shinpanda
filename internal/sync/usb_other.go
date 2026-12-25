//go:build !darwin && !linux && !windows

package sync

// ScanRemovableDrives is a no-op fallback on unsupported platforms (users can
// still import/export .ktpack and .shinpanda-enroll files via the file picker).
func ScanRemovableDrives() ([]USBDrive, error) {
	return nil, nil
}
