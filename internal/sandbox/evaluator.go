package sandbox

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/observed"
	"github.com/eoisa/ensemble/internal/policy"
	"github.com/eoisa/ensemble/internal/project"
	"github.com/eoisa/ensemble/internal/workset"
	"github.com/tetratelabs/wazero"
)

// Share the compiled trusted checker, never an instance or guest memory.
// Each invocation gets its own anonymous instance and host progress record.
type Evaluator struct {
	share    bool
	stopped  sync.Once
	engine   string
	policies policyCache
	digest   string
	runtime  wazero.Runtime
	module   wazero.CompiledModule
	process  *matrixProcess
	lazy     func() error
}

func ValidateEvaluator(c config.Evaluator) error {
	if c.Engine != "" {
		return validatePolicy(c)
	}
	_, err := readModule(config.Sandbox{Module: c.Module, Digest: c.Digest})
	return err
}
func OpenEvaluator(ctx context.Context, c config.Evaluator) (*Evaluator, error) {
	if c.Engine != "" {
		if err := validatePolicy(c); err != nil {
			return nil, err
		}
		return &Evaluator{digest: c.Digest, engine: c.Engine}, nil
	}
	b, err := readModule(config.Sandbox{Module: c.Module, Digest: c.Digest})
	if err != nil {
		return nil, errors.New("unable to authenticate evaluation module")
	}
	r, m, err := compileChecker(ctx, b, c.Digest, wazero.NewRuntimeConfig())
	if err != nil {
		return nil, err
	}
	return &Evaluator{digest: c.Digest, runtime: r, module: m}, nil
}

// OpenMatrixWorker authenticates one module. The child compiles the
// approved checker before readiness. Only a separate, fixed corpus would
// also need the in-process runtime. Do not delay matrix recovery for it.
func OpenMatrixWorker(ctx context.Context, c config.Evaluator, parallelism, slots int) (*Evaluator, error) {
	if c.Engine != "" {
		e, err := OpenEvaluator(ctx, c)
		if err != nil {
			return nil, err
		}
		if err = e.startChild(ctx, nil, parallelism, slots); err != nil {
			return nil, err
		}
		return e, nil
	}
	b, err := readModule(config.Sandbox{Module: c.Module, Digest: c.Digest})
	if err != nil {
		return nil, errors.New("unable to authenticate evaluation module")
	}
	e := &Evaluator{digest: c.Digest}
	if err := e.startChild(ctx, b, parallelism, slots); err != nil {
		return nil, err
	}
	e.lazy = sync.OnceValue(func() error {
		r, m, err := compileChecker(ctx, b, c.Digest, wazero.NewRuntimeConfig())
		if err == nil {
			e.runtime = r
			e.module = m
		}
		return err
	})
	return e, nil
}

func (e *Evaluator) Close() {
	if e.process != nil {
		e.process.close()
	}
	if e.runtime != nil {
		_ = e.runtime.Close(context.Background())
	}
}
func (e *Evaluator) Digest() string { return e.digest }

func (e *Evaluator) Run(ctx context.Context, j core.Job, approve core.DispatchGate) core.Outcome {
	m, x := j.Mission, j.Task
	deny := core.Outcome{Failure: "The protected evaluation or its inputs changed"}
	q, err := m.CorpusQuote(x)
	if err != nil || !e.Matches(*m.Corpus) || q.Provider != x.Provider || j.Reservation != 0 || approve == nil ||
		len(j.Artifacts)+len(j.Posts)+len(j.Messages)+len(j.Children) > 0 {
		return deny
	}
	if x.Pack == nil {
		if j.Checks != nil || j.Matrix != nil || j.Snapshot.ID != "" || len(j.Snapshot.Files) > 0 || approve(nil) != nil {
			return deny
		}
		kind := "partition"
		if x.Divided {
			kind = "reduce"
		}
		return core.Outcome{Action: core.Action{Kind: kind}}
	}
	if m.Corpus.Matrix != "" {
		table, err := j.Matrix.Compile(m.Corpus.Manifest)
		if err != nil || j.Checks != nil || j.Snapshot.ID != m.Snapshot || j.Snapshot.Hash() != m.Corpus.Program || !m.Corpus.Accepts(*x.Pack) || approve(nil) != nil {
			return deny
		}
		var passed int
		var progress observed.Capture
		if e.process == nil {
			passed, progress, err = e.series(ctx, j.Snapshot, table, *x.Pack, m.Corpus.JobSeconds)
		} else {
			passed, progress, err = e.process.run(ctx, matrixInput{Source: j.Snapshot, Matrix: j.Matrix, Manifest: m.Corpus.Manifest, Entry: *x.Pack})
		}
		if err != nil {
			// Abandon every interrupted page. Only the two host deadlines
			// can propose a new start of this immutable, side-effect-free
			// job. The controller checks live authority and the remaining
			// shared allowance again before issuing a new attempt.
			_, hostExpired := err.(matrixHostTimeout)
			// Expose the first stop per checker even when large-scale
			// cancellation prevents settlement. Never log inputs or guest errors.
			e.stopped.Do(func() {
				var detail matrixStop
				if t, ok := err.(matrixHostTimeout); ok {
					detail, _ = t.error.(matrixStop)
				} else {
					detail, _ = err.(matrixStop)
				}
				if detail.reason != "" {
					slog.Warn("first matrix stop", "reason", detail.reason, "completed", detail.completed, "count", detail.count)
				} else {
					slog.Warn("first matrix stop", "reason", "checker unavailable")
				}
			})
			return core.Outcome{Failure: err.Error(), Retryable: hostExpired && m.MatrixRetries < m.Corpus.Retries}
		}
		return core.Outcome{Action: core.Action{Kind: "grade"}, Tests: [2]observed.Capture{progress, {}}, Grade: &workset.Grade{Entry: *x.Pack, Checker: e.digest, Passed: passed}}
	}
	if j.Matrix != nil {
		return deny
	}
	info, err := j.Checks.Inspect(j.Snapshot)
	if err != nil || j.Snapshot.ID != m.Snapshot || j.Snapshot.Hash() != m.Corpus.Program || info.Count != x.Pack.Count ||
		info.Digest != x.Pack.Digest || info.Function != m.Corpus.Function || (j.Checks.ObjectFields != nil) != m.Corpus.ObjectInput || len(j.Checks.Helpers) != m.Corpus.HelperCount || len(j.Snapshot.Files) != 1+m.Corpus.HelperCount || info.Path != m.Corpus.Path || approve(nil) != nil {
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
	if e.lazy != nil && e.lazy() != nil {
		return 0, observed.Capture{}, errEngine
	}
	s := suite{share: e.share}
	grade, err := invoke(context.WithValue(ctx, progressKey{}, &s), e.runtime, e.module, source, checks)
	progress := s.finish(len(checks.Cases))
	if errors.Is(err, errPageTimeout) {
		return 0, observed.Capture{}, errPageTimeout
	}
	if err == context.Canceled {
		return 0, observed.Capture{}, context.Canceled
	}
	if err != nil || grade.Checks != len(checks.Cases) || progress.Empty() {
		return 0, observed.Capture{}, errors.New("a protected evaluation could not verify every check in this job")
	}
	return grade.Passed, progress, nil
}

// OpenBaseline uses an interpreter, as does a verifier that has no
// matching compiled evaluator. Small surveys seldom amortize JIT setup.
func OpenBaseline(ctx context.Context, c config.Evaluator) (*Evaluator, error) {
	r, module, err := openChecker(ctx, config.Sandbox{Module: c.Module, Digest: c.Digest})
	if err != nil {
		return nil, err
	}
	return &Evaluator{digest: c.Digest, runtime: r, module: module}, nil
}

// Baseline reproduces one defect before selecting an area of work. The
// checks and their source must come from the same reviewed snapshot. No
// assignment exists yet and this earns no worker activity credit.
func (e *Evaluator) Baseline(ctx context.Context, source project.Snapshot, checks *project.FunctionChecks) (int, error) {
	if err := source.Validate(); err != nil {
		return 0, err
	}
	if _, err := checks.Inspect(source); err != nil {
		return 0, err
	}
	passed, _, err := e.check(ctx, source, checks)
	return passed, err
}

// Replay runs a previously registered group offline. These results have
// no connection to the issued worker, request ledger or activity count.
func (e *Evaluator) Replay(ctx context.Context, set *workset.Prepared, n int) (int, error) {
	if e.engine != set.Manifest().Engine {
		return 0, errEngine
	}
	if m := set.Manifest(); m.Matrix != "" {
		table, err := set.Matrix().Compile(m)
		entry, ok := set.Entry(n)
		if err != nil || !ok {
			return 0, errors.New("invalid matrix or group")
		}
		passed, _, err := e.walkPages(ctx, set.Source(), table, entry, m.JobSeconds, func(n int) { observed.PageComplete(ctx, n) }, nil, false)
		return passed, err
	}
	checks, err := set.Checks(n)
	if err != nil {
		return 0, err
	}
	pass, _, err := e.check(ctx, set.Source(), checks)
	return pass, err
}

// A matrix job runs pages in order on one executor. An incomplete page,
// a deadline or a cancellation prevents the entire grade from settling.
func (e *Evaluator) series(ctx context.Context, source project.Snapshot, table *workset.Table, entry workset.Entry, seconds int) (int, observed.Capture, error) {
	return e.walk(ctx, source, table, entry, seconds, func(n int) { observed.PageComplete(ctx, n) }, nil)
}
func (e *Evaluator) walk(ctx context.Context, source project.Snapshot, table *workset.Table, entry workset.Entry, seconds int, completed func(int), failed func(error, error)) (int, observed.Capture, error) {
	return e.walkPages(ctx, source, table, entry, seconds, completed, failed, true)
}
func (e *Evaluator) walkPages(ctx context.Context, source project.Snapshot, table *workset.Table, entry workset.Entry, seconds int, completed func(int), failed func(error, error), cooperate bool) (int, observed.Capture, error) {
	deadline, cancel := context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
	defer cancel()
	var progress observed.Capture
	total, passed := 0, 0
	var job *policy.Job
	if e.engine == workset.PolicyEngine {
		progress = observed.PolicyCapture()
		var err error
		job, err = e.policies.start(source, table)
		if err != nil {
			return 0, observed.Capture{}, errEngine
		}
	} else if table.PolicyKey() != "" {
		return 0, observed.Capture{}, errEngine
	}
	accept := func(count, n int, batch observed.Capture, err error) error {
		if err != nil {
			return err
		}
		progress.AppendSuite(batch)
		total += count
		passed += n
		if total < entry.Count && deadline.Err() == nil {
			completed(total)
		}
		return deadline.Err()
	}
	var err error
	if job != nil {
		err = table.WalkPolicy(entry, func(page *workset.PolicyPage) error {
			count := page.Remaining()
			n, batch, err := runPolicyPage(deadline, job, page, cooperate)
			return accept(count, n, batch, err)
		})
	} else {
		err = table.Walk(entry, func(page *project.FunctionChecks) error {
			if err := deadline.Err(); err != nil {
				return err
			}
			n, batch, err := e.check(deadline, source, page)
			return accept(len(page.Cases), n, batch, err)
		})
	}
	if err != nil || total != entry.Count || deadline.Err() != nil {
		window := deadline.Err()
		if failed != nil {
			failed(window, err)
		}
		return 0, observed.Capture{}, matrixFailure(context.Cause(ctx), window, err, total, entry.Count)
	}
	if progress.Empty() {
		return 0, observed.Capture{}, errors.New("incomplete matrix timing records")
	}
	return passed, progress, nil
}

// Bind retry policy to the stop observed inside the checker. A later
// cancellation must not turn a failed grade into a retryable timeout.
type matrixHostTimeout struct{ error }
type matrixStop struct {
	reason           string
	completed, count int
}

func (s matrixStop) Error() string {
	return fmt.Sprintf("Protected matrix job stopped after %d of %d checks because %s. No grade issued.", s.completed, s.count, s.reason)
}

// Only return counters and a known category. A guest exception or input
// validation error can contain source material. No partial grade escapes.
func matrixFailure(parent, window, page error, completed, count int) error {
	reason := "a page could not be verified"
	switch {
	case errors.Is(parent, observed.ErrRevoked):
		reason = "authorization was withdrawn"
	case errors.Is(parent, observed.ErrControlTimeout):
		reason = "the two-second authorization check timed out"
	case errors.Is(parent, observed.ErrControlRead):
		reason = "the authorization check failed"
	case errors.Is(parent, observed.ErrRenewalTimeout):
		reason = "the lease renewal timed out"
	case errors.Is(parent, observed.ErrRenewal):
		reason = "the worker could not confirm lease renewal"
	case errors.Is(parent, context.DeadlineExceeded):
		reason = "the caller's deadline elapsed"
	case parent != nil:
		reason = "the caller cancelled the job"
	case errors.Is(window, context.DeadlineExceeded):
		reason = "the job reached its time limit"
	case errors.Is(page, errPageTimeout):
		reason = "one page reached its six-second checker limit"
	case page == nil:
		reason = "the input ended early"
	}
	failure := matrixStop{reason: reason, completed: completed, count: count}
	if (parent == observed.ErrControlTimeout || parent == observed.ErrRenewalTimeout) && window == context.Canceled && page == context.Canceled {
		return matrixHostTimeout{failure}
	}
	return failure
}
