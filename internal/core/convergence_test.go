package core

import (
	"crypto/ed25519"
	"maps"
	"math/rand/v2"
	"slices"
	"testing"
)

func TestConvergenceUnderShuffleDuplicationAndPartition(t *testing.T) {
	const eventsPerAuthor = 20
	devices := []DeviceID{"dev-a", "dev-b", "dev-c"}
	keys := make(KeyRing, len(devices))
	privateKeys := make([]ed25519.PrivateKey, len(devices))
	for i, device := range devices {
		private, public := logTestKey(byte(i + 1))
		keys[device] = public
		privateKeys[i] = private
	}

	for seed := uint64(1); seed <= 200; seed++ {
		random := rand.New(rand.NewPCG(seed, 0)) // #nosec G404 -- Reproducible test permutations.
		clocks := make([]*Clock, len(devices))
		authors := make([]*Author, len(devices))
		for i, device := range devices {
			clocks[i] = NewClock(HLC{})
			authors[i] = NewAuthor(device, privateKeys[i], 0, clocks[i])
		}
		total := len(devices) * eventsPerAuthor
		deliverAll := make([]Event, 0, total)
		var partitions [2][]Event
		for seq := 1; seq <= eventsPerAuthor; seq++ {
			for i, author := range authors {
				physical := random.Int64N(1000)
				if random.IntN(4) == 0 {
					peer := (i + 1 + random.IntN(len(devices)-1)) % len(devices)
					clocks[i].Observe(clocks[peer].Last(), physical)
				}
				event, err := author.New(Note, seq, "AA", nil, physical)
				if err != nil {
					t.Fatalf("seed %d: author.New(): %v", seed, err)
				}
				deliverAll = append(deliverAll, event)
				if random.IntN(5) == 0 {
					deliverAll = append(deliverAll, event)
				}
				switch seq {
				case 1:
					partitions[0] = append(partitions[0], event)
				case 3:
					partitions[1] = append(partitions[1], event)
				case 2:
					// Keep an interior gap on each device until version-vector sync.
				default:
					switch random.IntN(3) {
					case 0:
						partitions[0] = append(partitions[0], event)
					case 1:
						partitions[1] = append(partitions[1], event)
					}
				}
			}
		}
		x, y := NewLog(keys), NewLog(keys)
		random.Shuffle(len(deliverAll), func(i, j int) { deliverAll[i], deliverAll[j] = deliverAll[j], deliverAll[i] })
		if added, errs := x.Merge(deliverAll); added != total || len(errs) != 0 {
			t.Fatalf("seed %d: X.Merge() = %d, %v; want %d, no errors", seed, added, errs, total)
		}
		for _, partition := range partitions {
			random.Shuffle(len(partition), func(i, j int) { partition[i], partition[j] = partition[j], partition[i] })
			if added, errs := y.Merge(partition); added != len(partition) || len(errs) != 0 {
				t.Fatalf("seed %d: Y.Merge(partition) = %d, %v; want %d, no errors", seed, added, errs, len(partition))
			}
		}
		missingCount := total - y.Len()
		vector := y.VersionVector()
		for _, device := range devices {
			if vector[device] != 1 {
				t.Fatalf("seed %d: Y version for %s = %d; want 1 before filling gap", seed, device, vector[device])
			}
		}
		if added, errs := y.Merge(x.Missing(vector)); added != missingCount || len(errs) != 0 {
			t.Fatalf("seed %d: sync added %d events, errors %v; want %d, no errors", seed, added, errs, missingCount)
		}
		orderedX, orderedY := x.Ordered(), y.Ordered()
		if x.Len() != y.Len() || !slices.EqualFunc(orderedX, orderedY, Event.SameContent) {
			t.Fatalf("seed %d: X and Y did not converge", seed)
		}
		vectorX, vectorY := x.VersionVector(), y.VersionVector()
		if !maps.Equal(vectorX, vectorY) {
			t.Fatalf("seed %d: X and Y version vectors differ", seed)
		}
		for _, device := range devices {
			if vectorX[device] != eventsPerAuthor {
				t.Fatalf("seed %d: final version for %s = %d; want %d", seed, device, vectorX[device], eventsPerAuthor)
			}
		}
		if !slices.EqualFunc(orderedX, x.Ordered(), Event.SameContent) || !slices.EqualFunc(orderedY, y.Ordered(), Event.SameContent) {
			t.Fatalf("seed %d: repeated Ordered() changed the order", seed)
		}
	}
}
