package core

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
)

// ErrUnknownEventType indicates that the author does not recognize the event type.
var ErrUnknownEventType = errors.New("unknown event type")

// Author creates signed events for a device.
type Author struct {
	device DeviceID
	key    ed25519.PrivateKey
	seq    uint64
	clock  *Clock
}

// NewAuthor restores a device's last sequence and uses its clock for new events.
func NewAuthor(device DeviceID, key ed25519.PrivateKey, lastSeq uint64, clock *Clock) *Author {
	var privateKey ed25519.PrivateKey
	if len(key) == ed25519.PrivateKeySize {
		derived := ed25519.NewKeyFromSeed(key.Seed())
		if bytes.Equal(key, derived) {
			privateKey = derived
		}
	}
	return &Author{device: device, key: privateKey, seq: lastSeq, clock: clock}
}

// New creates and signs an event. Failed calls leave the sequence and clock unchanged.
func (a *Author) New(t EventType, payload any, operator string, supersedes *EventID, physical int64) (Event, error) {
	return a.NewAttributed(t, payload, operator, supersedes, physical, nil)
}

// NewAttributed signs the operator initials and any additional human attribution.
func (a *Author) NewAttributed(t EventType, payload any, operator string, supersedes *EventID, physical int64, attribution *Attribution) (Event, error) {
	if (supersedes != nil || t == ResultCorrected || t == ResultVoided || t == ScorecardCorrected) && strings.TrimSpace(operator) == "" {
		return Event{}, errors.New("correction requires operator initials")
	}
	if !t.Known() {
		return Event{}, fmt.Errorf("cannot author %q: %w", t, ErrUnknownEventType)
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return Event{}, fmt.Errorf("marshal event payload: %w", err)
	}
	if a.seq >= math.MaxInt64 {
		return Event{}, errors.New("event sequence exhausted")
	}
	if a.clock == nil {
		return Event{}, errors.New("author requires a clock")
	}

	clock := *a.clock
	hlc := clock.Now(physical)
	if hlc == a.clock.Last() {
		return Event{}, errors.New("event clock exhausted")
	}
	if supersedes != nil {
		id := *supersedes
		supersedes = &id
	}
	e := Sign(Event{
		ID: EventID{Device: a.device, Seq: a.seq + 1}, HLC: hlc, WallTime: physical,
		Operator: operator, Attribution: attribution.clone(), Type: t, Payload: body, Supersedes: supersedes,
	}, a.key)
	if len(e.Sig) == 0 {
		return Event{}, fmt.Errorf("sign event %v: %w", e.ID, ErrBadSignature)
	}
	a.seq = e.ID.Seq
	*a.clock = clock
	return e, nil
}
