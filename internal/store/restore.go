package store

import (
	"fmt"
	"maps"
	"slices"

	"github.com/kevin-buckham/shinpanda/internal/core"
)

// RestoreLog rebuilds the log and its quarantine using the current enrolled keys.
// The returned diagnostics describe replay or enrollment errors. A read failure
// returns a fatal error and no log.
func (s *Store) RestoreLog(keys core.KeyRing) (log *core.Log, diagnostics []error, err error) {
	events, err := s.Events()
	if err != nil {
		return nil, nil, fmt.Errorf("restore event log: %w", err)
	}

	// Persisted events include historically quarantined events, so reserve all
	// their IDs before enrolling devices and rechecking signatures.
	log = core.NewLog(nil)
	_, diagnostics = log.Merge(events)
	for _, device := range slices.Sorted(maps.Keys(keys)) {
		_, enrollmentErrors := log.Trust(device, keys[device])
		diagnostics = append(diagnostics, enrollmentErrors...)
	}
	return log, diagnostics, nil
}
