package capacity

import (
	"bytes"
	"encoding/json"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func sample(n int) Window {
	return Window{Owner: Owner{"tenant", "workspace", "sponsor", "mission"}, Target: 1, DurationNS: 2 * second, MaxGapNS: second, Assignments: n}
}
func span(lo, hi int64) Span {
	return Span{StartNS: lo, EndNS: hi, Evidence: "test_progress", MaxGapNS: new(int64), UncertaintyNS: new(int64)}
}
func grant(id string, spans ...Span) Attempt {
	return Attempt{Worker: id, Generation: 1, Role: "worker", GrantedNS: 0, UntilNS: 2 * second, Spans: spans}
}
func measureForTest(t *testing.T, w Window, attempts ...[]Attempt) Summary {
	t.Helper()
	l, err := New(w)
	if err != nil {
		t.Fatal(err)
	}
	for i, a := range attempts {
		if err := l.Add(Assignment{Owner: w.Owner, ID: strconv.Itoa(i), Attempts: a}); err != nil {
			t.Fatal(err)
		}
	}
	result, err := l.Summarize(true)
	if err != nil {
		t.Fatal(err)
	}
	return result
}
func TestNanosecondHoleAndTiedEndpoints(t *testing.T) {
	a := grant("a", span(0, second), span(second, second+12))
	b := grant("b", span(second+13, 2*second))
	r := measureForTest(t, sample(2), []Attempt{a}, []Attempt{b})
	if r.Minimum != 0 || r.Peak != 1 || r.MeetsOverlap || r.BelowNS != 1 || *r.FirstDip != second+12 || !slices.Equal(r.Trace, []int{1, 0}) {
		t.Fatalf("missed 1 ns hole: %+v", r)
	}
	b.Spans[0].StartNS--
	r = measureForTest(t, sample(2), []Attempt{a}, []Attempt{b})
	if r.Minimum != 1 || r.Peak != 1 || r.Average != 1 || !r.MeetsOverlap {
		t.Fatalf("tied endpoints: %+v", r)
	}
}
func TestUnionWorkerAndFenceReplacement(t *testing.T) {
	w := sample(2)
	a := span(0, 2*second)
	b := span(second, 2*second)
	b.Evidence = "provider_execution"
	old, newer := grant("A", a, a), grant("B", b)
	newer.GrantedNS = second
	newer.Generation = 2
	r := measureForTest(t, w, []Attempt{old, newer}, []Attempt{grant("B", a, b)})
	if r.Minimum != 1 || r.Peak != 2 || r.Average != 1.5 || r.ModelMean != .5 || r.ToolMean != 1 || r.Population != 2 {
		t.Fatalf("counted overlapping work twice: %+v", r)
	}
}
func TestExcludeUnprovenAndExpiredWork(t *testing.T) {
	w := sample(3)
	raw := span(0, 2*second)
	skipped := []Span{}
	for _, kind := range []string{"queued", "opaque_request", "backoff", "poll", "idle", "heartbeat", "wait", ""} {
		s := raw
		s.Evidence = kind
		skipped = append(skipped, s)
	}
	missing := raw
	missing.MaxGapNS = nil
	gap := raw
	gap.MaxGapNS = new(int64)
	*gap.MaxGapNS = second + 1
	unknown := raw
	unknown.UncertaintyNS = nil
	skipped = append(skipped, missing, gap, unknown)
	coordinator := grant("lead", raw)
	coordinator.Role = "lead"
	definite := span(0, 2*second)
	*definite.UncertaintyNS = 10
	worker := grant("A", definite)
	worker.GrantedNS = 4
	worker.UntilNS = second
	r := measureForTest(t, w, []Attempt{coordinator}, []Attempt{grant("B", skipped...)}, []Attempt{worker})
	if r.Accepted != 1 || r.Excluded != len(skipped)+1 || r.Population != 1 || r.BelowNS != second+24 || r.Peak != 1 {
		t.Fatalf("unproven time was included: %+v", r)
	}
}
func TestIncompleteScopeAndDuplicateManifest(t *testing.T) {
	w := sample(2)
	l, _ := New(w)
	a := Assignment{Owner: w.Owner, ID: "A"}
	if err := l.Add(a); err != nil {
		t.Fatal(err)
	}
	if l.Add(a) == nil {
		t.Fatal("duplicate assignment accepted")
	}
	if _, err := l.Summarize(false); err == nil {
		t.Fatal("partial report")
	}
	a.ID = "B"
	a.Principal = "other"
	if l.Add(a) == nil {
		t.Fatal("mixed owners")
	}
	a.Owner = w.Owner
	a.Attempts = []Attempt{grant("a"), grant("b")}
	if l.Add(a) == nil {
		t.Fatal("duplicate generation accepted")
	}
}
func TestRecount(t *testing.T) {
	w := sample(1)
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	for _, v := range []any{w, Assignment{Owner: w.Owner, ID: "a", Attempts: []Attempt{grant("A", span(0, second))}}} {
		if err := enc.Encode(v); err != nil {
			t.Fatal(err)
		}
	}
	input := b.String()
	r, err := Recount(strings.NewReader(input), true)
	if err != nil || r.BelowNS != second {
		t.Fatal(r, err)
	}
	for _, src := range []string{"", input + "null", strings.Replace(input, "target", "unknown", 1), strings.Replace(input, "\n", " {}\n", 1), strings.Replace(input, "\"startNs\":0,", "", 1), strings.Replace(input, "\"grantedNs\":0,", "", 1), strings.Replace(input, "\"startNs\":0", "\"startNs\":5,\"startNs\":0", 1)} {
		if _, err := Recount(strings.NewReader(src), true); err == nil {
			t.Errorf("accepted malformed data %q", src)
		}
	}
}
func TestRandomIntervalsAgainstIndependentEnumeration(t *testing.T) {
	rng := rand.New(rand.NewPCG(92, 81))
	for run := 0; run < 500; run++ {
		w := sample(12)
		w.DurationNS = 80
		w.Target = rng.IntN(4) + 1
		attempts := make([][]Attempt, w.Assignments)
		var occupancy [80][4]bool
		for i := range attempts {
			worker := rng.IntN(4)
			a := grant(strconv.Itoa(worker))
			for j := 0; j < 4; j++ {
				lo := rng.IntN(100) - 10
				hi := lo + rng.IntN(36)
				uncertainty := rng.IntN(4)
				s := span(int64(lo), int64(hi))
				*s.UncertaintyNS = int64(uncertainty)
				a.Spans = append(a.Spans, s)
				for tick := max(0, lo) + uncertainty; tick < min(80, hi-uncertainty); tick++ {
					occupancy[tick][worker] = true
				}
			}
			attempts[i] = []Attempt{a}
		}
		r := measureForTest(t, w, attempts...)
		low, high, below := 4, 0, 0
		for _, row := range occupancy {
			n := 0
			for _, working := range row {
				if working {
					n++
				}
			}
			low = min(low, n)
			high = max(high, n)
			if n < w.Target {
				below++
			}
		}
		if r.Minimum != low || r.Peak != high || int(r.BelowNS) != below {
			t.Fatalf("run %d: %+v vs %d,%d,%d", run, r, low, high, below)
		}
	}
}
func TestScenarios(t *testing.T) {
	s := Scenario{Residents: 3500, Seed: 29, Seconds: 180, Target: 2500}
	var base Summary
	for _, f := range Faults {
		s.Fault = f
		r, err := Simulate(s, true)
		if err != nil {
			t.Fatal(err)
		}
		switch f {
		case "steady":
			base = r
			if !r.MeetsOverlap || r.Average != 2800 {
				t.Fatal(r)
			}
		case "duplicate-observations":
			if !slices.Equal(r.Trace, base.Trace) {
				t.Fatal("duplicates changed trace")
			}
		case "synchronized":
			if r.Minimum != 0 || r.Average != base.Average || r.BelowNS != 36*second {
				t.Fatal(r)
			}
		case "provider-outage", "incomplete-evidence", "quota-cut", "two-pools-lost":
			if r.MeetsOverlap {
				t.Fatal("missed capacity shortfall", f)
			}
		}
	}
}
