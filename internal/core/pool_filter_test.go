package core

import (
	"errors"
	"testing"
)

func TestDevicePoolRouting(t *testing.T) {
	a, b := database(t), database(t)
	p := seed(t, a)
	ctx := t.Context()
	in := choiceFixture(t, a, p)
	var id string
	mustWrite(t, a, p, func(tx *Tx) error { r, err := tx.Create(in); id = r.ID; return err })
	// Both pools see the same mission. A claim from the wrong pool must
	// not call a provider, mark a failed route or consume a lease.
	skip := func(s *Store, pool AssignmentPool) {
		t.Helper()
		jobs, err := s.ClaimBatchFor(ctx, p.Scope, func(Scope, Mission, Task) (Quote, error) {
			t.Error("called incompatible provider")
			return Quote{}, ErrDenied
		}, 1, pool)
		if !errors.Is(err, ErrIdle) || len(jobs) != 0 {
			t.Fatal(err)
		}
	}
	if _, err := a.ClaimBatchFor(ctx, p.Scope, evaluationPrice, 1, AssignmentPool(99)); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		skip(b, NonDeviceTasks)
		leased, err := a.ClaimBatchFor(ctx, p.Scope, evaluationPrice, 1, OnDeviceTasks)
		if err != nil || len(leased) != 1 || !leased[0].Mission.ChoosingEvaluation() {
			t.Fatal("missing lead", err)
		}
		chooseStart(t, a, leased[0])
		if err := a.Complete(ctx, leased[0], decisionChoice(in.EvaluationOffers[1].Source)); err != nil {
			t.Fatal(err)
		}
	}
	skip(a, OnDeviceTasks)
	jobs, err := b.ClaimBatchFor(ctx, p.Scope, evaluationPrice, 4, NonDeviceTasks)
	if err != nil || len(jobs) != 4 {
		t.Fatal("handoff", err)
	}
	for _, j := range jobs {
		if j.Mission.EvaluationChoice != nil || j.Task.Provider != CorpusChecker || j.Task.Pack == nil || j.Mission.ID != id {
			t.Fatal("unrelated package or model grant")
		}
	}
	if m := inspect(t, b, p, id).Mission; m.State != "running" || m.DeviceTurns != 2 || m.Spent != 0 || m.Held != 0 {
		t.Fatal("role filtering changed authorization")
	}
}
