//go:build linux

package lora

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"
)

// DiscoverPorts returns candidate Linux WCH CH343 (/dev/serial/by-id/usb-1a86_USB_Single_Serial_*)
// ports specifically so unrelated peripherals (gamepads, FTDI, other 1a86 adapters) are never probed.
func DiscoverPorts() ([]PortInfo, error) {
	matches, _ := filepath.Glob("/dev/serial/by-id/usb-1a86_USB_Single_Serial_*")
	var out []PortInfo
	for _, m := range matches {
		base := filepath.Base(m)
		serial := strings.TrimPrefix(base, "usb-1a86_USB_Single_Serial_")
		serial = strings.TrimSuffix(serial, "-if00")
		target := m
		if resolved, err := filepath.EvalSymlinks(m); err == nil {
			target = resolved
		}
		out = append(out, PortInfo{
			Path:   m,
			Label:  fmt.Sprintf("%s (%s)", base, filepath.Base(target)),
			Serial: serial,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

type unixSerial struct {
	fd       int
	ioMu     sync.RWMutex // RLock protects fd during bounded I/O; Lock serializes Close()
	dlMu     sync.Mutex
	deadline time.Time
	closed   atomic.Bool
}

// OpenSerial opens a Linux serial port in raw 8N1 mode at baud (default 115200).
func OpenSerial(path string, baud int) (SerialPort, error) {
	if baud == 0 {
		baud = 115200
	}
	speed, err := linuxBaud(baud)
	if err != nil {
		return nil, err
	}
	fd, err := unix.Open(path, unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s (ensure your user is in the dialout group): %w", path, err)
	}
	t, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("tcgetattr %s: %w", path, err)
	}
	t.Iflag = 0
	t.Oflag = 0
	t.Cflag = unix.CS8 | unix.CREAD | unix.CLOCAL | speed
	t.Lflag = 0
	t.Ispeed = speed
	t.Ospeed = speed
	t.Cc[unix.VMIN] = 0
	t.Cc[unix.VTIME] = 0
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, t); err != nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("tcsetattr %s: %w", path, err)
	}
	_ = unix.IoctlSetInt(fd, unix.TCFLSH, unix.TCIOFLUSH)
	return &unixSerial{fd: fd}, nil
}

func linuxBaud(baud int) (uint32, error) {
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
