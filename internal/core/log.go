package core

import (
	"bytes"
	"crypto/ed25519"
	"errors"
	"fmt"
	"slices"
	"unicode/utf8"
)

// ErrIDConflict indicates that a different event already has the specified ID.
var ErrIDConflict = errors.New("event ID already used with different content")

// AddResult describes what happened to an event after a successful Add.
type AddResult int

// The three successful outcomes of adding an event.
const (
	Added AddResult = iota
	Duplicate
	Quarantined
)

// Log holds the accepted and quarantined events for one event log.
type Log struct {
	keys        KeyRing
	accepted    map[EventID]Event
	quarantined map[EventID]Event
}

// NewLog creates an empty log with the provided enrolled device keys.
// Entries with invalid device IDs or key lengths are ignored.
func NewLog(keys KeyRing) *Log {
	trusted := make(KeyRing, len(keys))
	for device, key := range keys {
		if validateEnrollment(device, key) == nil {
			trusted[device] = slices.Clone(key)
		}
	}
	return &Log{
		keys:        trusted,
		accepted:    make(map[EventID]Event),
		quarantined: make(map[EventID]Event),
	}
}

// Add verifies and records one event, or quarantines it pending device enrollment.
func (l *Log) Add(e Event) (AddResult, error) {
	existing, found := l.accepted[e.ID]
	if !found {
		existing, found = l.quarantined[e.ID]
	}
	if found {
		if existing.SameContent(e) {
			return Duplicate, nil
		}
		return 0, fmt.Errorf("add %s: %w", e.ID, ErrIDConflict)
	}

	if !e.ID.Valid() {
		return 0, fmt.Errorf("add %s: invalid event ID", e.ID)
	}
	if e.Supersedes != nil && !e.Supersedes.Valid() {
		return 0, fmt.Errorf("add %s: invalid supersedes ID %s", e.ID, e.Supersedes)
	}

	key, trusted := l.keys[e.ID.Device]
	if !trusted {
		l.quarantined[e.ID] = cloneEvent(e)
		return Quarantined, nil
	}
	if err := Verify(e, key); err != nil {
		return 0, fmt.Errorf("add %s: %w", e.ID, err)
	}
	l.accepted[e.ID] = cloneEvent(e)
	return Added, nil
}

// Merge adds all supplied events, counting newly accepted ones and collecting errors.
func (l *Log) Merge(events []Event) (added int, errs []error) {
	for _, event := range events {
		result, err := l.Add(event)
		if err != nil {
			errs = append(errs, err)
		} else if result == Added {
			added++
		}
	}
	return added, errs
}

// Ordered returns a sorted copy of the accepted events.
func (l *Log) Ordered() []Event {
	return orderedEvents(l.accepted)
}

// Quarantined returns a sorted copy of the quarantined events.
func (l *Log) Quarantined() []Event {
	return orderedEvents(l.quarantined)
}

// Trust enrolls a device and releases its quarantined events that verify.
// Once events have been accepted, the device must retain the same key.
func (l *Log) Trust(device DeviceID, pub ed25519.PublicKey) (released int, errs []error) {
	if err := validateEnrollment(device, pub); err != nil {
		return 0, []error{fmt.Errorf("trust %q: %w", device, err)}
	}
	if existing, trusted := l.keys[device]; trusted && !bytes.Equal(existing, pub) {
		for id := range l.accepted {
			if id.Device == device {
				return 0, []error{fmt.Errorf("device %q already has events signed by its enrolled key", device)}
			}
		}
	}
	l.keys[device] = slices.Clone(pub)
	for _, event := range l.Quarantined() {
		if event.ID.Device != device {
			continue
		}
		if err := Verify(event, pub); err != nil {
			errs = append(errs, fmt.Errorf("release %s: %w", event.ID, err))
			continue
		}
		l.accepted[event.ID] = event
		delete(l.quarantined, event.ID)
		released++
	}
	return released, errs
}

// Len returns the number of accepted events.
func (l *Log) Len() int {
	return len(l.accepted)
}

// MaxHLC returns the greatest accepted timestamp, or zero for an empty log.
func (l *Log) MaxHLC() HLC {
	var latest HLC
	found := false
	for _, event := range l.accepted {
		if !found || event.HLC.Compare(latest) > 0 {
			latest = event.HLC
			found = true
		}
	}
	return latest
}

// MaxAuthoringHLC returns the greatest accepted timestamp within the sane
// authoring bound (<= MaxImportedHLCWall) so an extreme-future remote event
// can never poison or freeze subsequent local writes while still being preserved.
func (l *Log) MaxAuthoringHLC() HLC {
	var latest HLC
	found := false
	for _, event := range l.accepted {
		if event.HLC.Wall > MaxImportedHLCWall {
			continue
		}
		if !found || event.HLC.Compare(latest) > 0 {
			latest = event.HLC
			found = true
		}
	}
	return latest
}

func orderedEvents(events map[EventID]Event) []Event {
	result := make([]Event, 0, len(events))
	for _, event := range events {
		result = append(result, cloneEvent(event))
	}
	slices.SortFunc(result, func(a, b Event) int {
		return CompareEventOrder(a.HLC, a.ID, b.HLC, b.ID)
	})
	return result
}

func cloneEvent(event Event) Event {
	if event.Request != nil {
		r := *event.Request
		event.Request = &r
	}
	event.Attribution = event.Attribution.clone()
	event.Payload = slices.Clone(event.Payload)
	event.Sig = slices.Clone(event.Sig)
	if event.Supersedes != nil {
		supersedes := *event.Supersedes
		event.Supersedes = &supersedes
	}
	return event
}

func validateEnrollment(device DeviceID, pub ed25519.PublicKey) error {
	if device == "" || !utf8.ValidString(string(device)) {
		return errors.New("invalid device ID")
	}
	if len(pub) != ed25519.PublicKeySize {
		return fmt.Errorf("invalid Ed25519 public key length %d", len(pub))
	}
	return nil
}
