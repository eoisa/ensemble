package capacity

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"
)

func TestTimelineExactBoundaries(t *testing.T) {
	w := sample(2)
	w.DurationNS = 2*second + 7
	w.Target = 2
	l, err := New(w)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []Attempt{
		grant("one", span(0, 2*second), span(second, 2*second+7)),
		grant("two", span(0, second), span(second+1, 2*second)),
	} {
		a.UntilNS = w.DurationNS
		if err = l.Add(Assignment{Owner: w.Owner, ID: a.Worker, Attempts: []Attempt{a}}); err != nil {
			t.Fatal(err)
		}
	}
	r, err := l.Timeline()
	if err != nil || !slices.Equal(r.Trace, []int{2, 1, 1}) || !slices.Equal(r.Peaks, []int{2, 2, 1}) ||
		!slices.Equal(r.Shortfall, []int64{0, 1, 7}) || r.BelowNS != 8 || *r.FirstDip != second {
		t.Fatal(err, r)
	}
	for _, trace := range []bool{false, true} {
		old, err := l.Summarize(trace)
		if err != nil || old.Peaks != nil || old.Shortfall != nil || trace != (old.Trace != nil) {
			t.Fatal("changed ordinary receipt", err)
		}
	}
}

func TestTimelineFromIndependentTicks(t *testing.T) {
	const steps = 20
	const unit = second / steps
	rng := rand.New(rand.NewPCG(1801, 207))
	for sampleIndex := 0; sampleIndex < 250; sampleIndex++ {
		ticks := rng.IntN(320) + 1
		table := make([][4]bool, ticks)
		w := sample(12)
		w.DurationNS = int64(ticks) * unit
		w.Target = rng.IntN(4) + 1
		ledger, err := New(w)
		if err != nil {
			t.Fatal(err)
		}
		for id := 0; id < w.Assignments; id++ {
			worker := rng.IntN(4)
			x := grant(strconv.Itoa(worker))
			x.UntilNS = w.DurationNS
			for i := 0; i < 3; i++ {
				lo := rng.IntN(ticks)
				hi := lo + 1 + rng.IntN(2*steps)
				x.Spans = append(x.Spans, span(int64(lo)*unit, int64(hi)*unit))
				for tick := lo; tick < min(hi, ticks); tick++ {
					table[tick][worker] = true
				}
			}
			if err = ledger.Add(Assignment{Owner: w.Owner, ID: strconv.Itoa(id), Attempts: []Attempt{x}}); err != nil {
				t.Fatal(err)
			}
		}
		r, err := ledger.Timeline()
		buckets := (ticks + steps - 1) / steps
		if err != nil || len(r.Trace) != buckets || len(r.Peaks) != buckets || len(r.Shortfall) != buckets {
			t.Fatal("incomplete series", err)
		}
		var sum int64
		for b := 0; b < buckets; b++ {
			low, high, below := 4, 0, 0
			for _, observed := range table[b*steps : min(ticks, (b+1)*steps)] {
				count := 0
				for _, yes := range observed {
					if yes {
						count++
					}
				}
				low, high = min(low, count), max(high, count)
				if count < w.Target {
					below++
				}
			}
			if low != r.Trace[b] || high != r.Peaks[b] || int64(below)*unit != r.Shortfall[b] {
				t.Fatalf("trial %d bucket %d disagrees with enumeration", sampleIndex, b)
			}
			sum += r.Shortfall[b]
		}
		if sum != r.BelowNS || slices.Min(r.Trace) != r.Minimum || slices.Max(r.Peaks) != r.Peak {
			t.Fatal("series does not reconcile")
		}
	}
}

func TestTimelineLongSilence(t *testing.T) {
	w := sample(1)
	w.DurationNS = day
	l, err := New(w)
	if err != nil {
		t.Fatal(err)
	}
	if err = l.Add(Assignment{Owner: w.Owner, ID: "silent"}); err != nil {
		t.Fatal(err)
	}
	r, err := l.Timeline()
	if err != nil || len(r.Trace) != 86400 || slices.Max(r.Peaks) != 0 || slices.Min(r.Shortfall) != second || r.BelowNS != day {
		t.Fatal("incorrect empty window", err)
	}
}
