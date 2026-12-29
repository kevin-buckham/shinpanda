//go:build darwin

package lora

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"
)

// DiscoverPorts returns macOS Waveshare USB-TO-LoRa (WCH CH343: VID 0x1A86 /
// PID 0x55D3) serial ports without listing unrelated USB modems or Arduinos.
func DiscoverPorts() ([]PortInfo, error) {
	// Fail closed: require positive WCH CH343 VID/PID confirmation from IOKit so
	// unrelated cu.usbmodem* devices are never auto-listed or probed on ioreg failure.
	ch343Serials := darwinCH343Serials()
	if len(ch343Serials) == 0 {
		return nil, nil
	}
	patterns := []string{"/dev/cu.usbmodem*", "/dev/cu.wchusbserial*"}
	seen := map[string]bool{}
	var out []PortInfo
	for _, pat := range patterns {
		matches, _ := filepath.Glob(pat)
		for _, m := range matches {
			if seen[m] {
				continue
			}
			seen[m] = true
			base := filepath.Base(m)
			serial := strings.TrimPrefix(base, "cu.usbmodem")
			serial = strings.TrimPrefix(serial, "cu.wchusbserial")
			if !matchesCH343Serial(serial, ch343Serials) {
				continue
			}
			out = append(out, PortInfo{
				Path:   m,
				Label:  base,
				Serial: serial,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

// darwinCH343Serials parses macOS IOKit USB host device descriptors for WCH CH343
// dongles (idVendor == 6790 [0x1A86], idProduct == 21971 [0x55D3]).
func darwinCH343Serials() map[string]bool {
	raw, err := exec.Command("/usr/sbin/ioreg", "-r", "-c", "IOUSBHostDevice", "-l").Output()
	if err != nil {
		return nil
	}
	out := map[string]bool{}
	var hasVID, hasPID bool
	var serial string
	flush := func() {
		if hasVID && hasPID && serial != "" {
			out[serial] = true
		}
		hasVID, hasPID, serial = false, false, ""
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.Contains(line, "+-o ") {
			flush()
			continue
		}
		if strings.Contains(line, `"idVendor" = 6790`) {
			hasVID = true
		} else if strings.Contains(line, `"idProduct" = 21971`) {
			hasPID = true
		} else if strings.Contains(line, `"USB Serial Number" = "`) {
			if _, after, ok := strings.Cut(line, `"USB Serial Number" = "`); ok {
				if val, _, ok2 := strings.Cut(after, `"`); ok2 {
					serial = strings.TrimSpace(val)
				}
			}
		}
	}
	flush()
	return out
}

func matchesCH343Serial(portSuffix string, serials map[string]bool) bool {
	for s := range serials {
		if portSuffix == s || strings.HasPrefix(portSuffix, s) {
			return true
		}
	}
	return false
}

type unixSerial struct {
	fd       int
	ioMu     sync.RWMutex // RLock protects fd during bounded I/O; Lock serializes Close()
	dlMu     sync.Mutex
	deadline time.Time
	closed   atomic.Bool
}

// OpenSerial opens a macOS serial port in raw 8N1 mode at baud (default 115200).
func OpenSerial(path string, baud int) (SerialPort, error) {
	if baud == 0 {
		baud = 115200
	}
	speed, err := darwinBaud(baud)
	if err != nil {
		return nil, err
	}
	fd, err := unix.Open(path, unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	t, err := unix.IoctlGetTermios(fd, unix.TIOCGETA)
	if err != nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("tcgetattr %s: %w", path, err)
	}
	t.Iflag = 0
	t.Oflag = 0
	t.Cflag = unix.CS8 | unix.CREAD | unix.CLOCAL
	t.Lflag = 0
	t.Ispeed = speed
	t.Ospeed = speed
	t.Cc[unix.VMIN] = 0
	t.Cc[unix.VTIME] = 0
	if err := unix.IoctlSetTermios(fd, unix.TIOCSETA, t); err != nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("tcsetattr %s: %w", path, err)
	}
	_ = unix.IoctlSetInt(fd, unix.TIOCFLUSH, 0)
	return &unixSerial{fd: fd}, nil
}

func darwinBaud(baud int) (uint64, error) {
	switch baud {
	case 9600:
		return unix.B9600, nil
	case 19200:
		return unix.B19200, nil
	case 38400:
		return unix.B38400, nil
	case 57600:
		return unix.B57600, nil
	case 115200:
		return unix.B115200, nil
	default:
		return 0, fmt.Errorf("unsupported baud rate %d", baud)
	}
}

func (s *unixSerial) SetReadDeadline(t time.Time) error {
	s.dlMu.Lock()
	s.deadline = t
	s.dlMu.Unlock()
	return nil
}

func (s *unixSerial) Read(p []byte) (int, error) {
	for {
		if s.closed.Load() {
			return 0, os.ErrClosed
		}
		s.dlMu.Lock()
		dl := s.deadline
		s.dlMu.Unlock()
		sliceMs := 80
		if !dl.IsZero() {
			rem := time.Until(dl)
			if rem <= 0 {
				return 0, timeoutError{}
			}
			if ms := int(rem.Milliseconds()); ms < sliceMs {
				sliceMs = max(1, ms)
			}
		}

		s.ioMu.RLock()
		if s.closed.Load() {
			s.ioMu.RUnlock()
			return 0, os.ErrClosed
		}
		fds := []unix.PollFd{{Fd: int32(s.fd), Events: unix.POLLIN}}
		n, err := unix.Poll(fds, sliceMs)
		if err != nil {
			s.ioMu.RUnlock()
			if errors.Is(err, unix.EINTR) {
				continue
			}
			return 0, err
		}
		if n == 0 {
			s.ioMu.RUnlock()
			if !dl.IsZero() && time.Now().After(dl) {
				return 0, timeoutError{}
			}
			continue
		}
		rn, rerr := unix.Read(s.fd, p)
		s.ioMu.RUnlock()
		if rerr != nil {
			if errors.Is(rerr, unix.EAGAIN) || errors.Is(rerr, unix.EWOULDBLOCK) || errors.Is(rerr, unix.EINTR) {
				continue
			}
			return 0, rerr
		}
		return rn, nil
	}
}

func (s *unixSerial) Write(p []byte) (int, error) {
	deadline := time.Now().Add(2 * time.Second)
	total := 0
	for total < len(p) {
		if s.closed.Load() {
			return total, os.ErrClosed
		}
		s.ioMu.RLock()
		if s.closed.Load() {
			s.ioMu.RUnlock()
			return total, os.ErrClosed
		}
		n, err := unix.Write(s.fd, p[total:])
		s.ioMu.RUnlock()
		if err != nil {
			if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EINTR) {
				if time.Now().After(deadline) {
					return total, timeoutError{}
				}
				time.Sleep(5 * time.Millisecond)
				continue
			}
			return total, err
		}
		total += n
	}
	return total, nil
}

func (s *unixSerial) Close() error {
	if s.closed.Swap(true) {
		return nil
	}
	// Wait for any bounded in-flight Read/Write to release RLock before closing fd
	// so the OS can never reuse the descriptor under an active syscall.
	s.ioMu.Lock()
	defer s.ioMu.Unlock()
	return unix.Close(s.fd)
}
