package capacity

import (
	"bytes"
	"encoding/json"
	"math/rand/v2"
	"reflect"
	"strconv"
	"testing"
)

func gapExport(t *testing.T, w Window, jobs ...[]Attempt) []byte {
	t.Helper()
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	if err := enc.Encode(w); err != nil {
		t.Fatal(err)
	}
	for i, a := range jobs {
		if err := enc.Encode(Assignment{Owner: w.Owner, ID: strconv.Itoa(i), Attempts: a}); err != nil {
			t.Fatal(err)
		}
	}
	return b.Bytes()
}

func withProgress(start, end, gap int64) Span {
	s := span(start, end)
	*s.MaxGapNS = gap
	return s
}

func TestGapAnalysis(t *testing.T) {
	w := sample(4)
	w.DurationNS, w.MaxGapNS, w.Target = 20, 10, 2
	stale := grant("stale", withProgress(0, 20, 1))
	fresh := grant("fresh", withProgress(10, 20, 7))
	fresh.Generation = 2
	fresh.GrantedNS = 10
	// stale is clipped at 10. Until that instant, both observations of
	// worker A together count once. The request marked "lead" never counts.
	lead := grant("extra", withProgress(0, 20, 0))
	lead.Role = "lead"
	data := gapExport(t, w, []Attempt{stale, fresh}, []Attempt{grant("A", withProgress(0, 20, 3))},
		[]Attempt{grant("A", withProgress(0, 20, 5))}, []Attempt{lead})
	s, a, err := RecountGaps(bytes.NewReader(data), false, true, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	regular, err := RecountTimeline(bytes.NewReader(data), nil, "")
	if err != nil || !reflect.DeepEqual(s, regular) || s.Minimum != 2 || s.Peak != 2 || s.Excluded != 1 {
		t.Fatalf("primary result changed %+v %v", s, err)
	}
	if a.Support == nil || a.Support.Witness == nil || *a.Support.Witness != 10 || a.Support.Tightest != (GapBound{7, 2, 0}) {
		t.Fatalf("wrong support %+v", a.Support)
	}
	if a.Bounds[1] != (GapBound{5, 1, 10}) {
		t.Fatalf("bounds %+v", a.Bounds)
	}
	if _, a, err = RecountGaps(bytes.NewReader(data), false, false, nil, "different"); err == nil || a != nil {
		t.Fatal("plan mismatch")
	}
	if _, a, err = RecountGaps(bytes.NewReader(data[:bytes.LastIndexByte(data[:len(data)-1], '\n')+1]), false, false, nil, ""); err == nil || a != nil {
		t.Fatal("missing job")
	}
}

func TestGapAnalysisMargins(t *testing.T) {
	w := sample(1)
	w.MaxGapNS = 1
	s := withProgress(-1, w.DurationNS+1, 0)
	*s.UncertaintyNS = 1
	v := grant("x", s)
	v.GrantedNS = -1
	v.UntilNS = w.DurationNS + 1
	run := func() *GapAnalysis {
		_, a, err := RecountGaps(bytes.NewReader(gapExport(t, w, []Attempt{v})), false, false, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	a := run()
	if a.Support == nil || a.Support.Witness != nil || a.Support.Tightest.MaxGapNS != 0 || len(a.Bounds) != 2 {
		t.Fatalf("zero gap %+v", a)
	}
	v.UntilNS--
	if a = run(); a.Support != nil || a.Bounds[1].BelowNS != 1 {
		t.Fatalf("ignored one nanosecond %+v", a)
	}
	v.Spans[0].MaxGapNS = nil
	if a = run(); a.Support != nil || a.Bounds[1].BelowNS != w.DurationNS {
		t.Fatal("missing telemetry")
	}
}

// Independent enumeration over every nanosecond and every candidate
// cutoff includes simultaneous endpoints, repeated workers and holes.
func TestGapAnalysisEnumeration(t *testing.T) {
	rng := rand.New(rand.NewPCG(306, 415))
	for trial := 0; trial < 250; trial++ {
		w := sample(9)
		w.DurationNS, w.MaxGapNS, w.Target = 20, 9, 1+rng.IntN(4)
		var mask [10][20][4]bool
		var jobs [][]Attempt
		for i := 0; i < w.Assignments; i++ {
			worker := rng.IntN(4)
			a := grant(strconv.Itoa(worker))
			for j := 0; j < 4; j++ {
				low := rng.IntN(22) - 2
				high := low + rng.IntN(21)
				gap := rng.IntN(12)
				margin := rng.IntN(2)
				s := withProgress(int64(low), int64(high), int64(gap))
				*s.UncertaintyNS = int64(margin)
				if i%2 == 0 {
					s.Evidence = "stream_output"
				}
				a.Spans = append(a.Spans, s)
				for g := gap; g < 10; g++ {
					for tick := max(low, 0) + margin; tick < min(high-margin, 20); tick++ {
						mask[g][tick][worker] = true
					}
				}
			}
			jobs = append(jobs, []Attempt{a})
		}
		var expected [10]GapBound
		var miss [10]int64
		need := -1
		for limit, window := range mask {
			bound := GapBound{MaxGapNS: int64(limit), Minimum: 4}
			for at, active := range window {
				n := 0
				for _, v := range active {
					if v {
						n++
					}
				}
				bound.Minimum = min(bound.Minimum, n)
				if n < w.Target {
					if bound.BelowNS == 0 {
						miss[limit] = int64(at)
					}
					bound.BelowNS++
				}
			}
			expected[limit] = bound
			if need < 0 && bound.BelowNS == 0 {
				need = limit
			}
		}
		_, got, err := RecountGaps(bytes.NewReader(gapExport(t, w, jobs...)), false, false, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range got.Bounds {
			if expected[row.MaxGapNS] != row {
				t.Fatalf("trial %d expected %+v got %+v", trial, expected[row.MaxGapNS], row)
			}
		}
		if (got.Support != nil) != (need >= 0) || need >= 0 && got.Support.Tightest != expected[need] || need > 0 && (got.Support.Witness == nil || *got.Support.Witness != miss[need-1]) {
			t.Fatalf("trial %d expected cutoff %d got %+v", trial, need, got.Support)
		}
	}
}
