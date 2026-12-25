package lora

import (
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
)

const (
	// MaxWireFrameBytes keeps every radio packet well inside SX1262's 240-byte payload limit.
	MaxWireFrameBytes = 200
	// MaxFragmentChunkBytes is the plaintext chunk size per fragment.
	MaxFragmentChunkBytes = 128
	// MaxFragments caps multi-fragment reassembly to prevent memory exhaustion.
	MaxFragments = 16
	// MaxReassembledBytes caps total reassembled batch payload size.
	MaxReassembledBytes = MaxFragments * MaxFragmentChunkBytes
	// MaxConcurrentAssemblies caps in-flight partial fragment buffers.
	MaxConcurrentAssemblies = 16
)

// EncodeCOBS encodes src using Consistent Overhead Byte Stuffing and appends a
// single 0x00 frame delimiter so serial streams resynchronize cleanly after drops.
func EncodeCOBS(src []byte) []byte {
	out := make([]byte, 0, len(src)+len(src)/254+3)
	codeIdx := 0
	out = append(out, 0) // placeholder for first code byte
	code := byte(1)
	for _, b := range src {
		if b == 0 {
			out[codeIdx] = code
			codeIdx = len(out)
			out = append(out, 0)
			code = 1
		} else {
			out = append(out, b)
			code++
			if code == 0xff {
				out[codeIdx] = code
				codeIdx = len(out)
				out = append(out, 0)
				code = 1
			}
		}
	}
	out[codeIdx] = code
	out = append(out, 0) // frame delimiter
	return out
}

// DecodeCOBS decodes a COBS-encoded frame (with or without trailing 0x00 delimiter).
func DecodeCOBS(src []byte) ([]byte, error) {
	if len(src) > 0 && src[len(src)-1] == 0 {
		src = src[:len(src)-1]
	}
	if len(src) == 0 {
		return nil, errors.New("empty COBS frame")
	}
	out := make([]byte, 0, len(src))
	i := 0
	for i < len(src) {
		code := int(src[i])
		if code == 0 {
			return nil, errors.New("unexpected zero byte inside COBS frame")
		}
		i++
		if i+code-1 > len(src) {
			return nil, errors.New("truncated COBS frame")
		}
		out = append(out, src[i:i+code-1]...)
		i += code - 1
		if code < 0xff && i < len(src) {
			out = append(out, 0)
		}
	}
	return out, nil
}

// CRC16CCITT computes CRC-16/CCITT-FALSE (poly 0x1021, init 0xFFFF).
func CRC16CCITT(data []byte) uint16 {
	crc := uint16(0xFFFF)
	for _, b := range data {
		crc ^= uint16(b) << 8
		for range 8 {
			if crc&0x8000 != 0 {
				crc = (crc << 1) ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

// AppendCRC16 appends a 2-byte big-endian CRC16 to payload.
func AppendCRC16(payload []byte) []byte {
	crc := CRC16CCITT(payload)
	out := make([]byte, len(payload)+2)
	copy(out, payload)
	binary.BigEndian.PutUint16(out[len(payload):], crc)
	return out
}

// StripAndVerifyCRC16 verifies the trailing 2-byte CRC16 and returns the body.
func StripAndVerifyCRC16(frame []byte) ([]byte, error) {
	if len(frame) < 3 {
		return nil, errors.New("frame too short for CRC16")
	}
	body := frame[:len(frame)-2]
	want := binary.BigEndian.Uint16(frame[len(frame)-2:])
	if CRC16CCITT(body) != want {
		return nil, errors.New("CRC16 checksum mismatch")
	}
	return body, nil
}

// SplitFragments splits a bounded payload into <= MaxFragments chunks.
func SplitFragments(payload []byte) ([][]byte, error) {
	if len(payload) == 0 {
		return [][]byte{{}}, nil
	}
	if len(payload) > MaxReassembledBytes {
		return nil, fmt.Errorf("payload %d bytes exceeds LoRa batch limit %d", len(payload), MaxReassembledBytes)
	}
	var chunks [][]byte
	for off := 0; off < len(payload); off += MaxFragmentChunkBytes {
		end := min(off+MaxFragmentChunkBytes, len(payload))
		chunk := make([]byte, end-off)
		copy(chunk, payload[off:end])
		chunks = append(chunks, chunk)
	}
	if len(chunks) > MaxFragments {
		return nil, fmt.Errorf("fragment count %d exceeds cap %d", len(chunks), MaxFragments)
	}
	return chunks, nil
}

type partialMessage struct {
	count    uint8
	received uint8
	chunks   [][]byte
}

// Reassembler safely reassembles bounded multi-fragment batches with strict memory caps.
type Reassembler struct {
	mu      sync.Mutex
	partial map[uint32]*partialMessage
	order   []uint32
}

// NewReassembler creates a bounded fragment reassembler.
func NewReassembler() *Reassembler {
	return &Reassembler{partial: map[uint32]*partialMessage{}}
}

// Add records one authenticated fragment. Returns (fullPayload, true, nil) when
// all fragments for msgID have arrived, or (nil, false, nil) while waiting.
func (r *Reassembler) Add(msgID uint32, fragIdx, fragCount uint8, chunk []byte) ([]byte, bool, error) {
	if fragCount == 0 || fragCount > MaxFragments || fragIdx >= fragCount {
		return nil, false, errors.New("invalid fragment index or count")
	}
	if len(chunk) > MaxFragmentChunkBytes {
		return nil, false, errors.New("fragment chunk exceeds safety cap")
	}
	if fragCount == 1 {
		out := make([]byte, len(chunk))
		copy(out, chunk)
		return out, true, nil
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	pm, exists := r.partial[msgID]
	if !exists {
		if len(r.order) >= MaxConcurrentAssemblies {
			evict := r.order[0]
			r.order = r.order[1:]
			delete(r.partial, evict)
		}
		pm = &partialMessage{count: fragCount, chunks: make([][]byte, fragCount)}
		r.partial[msgID] = pm
		r.order = append(r.order, msgID)
	}
	if pm.count != fragCount {
		return nil, false, errors.New("conflicting fragment count for message ID")
	}
	if pm.chunks[fragIdx] == nil {
		cp := make([]byte, len(chunk))
		copy(cp, chunk)
		pm.chunks[fragIdx] = cp
		pm.received++
	}
	if pm.received < pm.count {
		return nil, false, nil
	}
	total := 0
	for _, c := range pm.chunks {
		total += len(c)
	}
	if total > MaxReassembledBytes {
		delete(r.partial, msgID)
		return nil, false, errors.New("reassembled payload exceeds safety limit")
	}
	out := make([]byte, 0, total)
	for _, c := range pm.chunks {
		out = append(out, c...)
	}
	delete(r.partial, msgID)
	for i, id := range r.order {
		if id == msgID {
			r.order = append(r.order[:i], r.order[i+1:]...)
			break
		}
	}
	return out, true, nil
}
