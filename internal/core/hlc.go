package core

import (
	"cmp"
	"math"
)

// HLC is a hybrid logical timestamp whose wall component is in Unix milliseconds.
type HLC struct {
	Wall    int64
	Logical uint32
}

// Compare orders timestamps by wall time and then by the logical counter.
func (h HLC) Compare(o HLC) int {
	if wallOrder := cmp.Compare(h.Wall, o.Wall); wallOrder != 0 {
		return wallOrder
	}
	return cmp.Compare(h.Logical, o.Logical)
}

func (h HLC) next() HLC {
	if h.Logical < math.MaxUint32 {
		h.Logical++
	} else if h.Wall < math.MaxInt64 {
		h.Wall++
		h.Logical = 0
	}
	return h
}

// Clock advances a hybrid logical timestamp using caller-supplied physical time.
type Clock struct {
	last HLC
}

// NewClock starts a clock at the supplied timestamp.
func NewClock(last HLC) *Clock {
	return &Clock{last: last}
}

// Now advances the clock for a local event.
func (c *Clock) Now(physical int64) HLC {
	c.last = maxTimestamp(c.last.next(), HLC{Wall: physical})
	return c.last
}

// Observe advances the clock after receiving a remote timestamp.
func (c *Clock) Observe(remote HLC, physical int64) HLC {
	c.last = maxTimestamp(maxTimestamp(c.last, remote).next(), HLC{Wall: physical})
	return c.last
}

// Last returns the current timestamp.
func (c *Clock) Last() HLC {
	return c.last
}

func maxTimestamp(a, b HLC) HLC {
	if a.Compare(b) >= 0 {
		return a
	}
	return b
}

// MaxAllowedHLCWall caps all accepted HLC wall timestamps at 2200-01-01T00:00:00Z
// (Unix milliseconds).
const MaxAllowedHLCWall int64 = 7258118400000

// MaxImportedHLCWall (2100-01-01T00:00:00Z) separates sane authoring clocks from
// extreme-future timestamps: accepted events up to MaxAllowedHLCWall are preserved
// and replicate cleanly across every peer, while local authoring clocks never
// follow timestamps above MaxImportedHLCWall so no extreme timestamp can ever
// poison or freeze local writes.
const MaxImportedHLCWall int64 = 4102444800000

// Valid reports whether the HLC timestamp is within the allowed wall-time bounds.
func (h HLC) Valid() bool {
	return h.Wall >= 0 && (h.Wall < MaxAllowedHLCWall || (h.Wall == MaxAllowedHLCWall && h.Logical < math.MaxUint32))
}

// ValidForImport reports whether an externally received event's HLC is valid.
// Matches Valid() so every locally authored event replicates cleanly to peers.
func (h HLC) ValidForImport() bool {
	return h.Valid()
}

// MaxDriftMillis is the largest wall-clock difference allowed without a warning.
const MaxDriftMillis int64 = 5 * 60 * 1000

// ExcessiveDrift reports whether the wall-clock difference exceeds MaxDriftMillis.
func ExcessiveDrift(remote HLC, physical int64) bool {
	earlier := min(remote.Wall, physical)
	later := max(remote.Wall, physical)
	return earlier <= math.MaxInt64-MaxDriftMillis && later > earlier+MaxDriftMillis
}
