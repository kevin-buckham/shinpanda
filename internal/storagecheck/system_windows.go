package storagecheck

import (
	"errors"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

func availableSpace(dir string) (uint64, error) {
	path, err := filepath.Abs(dir)
	if err != nil {
		return 0, err
	}
	ptr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var available uint64
	err = windows.GetDiskFreeSpaceEx(ptr, &available, nil, nil)
	return available, err
}

var memoryStatus = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")

func availableMemory() (uint64, error) {
	// MEMORYSTATUSEX layout from sysinfoapi.h.
	var stat struct {
		Length, MemoryLoad                                                                                   uint32
		TotalPhys, AvailPhys, TotalPageFile, AvailPageFile, TotalVirtual, AvailVirtual, AvailExtendedVirtual uint64
	}
	stat.Length = uint32(unsafe.Sizeof(stat))
	ok, _, err := memoryStatus.Call(uintptr(unsafe.Pointer(&stat)))
	if ok == 0 {
		return 0, err
	}
	return stat.AvailPhys, nil
}

func diskFull(err error) bool {
	return errors.Is(err, windows.ERROR_DISK_FULL) || errors.Is(err, windows.ERROR_HANDLE_DISK_FULL)
}
func readOnly(err error) bool { return errors.Is(err, windows.ERROR_WRITE_PROTECT) }
