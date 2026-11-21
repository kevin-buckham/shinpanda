package core

import "testing"

func TestCompare(t *testing.T) {
	tests := []struct {
		name string
		a, b HLC
		want int
	}{
		{"earlier wall", HLC{1, 0}, HLC{2, 0}, -1},
		{"earlier logical", HLC{2, 0}, HLC{2, 1}, -1},
		{"equal", HLC{2, 1}, HLC{2, 1}, 0},
		{"later wall", HLC{3, 0}, HLC{2, 9}, 1},
		{"later logical", HLC{2, 1}, HLC{2, 0}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.a.Compare(tt.b); got != tt.want {
				t.Fatalf("%v.Compare(%v) = %d, want %d", tt.a, tt.b, got, tt.want)
			}
		})
	}
}

func TestNowAdvancesWithPhysicalTime(t *testing.T) {
	c := NewClock(HLC{})
	for _, physical := range []int64{1000, 2000} {
		if got := c.Now(physical); got != (HLC{physical, 0}) || c.Last() != got {
			t.Fatalf("Now(%d) = %v, Last() = %v", physical, got, c.Last())
		}
	}
}

func TestNowMonotonicWhenPhysicalGoesBackwards(t *testing.T) {
	c := NewClock(HLC{})
	a := c.Now(1000)
	if b := c.Now(900); b.Compare(a) <= 0 || b != (HLC{1000, 1}) {
		t.Fatalf("got %v after %v", b, a)
	}
}

func TestObserve(t *testing.T) {
	tests := []struct {
		name         string
		last, remote HLC
		physical     int64
		want         HLC
	}{
		{"remote ahead", HLC{1000, 0}, HLC{5000, 3}, 1000, HLC{5000, 4}},
		{"remote behind", HLC{5000, 0}, HLC{1000, 7}, 5000, HLC{5000, 1}},
		{"physical ahead", HLC{1000, 2}, HLC{1500, 9}, 3000, HLC{3000, 0}},
		{"shared wall", HLC{1000, 3}, HLC{1000, 6}, 900, HLC{1000, 7}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewClock(tt.last)
			if got := c.Observe(tt.remote, tt.physical); got != tt.want || c.Last() != tt.want {
				t.Fatalf("Observe() = %v, Last() = %v, want %v", got, c.Last(), tt.want)
			}
			if got := c.Now(tt.want.Wall); got != (HLC{tt.want.Wall, tt.want.Logical + 1}) {
				t.Fatalf("Now after Observe = %v", got)
			}
		})
	}
}

func TestExcessiveDrift(t *testing.T) {
	tests := []struct {
		name             string
		remote, physical int64
		want             bool
	}{
		{"at threshold ahead", 300001, 1, false},
		{"at threshold behind", 1, 300001, false},
		{"beyond threshold ahead", 300002, 1, true},
		{"beyond threshold behind", 1, 300002, true},
		{"opposite int64 limits", -1 << 63, 1<<63 - 1, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ExcessiveDrift(HLC{Wall: tt.remote}, tt.physical); got != tt.want {
				t.Fatalf("ExcessiveDrift = %t, want %t", got, tt.want)
			}
		})
	}
}

func TestNowCarriesLogicalCounter(t *testing.T) {
	c := NewClock(HLC{1000, 1<<32 - 1})
	if got := c.Now(900); got != (HLC{1001, 0}) {
		t.Fatalf("Now() = %v, want %v", got, HLC{1001, 0})
	}
}
