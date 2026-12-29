package observed

import (
	"testing"
	"time"
)

func TestArrivalEvidence(t *testing.T) {
	origin := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	local := time.Now()
	at := func(ms int) time.Time { return local.Add(time.Duration(ms) * time.Millisecond) }
	sample := func(ms int) Sample {
		return Bracket(at(ms-1), at(ms+1), origin.Add(time.Duration(ms)*time.Millisecond))
	}
	var c Capture
	for _, ms := range []int{20, 55, 80, 1500, 3000, 3500, 4000} {
		c.Output(at(ms))
	}
	got := c.Project(origin, sample(10), sample(4200))
	if len(got) != 2 || got[0].StartNS != 20000000 || got[0].EndNS != 80000000 || got[1].StartNS != 3000000000 || got[1].EndNS != 4000000000 || *got[1].MaxGapNS != 500000000 || *got[0].UncertaintyNS < 3000000 {
		t.Fatal(got)
	}
	if len(c.Project(origin, sample(30), sample(4200))) != 0 || len(c.Project(origin, sample(10), sample(3900))) != 0 {
		t.Fatal("unbracketed evidence")
	}
	skew := Bracket(at(4199), at(4201), origin.Add(10*time.Second))
	if len(c.Project(origin, sample(10), skew)) != 0 || len(c.Project(origin, Sample{}, sample(4200))) != 0 {
		t.Fatal("bad clock accepted")
	}
	c.Output(at(100))
	if !c.Empty() || len(c.Project(origin, sample(10), sample(4200))) != 0 {
		t.Fatal("backwards clock")
	}
}

func TestNoCreditForGapsOrBursts(t *testing.T) {
	start := time.Now()
	var c Capture
	for _, d := range []time.Duration{0, time.Microsecond, 2 * time.Second, 4 * time.Second} {
		c.Output(start.Add(d))
	}
	a := Bracket(start, start, start)
	end := start.Add(5 * time.Second)
	if len(c.Project(start, a, Bracket(end, end, end))) != 0 {
		t.Fatal("singletons or insufficient precision counted")
	}
	var full Capture
	for i := range maxSegments + 1 {
		full.Output(start.Add(time.Duration(i) * 2 * MaxGap))
	}
	if !full.Empty() {
		t.Fatal("unbounded evidence")
	}
}
