package sandbox

import (
	"context"
	"errors"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/observed"
	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/workset"
	"github.com/tetratelabs/wazero"
)

// Share the compiled trusted checker, never an instance or guest memory.
// Each invocation gets its own anonymous instance and host progress record.
type Evaluator struct {
	digest  string
	runtime wazero.Runtime
	module  wazero.CompiledModule
}

func ValidateEvaluator(c config.Evaluator) error {
	_, err := readModule(config.Sandbox{Module: c.Module, Digest: c.Digest})
	return err
}
func OpenEvaluator(ctx context.Context, c config.Evaluator) (*Evaluator, error) {
	b, err := readModule(config.Sandbox{Module: c.Module, Digest: c.Digest})
	if err != nil {
		return nil, errors.New("unable to authenticate evaluation module")
	}
	r, m, err := compileChecker(ctx, b, wazero.NewRuntimeConfig())
	if err != nil {
		return nil, err
	}
	return &Evaluator{c.Digest, r, m}, nil
}

func (e *Evaluator) Close()         { _ = e.runtime.Close(context.Background()) }
func (e *Evaluator) Digest() string { return e.digest }

func (e *Evaluator) Run(ctx context.Context, j core.Job, approve core.DispatchGate) core.Outcome {
	m, x := j.Mission, j.Task
	deny := core.Outcome{Failure: "The protected evaluation or its inputs changed"}
	q, err := m.CorpusQuote(x)
	if err != nil || e.digest != m.Corpus.Checker || q.Provider != x.Provider || j.Reservation != 0 || approve == nil ||
		len(j.Artifacts)+len(j.Posts)+len(j.Messages)+len(j.Children) > 0 {
		return deny
	}
	if x.Pack == nil {
		if j.Checks != nil || j.Snapshot.ID != "" || len(j.Snapshot.Files) > 0 || approve(nil) != nil {
			return deny
		}
		kind := "partition"
		if x.Divided {
			kind = "reduce"
		}
		return core.Outcome{Action: core.Action{Kind: kind}}
	}
	info, err := j.Checks.Inspect(j.Snapshot)
	if err != nil || j.Snapshot.ID != m.Snapshot || j.Snapshot.Hash() != m.Corpus.Program || info.Count != x.Pack.Count ||
		info.Digest != x.Pack.Digest || info.Function != m.Corpus.Function || info.Path != m.Corpus.Path || approve(nil) != nil {
		return deny
	}
	passed, progress, err := e.check(ctx, j.Snapshot, j.Checks)
	if err != nil {
		return core.Outcome{Failure: err.Error()}
	}
	return core.Outcome{Action: core.Action{Kind: "grade"}, Tests: [2]observed.Capture{progress, {}},
		Grade: &workset.Grade{Entry: *x.Pack, Checker: e.digest, Passed: passed}}
}

func (e *Evaluator) check(ctx context.Context, source project.Snapshot, checks *project.FunctionChecks) (int, observed.Capture, error) {
	var s suite
	grade, err := invoke(context.WithValue(ctx, progressKey{}, &s), e.runtime, e.module, source, checks)
	progress := s.finish(len(checks.Cases))
	if err != nil || grade.Checks != len(checks.Cases) || progress.Empty() {
		return 0, observed.Capture{}, errors.New("a protected evaluation could not verify every check in this job")
	}
	return grade.Passed, progress, nil
}

// Replay runs a previously registered group offline. These results have
// no connection to the issued worker, request ledger or activity count.
func (e *Evaluator) Replay(ctx context.Context, set *workset.Prepared, n int) (int, error) {
	checks, err := set.Checks(n)
	if err != nil {
		return 0, err
	}
	pass, _, err := e.check(ctx, set.Source(), checks)
	return pass, err
}
