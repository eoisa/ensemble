package capacity

import (
	"errors"
	"math/rand/v2"
	"strconv"
)

// Scenario projects a proposed work schedule. This is a deterministic clock
// simulation, with no sleeping, billing, provider calls or synthetic tool jobs.
type Scenario struct {
	Residents int    `json:"residents"`
	Target    int    `json:"target"`
	Seconds   int    `json:"seconds"`
	Seed      uint64 `json:"seed"`
	Fault     string `json:"scenario"`
}

var Faults = []string{"steady", "synchronized", "one-pool-lost", "two-pools-lost", "provider-outage", "quota-cut", "duplicate-observations", "incomplete-evidence"}

func Simulate(s Scenario, trace bool) (Summary, error) {
	// Cap total generated data before allocating the simulation.
	if s.Residents < 1 || s.Residents > 50000 || s.Seconds < 1 || s.Seconds > 1800 || s.Target < 1 {
		return Summary{}, errors.New("expected 1–50000 residents, 1–1800 seconds, and a positive target")
	}
	known := false
	for _, f := range Faults {
		known = known || f == s.Fault
	}
	if !known {
		return Summary{}, errors.New("unknown scenario")
	}
	w := Window{Owner: Owner{Tenant: "synthetic", Workspace: "fixture", Principal: "operator", Mission: "simulated"}, Target: s.Target, DurationNS: int64(s.Seconds) * second, MaxGapNS: 2 * second, Assignments: s.Residents}
	l, err := New(w)
	if err != nil {
		return Summary{}, err
	}
	phases := rand.New(rand.NewPCG(s.Seed, 0x697361))
	measuredZero := int64(0)
	for i := 0; i < s.Residents; i++ {
		id := strconv.Itoa(i + 1)
		// Uniform, independently seeded phases. Keep pool identity independent
		// of the provider split so a pool loss affects both providers.
		phase := phases.Int64N(60) * second
		if s.Fault == "synchronized" {
			phase = 0
		}
		stop := w.DurationNS
		switch s.Fault {
		case "one-pool-lost":
			if i%14 == 0 {
				stop = 0
			}
		case "two-pools-lost":
			if i%14 < 2 {
				stop = 0
			}
		case "provider-outage":
			if i/14%2 == 0 {
				stop = w.DurationNS / 2
			}
		case "quota-cut":
			if i%4 == 0 {
				stop = w.DurationNS / 2
			}
		}
		attempt := Attempt{Worker: id, Role: "worker", Generation: 1, GrantedNS: -60 * second, UntilNS: stop}
		// One 30 s model call, one 18 s tool interval and 12 s uncredited.
		for at := phase - 60*second; at < stop; at += 60 * second {
			if at+48*second <= 0 {
				continue
			}
			model := Span{Evidence: "stream_output", StartNS: at, EndNS: at + 30*second, UncertaintyNS: &measuredZero, MaxGapNS: &measuredZero}
			tool := Span{Evidence: "runner_cpu", StartNS: model.EndNS, EndNS: model.EndNS + 18*second, UncertaintyNS: &measuredZero, MaxGapNS: &measuredZero}
			if s.Fault == "incomplete-evidence" && i%5 == 0 {
				model.Evidence = "opaque_request"
				tool.UncertaintyNS = nil
			}
			attempt.Spans = append(attempt.Spans, model, tool)
			if s.Fault == "duplicate-observations" && i%2 == 0 {
				attempt.Spans = append(attempt.Spans, model, tool)
			}
		}
		if err := l.Add(Assignment{Owner: w.Owner, ID: id, Attempts: []Attempt{attempt}}); err != nil {
			return Summary{}, err
		}
	}
	return l.Summarize(trace)
}
