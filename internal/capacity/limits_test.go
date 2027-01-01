package capacity

import (
	"math/rand/v2"
	"testing"
)

// Use a tiny clock to check the sorted sweep against every instant,
// including overlapping grants, equal endpoints and the window boundaries.
func TestShortfallSweep(t *testing.T) {
	rng := rand.New(rand.NewPCG(123, 456))
	for sample := 0; sample < 2000; sample++ {
		duration := int64(1 + rng.IntN(42))
		grants := make([]jobGrant, rng.IntN(32))
		for i := range grants {
			a, b := rng.Int64N(duration+6)-3, rng.Int64N(duration+6)-3
			grants[i] = jobGrant{min(a, b), max(a, b)}
		}
		target := 1 + rng.IntN(len(grants)+2)
		var want ShortfallLimits
		for ns := int64(0); ns < duration; ns++ {
			open, issued := 0, 0
			for _, g := range grants {
				if ns < g.end {
					open++
					if g.start <= ns {
						issued++
					}
				}
			}
			switch {
			case open < target:
				want.JobsNS++
			case issued < target:
				want.GrantsNS++
			case rng.IntN(2) == 1:
				want.ProgressNS++
			}
		}
		below := want.JobsNS + want.GrantsNS + want.ProgressNS
		got, err := splitShortfall(grants, duration, target, below)
		if err != nil || *got != want {
			t.Fatalf("window %d, target %d, %v, got %v (%v), want %v", duration, target, grants, got, err, want)
		}
	}
	for _, g := range []jobGrant{{1, 0}, {1, 45}, {-1, 39}} {
		if _, err := splitShortfall([]jobGrant{g}, 40, 1, 0); err == nil {
			t.Fatal("impossible coverage", g)
		}
	}
}
