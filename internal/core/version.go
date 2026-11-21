package core

import "slices"

// VersionVector records each device's highest contiguous accepted sequence.
type VersionVector map[DeviceID]uint64

// VersionVector reports the contiguous accepted sequences per device.
func (l *Log) VersionVector() VersionVector {
	vector := make(VersionVector)
	for id := range l.accepted {
		if id.Seq != 1 {
			continue
		}
		next := id
		for next.Seq != 0 {
			if _, found := l.accepted[next]; !found {
				break
			}
			next.Seq++
		}
		vector[id.Device] = next.Seq - 1
	}
	return vector
}

// Missing returns the ordered events beyond the remote contiguous sequences.
func (l *Log) Missing(remote VersionVector) []Event {
	events := l.Ordered()
	return slices.DeleteFunc(events, func(event Event) bool {
		return event.ID.Seq <= remote[event.ID.Device]
	})
}
