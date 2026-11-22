// Package storagecheck measures the laptop and the selected data folder at startup.
package storagecheck

import (
	"context"
	"errors"
	"os"
	"time"
)

// Report contains measurements and advisory messages suitable for volunteers.
// An unavailable measurement is nil. Each sample times one write and its sync.
type Report struct {
	AvailableMemoryBytes *uint64
	AvailableBytes       *uint64
	WriteSyncBytes       int
	WriteSyncSamples     []time.Duration
	Warnings             []string
}

// Check probes an existing data folder without touching session files.
func Check(ctx context.Context, dir string) Report {
	r := Report{WriteSyncBytes: 4096}
	if n, err := availableMemory(); err == nil {
		r.AvailableMemoryBytes = &n
	} else {
		r.Warnings = append(r.Warnings, "Could not check available memory.")
	}
	if n, err := availableSpace(dir); err == nil {
		r.AvailableBytes = &n
	} else {
		r.Warnings = append(r.Warnings, "Could not check free space in the data folder.")
	}
	if ctx.Err() == nil {
		r.sampleWrites(ctx, dir)
	}
	r.addAdvisories()
	return r
}

func (r *Report) sampleWrites(ctx context.Context, dir string) {
	if dir == "" {
		r.Warnings = append(r.Warnings, "No data folder was selected for the test save.")
		return
	}
	file, err := os.CreateTemp(dir, ".shinpanda-check-*")
	if err != nil {
		r.Warnings = append(r.Warnings, saveWarning(err))
		return
	}
	defer func() {
		if err := file.Close(); err != nil {
			r.Warnings = append(r.Warnings, "Could not close the test file after saving.")
		}
		if err := os.Remove(file.Name()); err != nil {
			r.Warnings = append(r.Warnings, "Could not remove the temporary test file from the data folder.")
		}
	}()
	data := make([]byte, r.WriteSyncBytes)
	slow := 0
	for range 3 {
		if ctx.Err() != nil {
			return
		}
		start := time.Now()
		if _, err := file.Write(data); err != nil {
			r.Warnings = append(r.Warnings, saveWarning(err))
			return
		}
		if err := file.Sync(); err != nil {
			r.Warnings = append(r.Warnings, saveWarning(err))
			return
		}
		elapsed := time.Since(start)
		r.WriteSyncSamples = append(r.WriteSyncSamples, elapsed)
		if elapsed >= slowSave {
			slow++
			if slow == 2 {
				return
			}
		}
	}
}

const slowSave = 250 * time.Millisecond

func (r *Report) addAdvisories() {
	if r.AvailableMemoryBytes != nil && *r.AvailableMemoryBytes < 256<<20 {
		r.Warnings = append(r.Warnings, "Available memory is low. Close unused apps before the session.")
	}
	if r.AvailableBytes != nil && *r.AvailableBytes < 1<<30 {
		r.Warnings = append(r.Warnings, "The data folder has less than 1 GiB free. Make room for the session and its backups.")
	}
	slow := 0
	for _, sample := range r.WriteSyncSamples {
		if sample >= slowSave {
			slow++
		}
	}
	if slow >= 2 {
		r.Warnings = append(r.Warnings, "Several small test saves took a quarter of a second or longer. Saving scores here may feel slow.")
	}
}

func saveWarning(err error) string {
	switch {
	case diskFull(err):
		return "The test save ran out of space. Make room on the drive that holds the data folder."
	case readOnly(err), errors.Is(err, os.ErrPermission):
		return "The data folder does not allow writes. Choose a folder where you can save files."
	default:
		return "Could not finish a test save in the data folder. Check that you can save files there."
	}
}
