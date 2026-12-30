package observed

import (
	"testing"
	"time"
)

func TestTransferBrackets(t *testing.T) {
	sent := time.Now()
	origin := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	begin := time.Unix(42, 0)
	var c Capture
	for _, at := range []time.Duration{100, 400, 700, 2000, 2400} {
		c.Output(begin.Add(at * time.Millisecond))
	}
	transit := c.Export(begin, begin.Add(2500*time.Millisecond))
	if len(transit.Parts) != 2 {
		t.Fatal(transit)
	}
	receive := sent.Add(2600*time.Millisecond + 1)
	got := transit.Receive(sent, receive)
	if got.Empty() || len(got.parts) != 2 || got.transit != 50*time.Millisecond+1 {
		t.Fatal("lost gap or insufficient timing margin")
	}
	projection := got.ProjectMatrix(origin, Bracket(sent, sent, origin), Bracket(receive, receive, origin.Add(receive.Sub(sent))))
	if len(projection) != 2 || projection[0].StartNS != 150_000_000 || projection[0].EndNS != 750_000_000 || *projection[0].MaxGapNS != 300_000_000 || *projection[0].UncertaintyNS < 51_000_001 ||
		projection[1].StartNS-projection[0].EndNS != 1_300_000_000 {
		t.Fatal(projection)
	}
	// Simulated process latency consumes the entire evidence interval.
	late := sent.Add(5 * time.Second)
	if timing := transit.Receive(sent, late).ProjectMatrix(origin, Bracket(sent, sent, origin), Bracket(late, late, origin.Add(5*time.Second))); len(timing) != 0 {
		t.Fatal("activity credited despite excessive uncertainty")
	}
	if !transit.Receive(sent, sent.Add(time.Second)).Empty() {
		t.Fatal("execution outside parent bracket")
	}
	for _, bad := range []Offset{
		{-1, 0, 1}, {0, 0, 1}, {0, 1, 2}, {2, 1, 1}, {0, 1, 0}, {0, 3 * time.Second, 1},
		{0, 2 * time.Second, MaxGap + 1}, {0, 1500 * time.Millisecond, 200 * time.Millisecond},
	} {
		copy := transit
		copy.Parts = []Offset{bad, transit.Parts[1]}
		if !copy.Receive(sent, receive).Empty() {
			t.Fatalf("invalid time record accepted: %v", bad)
		}
	}
}
