package core

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"
)

// VersionVector records each device's highest contiguous accepted sequence.
type VersionVector map[DeviceID]uint64

// SyncState pairs a VersionVector with per-device chained content digests so
// peers detect forked logs even when contiguous sequence numbers are equal.
type SyncState struct {
	Vector  VersionVector       `json:"vector"`
	Digests map[DeviceID]string `json:"digests,omitempty"`
}

// ContentDigest computes a canonical SHA-256 digest of an event envelope
// (including its signature), suitable for content-addressed quarantine keys
// and per-device history chains.
func ContentDigest(e Event) [32]byte {
	h := sha256.New()
	if sb := e.SigningBytes(); sb != nil {
		h.Write([]byte("signed:"))
		h.Write(sb)
	} else {
		h.Write([]byte("raw:"))
		h.Write([]byte(e.ID.String()))
		h.Write([]byte{0})
		h.Write([]byte(e.Type))
		h.Write([]byte{0})
		h.Write(e.Payload)
	}
	h.Write([]byte{0})
	h.Write(e.Sig)
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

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

// PrefixDigest computes the chained SHA-256 hex digest over a device's
// contiguous accepted events 1..upToSeq. Returns false if any sequence in
// 1..upToSeq is missing.
func (l *Log) PrefixDigest(device DeviceID, upToSeq uint64) (string, bool) {
	if upToSeq == 0 {
		return "", true
	}
	var chain [32]byte
	for seq := uint64(1); seq <= upToSeq; seq++ {
		e, ok := l.accepted[EventID{Device: device, Seq: seq}]
		if !ok {
			return "", false
		}
		d := ContentDigest(e)
		h := sha256.New()
		h.Write(chain[:])
		h.Write(d[:])
		copy(chain[:], h.Sum(nil))
	}
	return hex.EncodeToString(chain[:]), true
}

// SyncState returns the log's contiguous VersionVector and per-device chained
// content digests.
func (l *Log) SyncState() SyncState {
	vec := l.VersionVector()
	digests := make(map[DeviceID]string, len(vec))
	for dev, seq := range vec {
		if d, ok := l.PrefixDigest(dev, seq); ok {
			digests[dev] = d
		}
	}
	return SyncState{Vector: vec, Digests: digests}
}

// DetectForks compares local accepted history against a remote SyncState and
// returns sorted DeviceIDs whose shared contiguous prefix digests disagree.
func DetectForks(local *Log, remote SyncState) []DeviceID {
	if local == nil || len(remote.Digests) == 0 {
		return nil
	}
	localVec := local.VersionVector()
	var forked []DeviceID
	for _, dev := range slices.Sorted(maps.Keys(remote.Vector)) {
		remoteSeq := remote.Vector[dev]
		if remoteSeq == 0 {
			continue
		}
		remoteDigest := remote.Digests[dev]
		if remoteDigest == "" {
			continue
		}
		localSeq := localVec[dev]
		if localSeq == 0 {
			continue
		}
		// If local has at least remoteSeq contiguous events, verify local's
		// prefix digest up to remoteSeq matches remote's advertised digest.
		if localSeq >= remoteSeq {
			if localPrefix, ok := local.PrefixDigest(dev, remoteSeq); ok && localPrefix != remoteDigest {
				forked = append(forked, dev)
			}
		}
	}
	return forked
}

// Missing returns the ordered events beyond the remote contiguous sequences.
func (l *Log) Missing(remote VersionVector) []Event {
	events := l.Ordered()
	return slices.DeleteFunc(events, func(event Event) bool {
		return event.ID.Seq <= remote[event.ID.Device]
	})
}
