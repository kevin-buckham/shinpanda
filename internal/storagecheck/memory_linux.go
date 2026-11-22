package storagecheck

import (
	"fmt"
	"os"
	"strings"
)

func availableMemory() (uint64, error) {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, err
	}
	for line := range strings.Lines(string(data)) {
		if strings.HasPrefix(line, "MemAvailable:") {
			var kib uint64
			_, err := fmt.Sscanf(line, "MemAvailable: %d kB", &kib)
			return kib * 1024, err
		}
	}
	return 0, fmt.Errorf("missing MemAvailable in /proc/meminfo")
}
