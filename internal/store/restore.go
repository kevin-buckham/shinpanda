package store

import (
	"bytes"
	"fmt"
	"maps"
	"slices"

	"github.com/kevin-buckham/shinpanda/internal/core"
)

// RestoreLog rebuilds accepted and quarantined events with persisted enrollment.
// Callers may supply additional verification keys when loading legacy databases.
// The returned diagnostics describe replay or enrollment errors. A read failure
// returns a fatal error and no log.
func (s *Store) RestoreLog(keys core.KeyRing) (log *core.Log, diagnostics []error, err error) {
	tx, err := s.beginRead()
	if err != nil {
		return nil, nil, fmt.Errorf("begin log restore: %w", err)
	}
	defer rollback(tx)
	_, enrolled, err := publicTrust(tx)
	if err != nil {
		return nil, nil, err
	}
	for device, key := range keys {
		if existing, ok := enrolled[device]; ok && !bytes.Equal(existing, key) {
			return nil, nil, fmt.Errorf("conflicting public key for %q", device)
		}
		enrolled[device] = key
	}
	events, err := eventsFrom(tx)
	if err != nil {
		return nil, nil, fmt.Errorf("restore event log: %w", err)
	}

	log, diagnostics = rebuildLog(events, enrolled)
	return log, diagnostics, nil
}

func rebuildLog(events []core.Event, keys core.KeyRing) (log *core.Log, diagnostics []error) {
	// Persisted events include historically quarantined events, so reserve all
	// their IDs before enrolling devices and rechecking signatures.
	log = core.NewLog(nil)
	_, diagnostics = log.Merge(events)
	for _, device := range slices.Sorted(maps.Keys(keys)) {
		_, enrollmentErrors := log.Trust(device, keys[device])
		diagnostics = append(diagnostics, enrollmentErrors...)
	}
	return log, diagnostics
}
