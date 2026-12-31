package core

import (
	"github.com/eoisa/isa-harness/internal/capacity"
)

// Declare every possible work commitment against the same task owner,
// mission and creation time, before issuing either model request. Take
// all context digests before attaching any plans to the common catalog.
func (t *Tx) declareAlternatives(m *Mission, r capacity.Request, sources []storedSource) error {
	c := m.EvaluationChoice
	if c == nil || len(c.Options) != len(sources) || len(sources) < 2 || len(c.Plans) != 0 || m.Measurement != nil {
		return ErrDenied
	}
	plans := make([]capacity.Plan, len(sources))
	for i, source := range sources {
		option := c.Options[i]
		candidate := *m
		candidate.Snapshot = option.Source
		candidate.Corpus = &option.Profile
		if err := t.declareActivity(&candidate, r, source); err != nil {
			return err
		}
		plans[i] = *candidate.Measurement
	}
	c.Plans = plans
	c.Digest = m.choiceDigest()
	return nil
}

// The offer is immutable even if a cached mission is replaced with a
// different, internally consistent menu. Check this on each reading.
func (t *Tx) matchOffer(m Mission) bool {
	c := m.EvaluationChoice
	var e Event
	if c == nil || c.Digest != m.choiceDigest() || !t.read(`SELECT data FROM isa.events
     WHERE tenant=$1 AND space=$2 AND mission=$3 AND data->>'kind'='evaluation.offered'
     ORDER BY seq LIMIT 1`, &e, t.Tenant, t.Space, m.ID) ||
		e.Actor != m.Owner || e.Detail != c.Digest || !e.At.Equal(m.Created) {
		return false
	}
	if len(c.Plans) == 0 {
		return true
	}
	return len(c.Plans) == len(c.Options) && t.matchInitialPlan(m, "activity.offered", c.Digest)
}

func (t *Tx) matchInitialPlan(m Mission, kind, digest string) bool {
	var event Event
	return t.read(`SELECT data FROM isa.events WHERE tenant=$1 AND space=$2 AND mission=$3 ORDER BY seq LIMIT 1 OFFSET 1`, &event, t.Tenant, t.Space, m.ID) &&
		event.Kind == kind && event.Detail == digest && event.Actor == m.Owner && event.At.Equal(m.Created)
}

// Both the original commitment and the selection precede dispatch.
// A different member of the same approved menu is not interchangeable.
func (t *Tx) matchActivity(m Mission, p capacity.Plan) bool {
	c := m.EvaluationChoice
	if c == nil {
		return t.matchInitialPlan(m, "activity.planned", p.ID)
	}
	if m.Mode != Evaluation || m.Corpus == nil || c.First == nil || c.Decided == nil || c.Disagreement != 0 ||
		c.Selected < 1 || c.Selected > len(c.Plans) || c.First.Option != c.Selected || !ValidID(c.First.Attempt) ||
		!ValidID(c.Attempt) || c.First.Attempt == c.Attempt || c.First.At.Before(m.Created) || c.Decided.Before(c.First.At) ||
		c.Plans[c.Selected-1] != p || !t.matchOffer(m) {
		return false
	}
	option := c.Options[c.Selected-1]
	if m.Snapshot != option.Source || *m.Corpus != option.Profile {
		return false
	}
	var e Event
	return t.read(`SELECT data FROM isa.events WHERE tenant=$1 AND space=$2 AND mission=$3 AND data->>'kind'='activity.chosen' ORDER BY seq LIMIT 1`, &e, t.Tenant, t.Space, m.ID) &&
		e.Actor == c.Attempt && e.Subject == option.Source && e.Detail == p.ID && e.At.Equal(*c.Decided)
}
