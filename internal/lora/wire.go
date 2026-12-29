package lora

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/kevin-buckham/shinpanda/internal/core"
)

// Wire packet tags inside COBS + CRC16 frames.
const (
	WireTagHello  byte = 0x48 // 'H' — signed ephemeral X25519 HandshakeHello
	WireTagSealed byte = 0x53 // 'S' — AES-256-GCM SealedFrame
)

// MarshalHello serializes a HandshakeHello into a compact binary wire packet
// (~185 bytes for standard UUID + device IDs, fitting inside 1 SX1262 LoRa packet).
func MarshalHello(h HandshakeHello) ([]byte, error) {
	if len(h.TournamentID) > 64 || len(h.Sender) > 64 || len(h.Recipient) > 64 || len(h.Signature) != 64 {
		return nil, errors.New("invalid HandshakeHello field lengths")
	}
	out := make([]byte, 0, 1+3+len(h.TournamentID)+len(h.Sender)+len(h.Recipient)+8+32+64)
	out = append(out, WireTagHello)
	out = append(out, byte(len(h.TournamentID)))
	out = append(out, h.TournamentID...)
	out = append(out, byte(len(h.Sender)))
	out = append(out, h.Sender...)
	out = append(out, byte(len(h.Recipient)))
	out = append(out, h.Recipient...)
	out = append(out, h.SessionNonce[:]...)
	out = append(out, h.EphemeralPub[:]...)
	out = append(out, h.Signature...)
	return out, nil
}

// UnmarshalHello decodes a binary WireTagHello packet.
func UnmarshalHello(b []byte) (HandshakeHello, error) {
	if len(b) < 4 || b[0] != WireTagHello {
		return HandshakeHello{}, errors.New("not a HandshakeHello wire packet")
	}
	pos := 1
	readStr := func() (string, error) {
		if pos >= len(b) {
			return "", errors.New("truncated HandshakeHello string length")
		}
		n := int(b[pos])
		pos++
		if pos+n > len(b) {
			return "", errors.New("truncated HandshakeHello string")
		}
		s := string(b[pos : pos+n])
		pos += n
		return s, nil
	}
	tid, err := readStr()
	if err != nil {
		return HandshakeHello{}, err
	}
	sender, err := readStr()
	if err != nil {
		return HandshakeHello{}, err
	}
	recip, err := readStr()
	if err != nil {
		return HandshakeHello{}, err
	}
	if pos+8+32+64 != len(b) {
		return HandshakeHello{}, fmt.Errorf("unexpected HandshakeHello trailing length %d", len(b)-pos)
	}
	var h HandshakeHello
	h.TournamentID = core.EntityID(tid)
	h.Sender = core.DeviceID(sender)
	h.Recipient = core.DeviceID(recip)
	copy(h.SessionNonce[:], b[pos:pos+8])
	pos += 8
	copy(h.EphemeralPub[:], b[pos:pos+32])
	pos += 32
	h.Signature = append([]byte(nil), b[pos:pos+64]...)
	return h, nil
}

// MarshalSealedFrame serializes a SealedFrame into a compact binary wire packet
// (22-byte header + ciphertext, <= 166 bytes for 128-byte fragment chunks).
func MarshalSealedFrame(f SealedFrame) []byte {
	out := make([]byte, 22+len(f.Ciphertext))
	out[0] = WireTagSealed
	out[1] = f.ProtoVersion
	out[2] = byte(f.Type)
	out[3] = f.Direction
	copy(out[4:8], f.SessionID[:])
	binary.BigEndian.PutUint64(out[8:16], f.Seq)
	binary.BigEndian.PutUint32(out[16:20], f.MsgID)
	out[20] = f.FragIdx
	out[21] = f.FragCount
	copy(out[22:], f.Ciphertext)
	return out
}

// UnmarshalSealedFrame decodes a binary WireTagSealed packet.
func UnmarshalSealedFrame(b []byte) (SealedFrame, error) {
	if len(b) < 22+16 || b[0] != WireTagSealed {
		return SealedFrame{}, errors.New("invalid or truncated SealedFrame wire packet")
	}
	f := SealedFrame{
		ProtoVersion: b[1],
		Type:         FrameType(b[2]),
		Direction:    b[3],
		Seq:          binary.BigEndian.Uint64(b[8:16]),
		MsgID:        binary.BigEndian.Uint32(b[16:20]),
		FragIdx:      b[20],
		FragCount:    b[21],
		Ciphertext:   append([]byte(nil), b[22:]...),
	}
	copy(f.SessionID[:], b[4:8])
	return f, nil
}

// WriteWirePacket wraps a raw wire payload with CRC16 + COBS (with leading +
// trailing 0x00 delimiter so a noisy RF wake-up byte never merges into the frame).
func WriteWirePacket(w io.Writer, body []byte) error {
	cobs := EncodeCOBS(AppendCRC16(body))
	pkt := make([]byte, 1+len(cobs))
	pkt[0] = 0x00 // leading sync delimiter
	copy(pkt[1:], cobs)
	_, err := w.Write(pkt)
	return err
}

// WireReader reads CRC16-verified COBS packets from a streaming serial port.
type WireReader struct {
	rw  io.ReadWriter
	acc bytes.Buffer
	tmp [512]byte
}

// NewWireReader constructs a COBS+CRC16 packet reader over rw.
func NewWireReader(rw io.ReadWriter) *WireReader {
	return &WireReader{rw: rw}
}

// ReadPacket waits up to timeout for one valid CRC16+COBS packet. Corrupted or
// partial noise frames before a 0x00 delimiter are discarded cleanly.
func (wr *WireReader) ReadPacket(timeout time.Duration) ([]byte, error) {
	deadline := time.Now().Add(timeout)
	for {
		if data := wr.acc.Bytes(); len(data) > 0 {
			if idx := bytes.IndexByte(data, 0x00); idx >= 0 {
				raw := append([]byte(nil), data[:idx]...)
				wr.acc.Next(idx + 1)
				if len(raw) == 0 {
					continue
				}
				dec, err := DecodeCOBS(raw)
				if err != nil {
					continue // resync after line noise
				}
				body, err := StripAndVerifyCRC16(dec)
				if err != nil {
					continue // drop corrupted air frame
				}
				return body, nil
			}
			// Guard against unbounded garbage without a 0x00 delimiter.
			if wr.acc.Len() > 1024 {
				wr.acc.Reset()
			}
		}
		rem := time.Until(deadline)
		if rem <= 0 {
			return nil, timeoutError{}
		}
		if dl, ok := wr.rw.(readDeadliner); ok {
			_ = dl.SetReadDeadline(time.Now().Add(min(rem, 100*time.Millisecond)))
		}
		n, err := wr.rw.Read(wr.tmp[:])
		if n > 0 {
			wr.acc.Write(wr.tmp[:n])
		}
		if err != nil {
			if isTimeoutErr(err) {
				continue
			}
			return nil, err
		}
	}
}

type timeoutError struct{}

func (timeoutError) Error() string   { return "serial read timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }
