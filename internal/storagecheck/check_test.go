package storagecheck

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestCheck(t *testing.T) {
	dir := t.TempDir()
	report := Check(context.Background(), dir)
	if report.AvailableMemoryBytes == nil || report.AvailableBytes == nil || (len(report.WriteSyncSamples) < 2 || len(report.WriteSyncSamples) > 3) || report.WriteSyncBytes != 4096 {
		t.Fatalf("incomplete check: %+v", report)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("probe cleanup: %v, %v", entries, err)
	}
	missing := Check(context.Background(), dir+"/absent")
	if missing.AvailableBytes != nil || len(missing.WriteSyncSamples) != 0 || len(missing.Warnings) < 2 {
		t.Fatalf("missing directory: %+v", missing)
	}
}

func TestAdvisories(t *testing.T) {
	for _, tc := range []struct {
		name    string
		free    uint64
		samples []time.Duration
		want    int
	}{
		{"one outlier", 1 << 30, []time.Duration{time.Second, 0, 0}, 0},
		{"low space", 100, nil, 1},
		{"low space and repeated slow saves", 100, []time.Duration{time.Second, 0, time.Second}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := Report{AvailableBytes: &tc.free, WriteSyncSamples: tc.samples}
			r.addAdvisories()
			if len(r.Warnings) != tc.want {
				t.Fatalf("got %v", r.Warnings)
			}
		})
	}
}

func TestLowMemory(t *testing.T) {
	n := uint64(100 << 20)
	r := Report{AvailableMemoryBytes: &n}
	r.addAdvisories()
	if len(r.Warnings) != 1 {
		t.Fatalf("warnings: %v", r.Warnings)
	}
}
