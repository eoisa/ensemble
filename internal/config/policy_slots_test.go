package config

import (
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/workset"
	"testing"
)

func TestPolicySlots(t *testing.T) {
	w := Workspace{Policy: core.Workspace{MaxWorkers: 5000}, Evaluator: &Evaluator{Engine: workset.PolicyEngine, Matrix: &workset.MatrixLimits{Cases: 100, JobSeconds: 10, WorkerSeconds: 100}}}
	for _, n := range []int{1, 512, 513, 2600, 4096} {
		if !w.AllowsSlots(n, 1) {
			t.Fatalf("refused %d", n)
		}
	}
	for _, args := range [][2]int{{0, 1}, {-1, 1}, {4097, 1}, {513, 2}, {2600, 0}} {
		if w.AllowsSlots(args[0], args[1]) {
			t.Fatal("accepted", args)
		}
	}
	for _, mutate := range []func(*Workspace){
		func(a *Workspace) { a.Evaluator = nil },
		func(a *Workspace) { a.Evaluator = &Evaluator{} },
		func(a *Workspace) { a.Evaluator = &Evaluator{Engine: workset.PolicyEngine} },
		func(a *Workspace) { a.Tools = []Tool{{}} },
		func(a *Workspace) { a.GitHub = &GitHub{} },
		func(a *Workspace) { a.Routes = map[string]Route{"lead": {}} },
		func(a *Workspace) { a.Sandbox = &Sandbox{} },
		func(a *Workspace) { a.Policy.MaxWorkers = 512 },
	} {
		c := w
		mutate(&c)
		if c.AllowsSlots(513, 1) || !c.AllowsSlots(512, 1) {
			t.Fatal("wrong process limit")
		}
	}
}
