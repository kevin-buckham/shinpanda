package core

import (
	"bytes"
	"fmt"
)

type appliedRequests map[string]Event

func receiptKey(e Event, scopedByDevice bool) string {
	if scopedByDevice {
		return string(e.ID.Device) + "\x00" + e.Request.ID
	}
	return e.Request.ID
}

// duplicate checks only successfully projected requests. Under Phase 3
// (scopedByDevice=true), receipts are scoped per authenticated writer so one
// station can never reserve or hijack another station's request ID.
func (seen appliedRequests) duplicateScoped(e Event, scopedByDevice bool) (bool, error) {
	if e.Request == nil {
		return false, nil
	}
	prior, ok := seen[receiptKey(e, scopedByDevice)]
	if !ok {
		return false, nil
	}
	if prior.Request.Digest != e.Request.Digest {
		return true, fmt.Errorf("request %q conflicts with %s", e.Request.ID, prior.ID)
	}
	// The same intent can be prepared on either side of a partition with
	// different participants or rules. Keep both signed records for review.
	if prior.Type != e.Type || !bytes.Equal(prior.Payload, e.Payload) || prior.Operator != e.Operator || !prior.Attribution.equal(e.Attribution) {
		return true, fmt.Errorf("request %q was recorded with different details from %s", e.Request.ID, prior.ID)
	}
	return true, nil
}

func (seen appliedRequests) duplicate(e Event) (bool, error) {
	return seen.duplicateScoped(e, false)
}

func (seen appliedRequests) recordScoped(e Event, scopedByDevice bool) {
	if e.Request != nil {
		seen[receiptKey(e, scopedByDevice)] = e
	}
}

func (seen appliedRequests) record(e Event) {
	seen.recordScoped(e, false)
}

func (seen appliedRequests) lookup(id string) (Event, bool) {
	if e, ok := seen[id]; ok {
		return e, true
	}
	suffix := "\x00" + id
	for k, e := range seen {
		if len(k) > len(suffix) && k[len(k)-len(suffix):] == suffix {
			return e, true
		}
	}
	return Event{}, false
}

// AppliedRequest finds a committed intent in canonical replay, including events
// received from another writer after restoring a backup.
func AppliedRequest(log *Log, bootstrap DeviceID, id string) (Event, bool) {
	seen := appliedRequests{}
	if isClubHistory(log, bootstrap) {
		replayClub(log, bootstrap, seen)
	} else {
		replayTournament(log, bootstrap, seen, fieldHistory{})
	}
	return seen.lookup(id)
}

// Only a valid bootstrap creation chooses the domain for local authoring.
func isClubHistory(log *Log, bootstrap DeviceID) bool {
	for _, e := range log.Ordered() {
		if e.ID.Device != bootstrap || e.Supersedes != nil {
			continue
		}
		if e.Type == ClubCreated {
			var s ClubState
			if s.apply(e, bootstrap, log.keys) == nil {
				return true
			}
		}
		if e.Type == TournamentCreated {
			var s TournamentState
			if s.structure(e) == nil {
				return false
			}
		}
	}
	return false
}
