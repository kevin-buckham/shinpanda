package core

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// DeviceID identifies the device that authored an event.
type DeviceID string

// EventID identifies an event by its author and sequence number.
type EventID struct {
	Device DeviceID
	Seq    uint64
}

func (id EventID) String() string {
	return string(id.Device) + "/" + strconv.FormatUint(id.Seq, 10)
}

// Valid reports whether the ID names a device and has a sequence that fits
// in the event store's signed 64-bit INTEGER column.
func (id EventID) Valid() bool {
	return id.Device != "" && utf8.ValidString(string(id.Device)) &&
		id.Seq > 0 && id.Seq <= math.MaxInt64
}

// ParseEventID parses an event ID in device/sequence form.
func ParseEventID(s string) (EventID, error) {
	i := strings.LastIndexByte(s, '/')
	if i <= 0 {
		return EventID{}, fmt.Errorf("invalid event ID %q: missing device or separator", s)
	}
	seq, err := strconv.ParseUint(s[i+1:], 10, 64)
	if err != nil {
		return EventID{}, fmt.Errorf("invalid event ID %q: %w", s, err)
	}
	id := EventID{Device: DeviceID(s[:i]), Seq: seq}
	if !id.Valid() {
		return EventID{}, fmt.Errorf("invalid event ID %q: invalid device or sequence", s)
	}
	return id, nil
}

// CompareEventOrder orders two events by canonical log order: HLC, then device ID, then sequence.
func CompareEventOrder(aHLC HLC, aID EventID, bHLC HLC, bID EventID) int {
	if order := aHLC.Compare(bHLC); order != 0 {
		return order
	}
	if order := cmp.Compare(aID.Device, bID.Device); order != 0 {
		return order
	}
	return cmp.Compare(aID.Seq, bID.Seq)
}

// RequestReceipt binds a durable retry ID to the digest of the original command.
type RequestReceipt struct {
	ID     string   `json:"id"`
	Digest [32]byte `json:"digest"`
}

// Event records a single signed change in the log.
type Event struct {
	ID          EventID
	HLC         HLC
	WallTime    int64
	Operator    string
	Type        EventType
	Payload     json.RawMessage
	Supersedes  *EventID
	Request     *RequestReceipt `json:",omitempty"`
	Attribution *Attribution    `json:",omitempty"`
	Sig         []byte
}

type signingEnvelope struct {
	Device      DeviceID
	Seq         uint64
	Wall        int64
	Logical     uint32
	WallTime    int64
	Operator    string
	Type        EventType
	Payload     json.RawMessage
	Supersedes  *string
	Request     *RequestReceipt `json:",omitempty"`
	Attribution *Attribution    `json:",omitempty"`
}

// SigningBytes returns the canonical, versioned encoding of the unsigned event.
// It returns nil if the event cannot be encoded.
func (e Event) SigningBytes() []byte {
	if e.Request != nil && (strings.TrimSpace(e.Request.ID) == "" || !utf8.ValidString(e.Request.ID)) {
		return nil
	}
	if !e.Attribution.valid() || !e.ID.Valid() || !utf8.ValidString(e.Operator) ||
		!utf8.ValidString(string(e.Type)) || !utf8.Valid(e.Payload) {
		return nil
	}
	var supersedes *string
	if e.Supersedes != nil {
		if !e.Supersedes.Valid() {
			return nil
		}
		id := e.Supersedes.String()
		supersedes = &id
	}
	payload := e.Payload
	if len(payload) == 0 {
		payload = nil
	}
	body, err := json.Marshal(signingEnvelope{
		Device: e.ID.Device, Seq: e.ID.Seq, Wall: e.HLC.Wall, Logical: e.HLC.Logical,
		WallTime: e.WallTime, Operator: e.Operator, Type: e.Type, Payload: payload,
		Supersedes: supersedes, Attribution: e.Attribution, Request: e.Request,
	})
	if err != nil {
		return nil
	}
	prefix := "shinpanda-event-v1\n"
	if e.Attribution != nil || e.Request != nil {
		prefix = "shinpanda-event-v2\n"
	}
	return append([]byte(prefix), body...)
}

// SameContent reports whether the event and its signature match.
func (e Event) SameContent(o Event) bool {
	if !bytes.Equal(e.Sig, o.Sig) {
		return false
	}
	a, b := e.SigningBytes(), o.SigningBytes()
	if a != nil || b != nil {
		return bytes.Equal(a, b)
	}
	// Malformed events can still be stored in quarantine. Compare their
	// original fields so encoding failures never mask conflicting content.
	sameSupersedes := e.Supersedes == o.Supersedes ||
		(e.Supersedes != nil && o.Supersedes != nil && *e.Supersedes == *o.Supersedes)
	sameRequest := e.Request == o.Request || (e.Request != nil && o.Request != nil && *e.Request == *o.Request)
	return sameRequest && e.ID == o.ID && e.HLC == o.HLC && e.WallTime == o.WallTime &&
		e.Operator == o.Operator && e.Type == o.Type && sameSupersedes &&
		bytes.Equal(e.Payload, o.Payload) && e.Attribution.equal(o.Attribution)
}
