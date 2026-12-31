package core

import (
	"time"

	"github.com/eoisa/isa-harness/internal/capacity"
	"github.com/eoisa/isa-harness/internal/observed"
	"github.com/eoisa/isa-harness/internal/workset"
)

func (t *Tx) measurementOwner(m Mission) capacity.Owner {
	return capacity.Owner{Tenant: t.Tenant, Workspace: t.Space, Principal: m.Owner, Mission: m.ID}
}

func (t *Tx) declareActivity(m *Mission, r capacity.Request, source storedSource) error {
	if t.Actor.Role == "service" {
		return ErrDenied
	}
	if err := r.Validate(); err != nil {
		return invalid(err.Error())
	}
	// Bind an opaque checksum of the original request, source content, provider
	// routes, permissions and starting limits. Later approvals cannot move time.
	var work capacity.Window
	if m.Corpus != nil {
		work.Corpus = *m.Corpus
	}
	gap := observed.MaxGap
	if work.Corpus.Engine == workset.PolicyEngine {
		gap = observed.PolicyGap
	}
	p, err := capacity.DeclareWork(t.measurementOwner(*m), r, m.Created, m.Revision, m.Generation,
		fingerprint([]any{m, fingerprint(source)}), gap, work.Commitment())
	if err != nil {
		return ErrInvalid
	}
	m.Measurement = &p
	return nil
}

func (t *Tx) usePlan(m Mission, w *capacity.Window) error {
	if m.Measurement == nil {
		return ErrMissing
	}
	p := *m.Measurement
	if p.Revision != m.Revision || p.Generation != m.Generation || p.Created != m.Created.UTC().Format(time.RFC3339Nano) || p.MaxGapNS != w.MaxGapNS {
		return ErrConflict
	}
	// Creation writes the plan immediately after mission.created, before any
	// lead action. A replacement in a mutable mission row cannot change it.
	var event Event
	if !t.read(`SELECT data FROM isa.events WHERE tenant=$1 AND space=$2 AND mission=$3 ORDER BY seq LIMIT 1 OFFSET 1`, &event, t.Tenant, t.Space, m.ID) ||
		event.Kind != "activity.planned" || event.Detail != p.ID || event.Actor != m.Owner || !event.At.Equal(m.Created) {
		return ErrConflict
	}
	w.Plan = p
	w.Target = p.Target
	w.DurationNS = int64(p.Seconds) * int64(time.Second)
	// The export must reject inconsistent fields before returning the first page.
	if _, err := capacity.New(*w); err != nil {
		return ErrConflict
	}
	return nil
}

func measurementPhase(m Mission, now time.Time) string {
	p := m.Measurement
	begin := m.Created.Add(time.Duration(p.After) * time.Second)
	end := begin.Add(time.Duration(p.Seconds) * time.Second)
	if m.Terminal() {
		if m.State != "delivered" {
			return "incomplete"
		}
		if m.Updated.Before(end) {
			return "early_finish"
		}
		return "complete"
	}
	if now.Before(begin) {
		return "scheduled"
	}
	if now.Before(end) {
		return "counting"
	}
	return "settling"
}
