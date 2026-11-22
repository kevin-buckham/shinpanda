package storagecheck

import "testing"

func TestParseVMStat(t *testing.T) {
	const sample = "Mach Virtual Memory Statistics: (page size of 16384 bytes)\nPages free: 10.\nPages inactive: 20.\nPages speculative: 4.\n"
	got, err := parseVMStat(sample)
	if err != nil || got != 30*16384 {
		t.Fatalf("vm_stat: %d, %v", got, err)
	}
	if _, err := parseVMStat("Mach Virtual Memory Statistics: (page size of 16384 bytes)\nPages free: 10.\n"); err == nil {
		t.Fatal("accepted missing counts")
	}
}
