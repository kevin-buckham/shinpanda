//go:build windows

package lora

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// DiscoverPorts returns active Windows Waveshare USB-TO-LoRa (WCH CH343:
// VID_1A86&PID_55D3) COM ports by intersecting HKLM\HARDWARE\DEVICEMAP\SERIALCOMM
// with HKLM\SYSTEM\CurrentControlSet\Enum\USB\VID_1A86&PID_55D3*.
// Fails closed (returns nil, nil) if registry queries fail so unrelated COM ports
// are never auto-listed or probed; SyncPanel falls back to manual COMx entry.
func DiscoverPorts() ([]PortInfo, error) {
	active := readWindowsActiveSerialPorts()
	if len(active) == 0 {
		return nil, nil
	}
	enumEntries := readWindowsCH343EnumPorts()
	if len(enumEntries) == 0 {
		return nil, nil
	}
	return filterWindowsCH343Ports(active, enumEntries), nil
}

func readWindowsActiveSerialPorts() map[string]string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DEVICEMAP\SERIALCOMM`, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()

	names, err := k.ReadValueNames(0)
	if err != nil || len(names) == 0 {
		return nil
	}
	out := make(map[string]string, len(names))
	for _, name := range names {
		val, _, err := k.GetStringValue(name)
		if err != nil {
			continue
		}
		if com := strings.TrimSpace(val); com != "" {
			out[name] = com
		}
	}
	return out
}

func readWindowsCH343EnumPorts() []winUSBEnumPort {
	usbKey, err := registry.OpenKey(
		registry.LOCAL_MACHINE,
		`SYSTEM\CurrentControlSet\Enum\USB`,
		registry.ENUMERATE_SUB_KEYS,
	)
	if err != nil {
		return nil
	}
	defer usbKey.Close()

	hwKeys, err := usbKey.ReadSubKeyNames(0)
	if err != nil {
		return nil
	}
	var out []winUSBEnumPort
	for _, hw := range hwKeys {
		if !isWindowsCH343HardwareKey(hw) {
			continue
		}
		hwSub, err := registry.OpenKey(usbKey, hw, registry.ENUMERATE_SUB_KEYS)
		if err != nil {
			continue
		}
		instances, err := hwSub.ReadSubKeyNames(0)
		if err != nil {
			hwSub.Close()
			continue
		}
		for _, inst := range instances {
			dp, err := registry.OpenKey(hwSub, inst+`\Device Parameters`, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			portName, _, err := dp.GetStringValue("PortName")
			dp.Close()
			if err != nil || strings.TrimSpace(portName) == "" {
				continue
			}
			out = append(out, winUSBEnumPort{
				HardwareKey: hw,
				Instance:    inst,
				PortName:    portName,
			})
		}
		hwSub.Close()
	}
	return out
}

type winDCB struct {
	DCBlength  uint32
	BaudRate   uint32
	Flags      uint32
	wReserved  uint16
	XonLim     uint16
	XoffLim    uint16
	ByteSize   byte
	Parity     byte
	StopBits   byte
	XonChar    byte
	XoffChar   byte
	ErrorChar  byte
	EofChar    byte
	EvtChar    byte
	wReserved1 uint16
}

type winCommTimeouts struct {
	ReadIntervalTimeout         uint32
	ReadTotalTimeoutMultiplier  uint32
	ReadTotalTimeoutConstant    uint32
	WriteTotalTimeoutMultiplier uint32
	WriteTotalTimeoutConstant   uint32
}

var (
	kernel32        = windows.NewLazySystemDLL("kernel32.dll")
	procGetComm     = kernel32.NewProc("GetCommState")
	procSetComm     = kernel32.NewProc("SetCommState")
	procSetTimeouts = kernel32.NewProc("SetCommTimeouts")
	procPurgeComm   = kernel32.NewProc("PurgeComm")
)

type winSerial struct {
	h        windows.Handle
	ioMu     sync.RWMutex // RLock protects handle during bounded I/O; Lock serializes Close()
	dlMu     sync.Mutex
	deadline time.Time
	closed   atomic.Bool
}

// OpenSerial opens a Windows COM port in raw 8N1 mode at baud (default 115200).
func OpenSerial(path string, baud int) (SerialPort, error) {
	if baud == 0 {
		baud = 115200
	}
	devPath := path
	if !strings.HasPrefix(devPath, `\\.\`) {
		devPath = `\\.\` + devPath
	}
	p16, err := windows.UTF16PtrFromString(devPath)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p16, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	var dcb winDCB
	dcb.DCBlength = uint32(unsafe.Sizeof(dcb))
	if r, _, e := procGetComm.Call(uintptr(h), uintptr(unsafe.Pointer(&dcb))); r == 0 {
		_ = windows.CloseHandle(h)
		return nil, fmt.Errorf("GetCommState %s: %w", path, e)
	}
	dcb.BaudRate = uint32(baud)
	dcb.ByteSize = 8
	dcb.Parity = 0
	dcb.StopBits = 0
	dcb.Flags = 0x0001 // fBinary=1, no flow control
	if r, _, e := procSetComm.Call(uintptr(h), uintptr(unsafe.Pointer(&dcb))); r == 0 {
		_ = windows.CloseHandle(h)
		return nil, fmt.Errorf("SetCommState %s: %w", path, e)
	}
	to := winCommTimeouts{
		ReadIntervalTimeout:         10,
		ReadTotalTimeoutConstant:    50,
		WriteTotalTimeoutMultiplier: 5,
		WriteTotalTimeoutConstant:   2000,
	}
	if r, _, e := procSetTimeouts.Call(uintptr(h), uintptr(unsafe.Pointer(&to))); r == 0 {
		_ = windows.CloseHandle(h)
		return nil, fmt.Errorf("SetCommTimeouts %s: %w", path, e)
	}
	_, _, _ = procPurgeComm.Call(uintptr(h), 0x000F)
	return &winSerial{h: h}, nil
}

func (s *winSerial) SetReadDeadline(t time.Time) error {
	s.dlMu.Lock()
	s.deadline = t
	s.dlMu.Unlock()
	return nil
}

func (s *winSerial) Read(p []byte) (int, error) {
	for {
		if s.closed.Load() {
			return 0, os.ErrClosed
		}
		s.dlMu.Lock()
		dl := s.deadline
		s.dlMu.Unlock()
		if !dl.IsZero() && time.Now().After(dl) {
			return 0, timeoutError{}
		}
		s.ioMu.RLock()
		if s.closed.Load() {
			s.ioMu.RUnlock()
			return 0, os.ErrClosed
		}
		var n uint32
		err := windows.ReadFile(s.h, p, &n, nil)
		s.ioMu.RUnlock()
		if err != nil {
			return 0, err
		}
		if n > 0 {
			return int(n), nil
		}
		if !dl.IsZero() && time.Now().After(dl) {
			return 0, timeoutError{}
		}
	}
}

func (s *winSerial) Write(p []byte) (int, error) {
	if s.closed.Load() {
		return 0, os.ErrClosed
	}
	s.ioMu.RLock()
	defer s.ioMu.RUnlock()
	if s.closed.Load() {
		return 0, os.ErrClosed
	}
	var n uint32
	if err := windows.WriteFile(s.h, p, &n, nil); err != nil {
		return int(n), err
	}
	return int(n), nil
}

func (s *winSerial) Close() error {
	if s.closed.Swap(true) {
		return nil
	}
	s.ioMu.Lock()
	defer s.ioMu.Unlock()
	return windows.CloseHandle(s.h)
}
