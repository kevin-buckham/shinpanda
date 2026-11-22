package core

import (
	"bytes"
	"fmt"
)

type appliedRequests map[string]Event

// duplicate checks only successfully projected requests. Invalid reports cannot
// claim a receipt and suppress an authorized retry from a different writer.
func (seen appliedRequests) duplicate(e Event) (bool, error) {
	if e.Request == nil {
		return false, nil
	}
	prior, ok := seen[e.Request.ID]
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

func (seen appliedRequests) record(e Event) {
	if e.Request != nil {
		seen[e.Request.ID] = e
	}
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
	e, ok := seen[id]
	return e, ok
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
