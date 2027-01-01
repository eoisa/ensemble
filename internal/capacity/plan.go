package capacity

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
)

// Request is a measurement, never a request for slots or money.
type Request struct {
	Target  int `json:"target"`
	After   int `json:"afterSeconds"`
	Seconds int `json:"durationSeconds"`
}

// Plan binds the desired window to work chosen before any workers start.
// The digest detects inconsistent headers or records. It does not authenticate
// the collector. Keep the service's original audit entry separately.
type Plan struct {
	Request
	Revision   int    `json:"revision"`
	Generation int    `json:"generation"`
	Created    string `json:"created"`
	Context    string `json:"context"`
	Work       string `json:"work,omitempty"`
	MaxGapNS   int64  `json:"maxGapNs"`
	ID         string `json:"id"`
}

func (r Request) Validate() error {
	if r.Target < 1 || r.Target > 25000 || r.After < 0 || r.After > 3600 || r.Seconds < 1 || r.Seconds > 1800 {
		return errors.New("choose 1–25,000 workers, a delay of 0–3,600 seconds and a duration of 1–1,800 seconds")
	}
	return nil
}

func Declare(owner Owner, r Request, created time.Time, revision, generation int, context string, gap time.Duration) (Plan, error) {
	return DeclareWork(owner, r, created, revision, generation, context, gap, "")
}
func DeclareWork(owner Owner, r Request, created time.Time, revision, generation int, context string, gap time.Duration, work string) (Plan, error) {
	if err := r.Validate(); err != nil {
		return Plan{}, err
	}
	if _, err := hex.DecodeString(context); err != nil || len(context) != sha256.Size*2 || created.IsZero() || revision < 1 || generation < 1 || gap <= 0 || gap > time.Second {
		return Plan{}, errors.New("invalid measurement context")
	}
	p := Plan{Work: work, Request: r, Revision: revision, Generation: generation, Created: created.UTC().Format(time.RFC3339Nano), Context: context, MaxGapNS: gap.Nanoseconds()}
	// This v1 digest tag is part of the archived evidence format.
	data, err := json.Marshal([]any{"isa.capacity.plan.v1", owner, p})
	if err != nil {
		return Plan{}, err
	}
	h := sha256.Sum256(data)
	p.ID = hex.EncodeToString(h[:])
	return p, nil
}

func (w Window) checkPlan() error {
	p := w.Plan
	if p == (Plan{}) {
		return nil
	}
	created, err := time.Parse(time.RFC3339Nano, p.Created)
	if err == nil {
		check, e := DeclareWork(w.Owner, p.Request, created, p.Revision, p.Generation, p.Context, time.Duration(w.MaxGapNS), w.Commitment())
		if e == nil && check == p && w.Target == p.Target && w.DurationNS == int64(p.Seconds)*second {
			return nil
		}
	}
	return errors.New("measurement window does not match the plan")
}

// Shift changes only the clock origin, preserving the original lease bounds,
// entire attempts, gaps and uncertainty. The normal ledger performs clipping.
func (a *Assignment) Shift(p Plan) {
	delta := int64(p.After) * second
	a.PlanID = p.ID
	for i := range a.Attempts {
		t := &a.Attempts[i]
		t.GrantedNS -= delta
		t.UntilNS -= delta
		for j := range t.Spans {
			t.Spans[j].StartNS -= delta
			t.Spans[j].EndNS -= delta
		}
	}
}
