package sandbox

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/observed"
	"github.com/eoisa/isa-harness/internal/workset"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

type interruptRuntime struct {
	wazero.Runtime
	stop  context.CancelCauseFunc
	pages int
}

func (r *interruptRuntime) InstantiateModule(ctx context.Context, module wazero.CompiledModule, cfg wazero.ModuleConfig) (api.Module, error) {
	r.pages++
	if r.pages == 2 {
		ctx = interruptPage{ctx, r.stop}
	}
	return r.Runtime.InstantiateModule(ctx, module, cfg)
}

// Stop from a real WASI progress callback, with no network or wall-clock
// race. The trusted checker has already reported part of this page.
type interruptPage struct {
	context.Context
	stop context.CancelCauseFunc
}

func (c interruptPage) Value(key any) any {
	v := c.Context.Value(key)
	if _, ok := key.(progressKey); ok {
		if s, ok := v.(*suite); ok && s.count == 3 {
			c.stop(observed.ErrControlTimeout)
		}
	}
	return v
}

func TestIsolatedMatrixChecker(t *testing.T) {
	module := os.Getenv("ISA_TEST_INVITE_MODULE")
	if module == "" || testing.Short() {
		t.Skip("make checker")
	}
	wasm, err := os.ReadFile(module)
	if err != nil {
		t.Fatal(err)
	}
	runner, err := OpenEvaluator(t.Context(), config.Evaluator{Module: module, Digest: core.Digest(wasm)})
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Close()
	file, err := os.Open("../../web/public/invitation-matrix.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	set, err := workset.Parse(file)
	if err != nil {
		t.Fatal(err)
	}
	newJob := func(i int) core.Job {
		src := set.Source()
		src.ID = "src_example"
		e, ok := set.Entry(i)
		if !ok {
			t.Fatal(i)
		}
		return core.Job{Mission: core.Mission{Revision: 1, Mode: core.Evaluation, Snapshot: src.ID, Corpus: &workset.Profile{Manifest: set.Manifest(), Checker: runner.Digest()}}, Task: core.Task{Role: "analyst", Parent: "parent", Grant: core.Grant{Verify: true}, Provider: core.CorpusChecker, Partition: &workset.Range{First: i, Last: i}, Pack: &e}, Matrix: set.Matrix(), Snapshot: src}
	}
	before := time.Now()
	total, authorized := 0, 0
	approve := func(r *core.ModelRequest) error {
		if r != nil {
			t.Fatal("requested a model")
		}
		authorized++
		return nil
	}
	for i, want := range []int{374, 374, 374, 384} {
		j := newJob(i + 1)
		ctx, progress := observed.TrackPages(t.Context())
		if progress() != 0 {
			t.Fatal("shared counter")
		}
		out := runner.Run(ctx, j, approve)
		if progress() != 288 {
			t.Fatalf("expected 3 provisional pages, got %d cases", progress())
		}
		if out.Failure != "" || out.Action.Kind != "grade" || out.Grade == nil || out.Grade.Passed != want || !out.Grade.Matches(*j.Task.Pack, *j.Mission.Corpus) || out.Tests[0].Empty() || !out.Tests[1].Empty() || authorized != i+1 {
			t.Fatalf("group %d: %+v %s", i+1, out.Grade, out.Failure)
		}
		total += out.Grade.Passed
	}
	if total != 1506 {
		t.Fatalf("passed %d", total)
	}
	t.Logf("4 groups, 1,536 combinations in %s, %d accepted results", time.Since(before), total)
	for i, want := range []int{374, 374, 374, 384} {
		n, err := runner.Replay(t.Context(), set, i+1)
		if err != nil || n != want {
			t.Fatal(i, n, err)
		}
	}
	for i, change := range []func(*core.Job){
		func(j *core.Job) { j.Matrix = nil },
		func(j *core.Job) { j.Matrix.Axes[2].Range[1]++ },
		func(j *core.Job) { j.Matrix.AnyOf[0][3].Op = "le" },
		func(j *core.Job) { j.Task.Pack.Count-- },
		func(j *core.Job) { j.Task.Pack.Number++ },
		func(j *core.Job) { j.Snapshot.Files[j.Mission.Corpus.Path] += " " },
		func(j *core.Job) { j.Mission.Corpus.JobSeconds++ },
	} {
		j := newJob(1)
		change(&j)
		out := runner.Run(t.Context(), j, approve)
		if out.Failure == "" || out.Grade != nil || !out.Tests[0].Empty() || authorized != 4 {
			t.Fatalf("changed job %d reached execution: %d authorizations", i, authorized)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	j := newJob(1)
	out := runner.Run(ctx, j, func(*core.ModelRequest) error { cancel(); return nil })
	if !strings.Contains(out.Failure, "caller cancelled") || out.Grade != nil || !out.Tests[0].Empty() {
		t.Fatal("interrupted work counted or misreported")
	}
	for _, reason := range []error{observed.ErrControlTimeout, observed.ErrRenewalTimeout, observed.ErrControlRead, observed.ErrRevoked, observed.ErrRenewal, context.Canceled, context.DeadlineExceeded, errors.New("private guest material")} {
		for _, spent := range []int{0, 1} {
			j := newJob(1)
			j.Mission.MatrixRetries = spent
			call, stop := context.WithCancelCause(t.Context())
			failed := runner.Run(call, j, func(*core.ModelRequest) error { stop(reason); return nil })
			stop(nil)
			want := spent == 0 && (reason == observed.ErrControlTimeout || reason == observed.ErrRenewalTimeout)
			if failed.Retryable != want || failed.Failure == "" || strings.Contains(failed.Failure, "private guest") || failed.Grade != nil || !failed.Tests[0].Empty() {
				t.Fatalf("cause %v, retries spent %d, outcome %+v", reason, spent, failed)
			}
		}
	}
	host, stop := context.WithCancelCause(t.Context())
	defer stop(nil)
	midPage, progress := observed.TrackPages(host)
	runtime := &interruptRuntime{Runtime: runner.runtime, stop: stop}
	interrupted := &Evaluator{runtime: runtime, digest: runner.digest, module: runner.module}
	failed := interrupted.Run(midPage, newJob(1), approve)
	// Cancellation can travel more slowly than a small page. Even when
	// the guest manages to finish, its page must remain uncredited.
	if runtime.pages != 2 || progress() != 96 || context.Cause(host) != observed.ErrControlTimeout || !failed.Retryable || !strings.Contains(failed.Failure, "96 of 384 checks") || failed.Grade != nil || !failed.Tests[0].Empty() {
		t.Fatalf("expected a revoked page, got %d checks in %d pages and %+v", progress(), runtime.pages, failed)
	}
	if again, err := runner.Replay(t.Context(), set, 1); err != nil || again != 374 {
		t.Fatal(again, err)
	}
}

func TestMatrixFailure(t *testing.T) {
	private := errors.New("private guest content")
	for _, row := range []struct {
		parent, window, page error
		reason               string
	}{
		{context.Canceled, context.Canceled, private, "caller cancelled"},
		{private, context.Canceled, private, "caller cancelled"},
		{observed.ErrRevoked, context.Canceled, private, "authorization was withdrawn"},
		{observed.ErrControlTimeout, context.Canceled, private, "authorization check timed out"},
		{observed.ErrControlRead, context.Canceled, private, "authorization check failed"},
		{observed.ErrRenewal, context.Canceled, private, "lease renewal"},
		{observed.ErrRenewalTimeout, context.Canceled, private, "renewal timed out"},
		{context.DeadlineExceeded, context.DeadlineExceeded, errPageTimeout, "caller's deadline"},
		{nil, context.DeadlineExceeded, private, "job reached"},
		{nil, nil, errPageTimeout, "one page reached"},
		{nil, nil, private, "page could not be verified"},
		{nil, nil, nil, "input ended early"},
	} {
		failure := matrixFailure(row.parent, row.window, row.page, 384, 1000).Error()
		if !strings.Contains(failure, row.reason) || !strings.Contains(failure, "384 of 1000") || strings.Contains(failure, private.Error()) || !strings.HasSuffix(failure, "No grade issued.") {
			t.Fatal(failure)
		}
	}
}

func TestMatrixTimeoutClassification(t *testing.T) {
	for _, cause := range []error{observed.ErrControlTimeout, observed.ErrRenewalTimeout, observed.ErrControlRead, observed.ErrRevoked, observed.ErrRenewal, context.Canceled, context.DeadlineExceeded, nil} {
		for _, window := range []error{context.Canceled, context.DeadlineExceeded, nil} {
			for _, page := range []error{context.Canceled, errPageTimeout, errors.New("bad guest"), nil} {
				err := matrixFailure(cause, window, page, 96, 384)
				_, got := err.(matrixHostTimeout)
				want := (cause == observed.ErrControlTimeout || cause == observed.ErrRenewalTimeout) && window == context.Canceled && page == context.Canceled
				if got != want {
					t.Fatal("mismatched timeout", cause, window, page, err)
				}
			}
		}
	}
}
