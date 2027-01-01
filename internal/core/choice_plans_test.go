package core

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/eoisa/ensemble/internal/capacity"
)

func TestRecordedDeviceAlias(t *testing.T) {
	c := &EvaluationChoice{Model: "isa-qwen3-4b"}
	m := Mission{EvaluationChoice: c}
	if m.validChoiceRoutes() || !m.validRecordedChoiceRoutes() {
		t.Fatal("archived alias must only be available to offline recounts")
	}
	c.Allocated = 1
	if m.validRecordedChoiceRoutes() {
		t.Fatal("device selection cannot allocate an account reading")
	}
	c.Allocated, c.Model = 0, "unverified"
	if m.validRecordedChoiceRoutes() {
		t.Fatal("unexpected device alias")
	}
}

// The clock starts on creation even though the lead has two model
// decisions left. Both options have the same limits and different work.
func TestChoicePlanCommitment(t *testing.T) {
	a, b := database(t), database(t)
	p := seed(t, a)
	in := choiceFixture(t, a, p)
	r := capacity.Request{Target: 4, After: 600, Seconds: 1800}
	in.Measurement = &r
	id, j := chooseLaunch(t, a, p, in)
	ctx := t.Context()
	initial := inspect(t, b, p, id).Mission
	c := initial.EvaluationChoice
	if len(c.Plans) != 2 || initial.Measurement != nil || c.Plans[0].ID == c.Plans[1].ID || c.Plans[0].Work == c.Plans[1].Work || c.Digest != initial.choiceDigest() {
		t.Fatal("missing distinct initial commitments")
	}
	for i, plan := range c.Plans {
		w := capacity.Window{Corpus: c.Options[i].Profile}
		if plan.Request != r || plan.Work != w.Commitment() || plan.Created != initial.Created.UTC().Format(time.RFC3339Nano) || plan.Revision != 1 || plan.Generation != 1 {
			t.Fatal(plan)
		}
	}
	if err := b.View(ctx, p, func(tx *Tx) error {
		if !tx.matchOffer(initial) {
			t.Fatal("uncommitted menu")
		}
		if _, err := tx.PlannedActivity(initial); !errors.Is(err, ErrMissing) {
			t.Fatal("started before agreement", err)
		}
		altered := initial
		copy := *c
		altered.EvaluationChoice = &copy
		copy.Plans = slices.Clone(c.Plans)
		copy.Plans[1].After++
		copy.Digest = altered.choiceDigest()
		if tx.matchOffer(altered) {
			t.Fatal("substituted time accepted")
		}
		copy.Plans = nil
		copy.Digest = altered.choiceDigest()
		if tx.matchOffer(altered) {
			t.Fatal("stripped plans accepted")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	choice := decisionChoice(in.EvaluationOffers[1].Source)
	chooseStart(t, a, j)
	if err := a.Complete(ctx, j, choice); err != nil {
		t.Fatal(err)
	}
	if proposed := inspect(t, b, p, id).Mission; proposed.Measurement != nil || proposed.Corpus != nil {
		t.Fatal("premature activation")
	}
	j = confirmJob(t, b, p, j, 2)
	chooseStart(t, b, j)
	if err := b.Complete(ctx, j, choice); err != nil {
		t.Fatal(err)
	}
	running := inspect(t, a, p, id).Mission
	if running.Measurement == nil || *running.Measurement != c.Plans[1] || running.Slots != initial.Slots {
		t.Fatal("changed commitment or slots")
	}
	if err := a.View(ctx, p, func(tx *Tx) error {
		active, err := tx.PlannedActivity(running)
		if err != nil {
			return err
		}
		w := active.Summary.Window
		if w.Plan != c.Plans[1] || active.Phase != "scheduled" || w.Owner != tx.measurementOwner(initial) {
			t.Fatal("different measurement")
		}
		if !running.MatchesChoice(c.Digest, w) || running.MatchesChoice(Digest([]byte("other")), w) {
			t.Fatal("wrong offline commitment")
		}
		wrong := w
		wrong.Workspace = "other"
		if running.MatchesChoice(c.Digest, wrong) {
			t.Fatal("different workspace accepted")
		}
		// Substitute another authorized plan and its corresponding package
		// and readings. The separate decision event must prevent this.
		altered := running
		copy := *running.EvaluationChoice
		altered.EvaluationChoice = &copy
		copy.Selected = 1
		first := *copy.First
		first.Option = 1
		copy.First = &first
		altered.Corpus = &copy.Options[0].Profile
		altered.Snapshot = copy.Options[0].Source
		altered.Measurement = &copy.Plans[0]
		if altered.MatchesChoice(c.Digest, w) {
			t.Fatal("other package accepted")
		}
		if _, err := tx.PlannedActivity(altered); !errors.Is(err, ErrConflict) {
			t.Fatal("swapped plans", err)
		}
		replacement, err := capacity.DeclareWork(w.Owner, capacity.Request{Target: 4, After: 601, Seconds: 1800}, running.Created, 1, 1, w.Plan.Context, time.Duration(w.MaxGapNS), w.Commitment())
		if err != nil {
			return err
		}
		altered = running
		altered.Measurement = &replacement
		if _, err := tx.PlannedActivity(altered); !errors.Is(err, ErrConflict) {
			t.Fatal("rewritten clock", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	jobs, grades := evaluationWorkers(t, b, p, 4)
	for _, job := range jobs {
		if job.Mission.EvaluationChoice != nil || job.Mission.Snapshot != running.Snapshot {
			t.Fatal("unrelated package exposed")
		}
	}
	if err := b.CompleteGrades(ctx, jobs, grades); err != nil {
		t.Fatal(err)
	}
	evaluationLead(t, a, p, "reduce")
	delivered := inspect(t, b, p, id).Mission
	if err := b.View(ctx, p, func(tx *Tx) error {
		active, err := tx.PlannedActivity(delivered)
		if err != nil {
			return err
		}
		if active.Phase != "early_finish" || active.Summary.Window.Plan != c.Plans[1] {
			t.Fatal("lead reset time")
		}
		page, err := tx.PlannedIntervals(delivered, "")
		if err != nil {
			return err
		}
		if page.Window.Plan != c.Plans[1] || page.Window.Final.Jobs != 4 || page.Window.Final.Cases != 16 {
			t.Fatal("wrong export")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
