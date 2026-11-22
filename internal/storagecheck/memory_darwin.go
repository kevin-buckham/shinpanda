package storagecheck

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func availableMemory() (uint64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	data, err := exec.CommandContext(ctx, "/usr/bin/vm_stat").Output()
	if err != nil {
		return 0, err
	}
	return parseVMStat(string(data))
}

// Approximate memory available to apps using reported free and inactive pages.
// Do not add speculative pages separately as free-page accounting can overlap.
func parseVMStat(data string) (uint64, error) {
	header, rows, _ := strings.Cut(data, "\n")
	var size uint64
	if _, err := fmt.Sscanf(header, "Mach Virtual Memory Statistics: (page size of %d bytes)", &size); err != nil {
		return 0, err
	}
	var total uint64
	seen := 0
	for line := range strings.Lines(rows) {
		name, value, _ := strings.Cut(line, ":")
		switch name {
		case "Pages free", "Pages inactive":
			count, err := strconv.ParseUint(strings.TrimSuffix(strings.TrimSpace(value), "."), 10, 64)
			if err != nil {
				return 0, err
			}
			total += count
			seen++
		}
	}
	if size == 0 || seen != 2 {
		return 0, fmt.Errorf("incomplete vm_stat output")
	}
	return total * size, nil
}
