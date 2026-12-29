package lora

import (
	"io"
	"time"
)

// SerialPort is a pure-Go (CGO_ENABLED=0) raw serial port handle supporting
// deadline-bounded reads for AT probing and COBS framing.
type SerialPort interface {
	io.ReadWriteCloser
	SetReadDeadline(t time.Time) error
}

// PortInfo describes a candidate Waveshare USB-TO-LoRa (WCH CH343) serial port.
type PortInfo struct {
	Path   string
	Label  string
	Serial string
}
