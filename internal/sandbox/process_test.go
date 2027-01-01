package sandbox

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/observed"
	"github.com/eoisa/ensemble/internal/workset"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == MatrixPipeArgument {
		for _, k := range []string{"ENSEMBLE_DATABASE_URL", "ENSEMBLE_ADMIN_URL", "ENSEMBLE_CONFIG", "ENSEMBLE_TEST_INVITE_MODULE", "HOME", "PATH", "ENSEMBLE_PARENT_CANARY"} {
			if _, ok := os.LookupEnv(k); ok {
				os.Exit(3)
			}
		}
		if MatrixChild() != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestEngineWire(t *testing.T) {
	var b bytes.Buffer
	for _, s := range []string{"", "t", `{"ID":1,"id":2}`, `{"ID":1,"cmd":"test"}`} {
		b.Reset()
		if writeBlock(&b, []byte(s), pipeLimit) != nil && len(s) > 0 {
			t.Fatal(s)
		}
		var v engineCall
		if err := readFrame(&b, &v); err == nil {
			t.Fatalf("accepted malformed frame %q", s)
		}
	}
	if writeBlock(&b, []byte("ab"), 1) == nil {
		t.Fatal("oversize write")
	}
	if _, err := readBlock(bytes.NewReader([]byte{0xff, 0xff, 0xff, 0xff}), pipeLimit); err == nil {
		t.Fatal("oversize read")
	}
	now := time.Now()
	q := pendingMatrix{ctx: t.Context(), entry: workset.Entry{Number: 1, Count: 384}, sent: now, end: make(chan engineAnswer, 1)}
	if q.observe(engineEvent{Kind: pageDone, Count: 192}, now) || q.observe(engineEvent{Kind: doneGrading, Count: 384, Timing: &observed.Transit{}}, now) {
		t.Fatal("missing page")
	}
	if !q.observe(engineEvent{Kind: pageDone, Count: 96}, now) || q.observe(engineEvent{Kind: pageDone, Count: 96}, now) || q.observe(engineEvent{Kind: cancelledJob}, now) {
		t.Fatal("duplicate page or false cancellation")
	}
	if q.observe(engineEvent{Kind: doneGrading, Count: 385}, now) || q.observe(engineEvent{Kind: badPage, Timing: &observed.Transit{}}, now) {
		t.Fatal("impossible result")
	}
}

func TestIsolatedProcessChecker(t *testing.T) {
	module := os.Getenv("ENSEMBLE_TEST_INVITE_MODULE")
	if module == "" || testing.Short() {
		t.Skip("make checker")
	}
	t.Setenv("ENSEMBLE_PARENT_CANARY", "parent only")
	data, err := os.ReadFile(module)
	if err != nil {
		t.Fatal(err)
	}
	c := config.Evaluator{Module: module, Digest: core.Digest(data)}
	runner, err := OpenMatrixWorker(t.Context(), c, 2, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Close()
	f, err := os.Open("../../web/public/invitation-matrix.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	set, err := workset.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	job := func(i int) core.Job {
		src := set.Source()
		src.ID = "src_example"
		e, ok := set.Entry(i)
		if !ok {
			t.Fatal(i)
		}
		return core.Job{Mission: core.Mission{Revision: 1, Mode: core.Evaluation, Snapshot: src.ID, Corpus: &workset.Profile{Manifest: set.Manifest(), Checker: runner.Digest()}}, Task: core.Task{Role: "analyst", Parent: "parent", Grant: core.Grant{Verify: true}, Provider: core.CorpusChecker, Partition: &workset.Range{First: i, Last: i}, Pack: &e}, Matrix: set.Matrix(), Snapshot: src}
	}
	approve := func(*core.ModelRequest) error { return nil }
	reject := func(*core.ModelRequest) error { return core.ErrStale }
	if out := runner.Run(t.Context(), job(1), reject); out.Grade != nil || runner.process.serial != 0 {
		t.Fatal("worker dispatched without authority")
	}
	revoked, stop := context.WithCancelCause(t.Context())
	stop(observed.ErrRevoked)
	if out := runner.Run(revoked, job(1), approve); out.Grade != nil || runner.process.serial != 0 || !strings.Contains(out.Failure, "withdrawn") {
		t.Fatal("sent a new request after revocation")
	}
	type result struct {
		n       int
		out     core.Outcome
		partial int
	}
	observedJobs := make(chan result, 4)
	for i := 1; i <= 4; i++ {
		j := job(i)
		go func() {
			ctx, state := observed.TrackPages(t.Context())
			out := runner.Run(ctx, j, approve)
			observedJobs <- result{i, out, state()}
		}()
	}
	for range 4 {
		r := <-observedJobs
		if r.out.Failure != "" || r.out.Grade == nil || r.out.Grade.Passed != []int{0, 374, 374, 374, 384}[r.n] || r.partial != 288 || r.out.Tests[0].Empty() {
			t.Fatalf("job %d invalid: %s (%d partial)", r.n, r.out.Failure, r.partial)
		}
	}
	// Force cancellation after a real page in the dedicated process.
	interrupt := func(cause error, action string) core.Outcome {
		t.Helper()
		ctx, cancel := context.WithCancelCause(t.Context())
		defer cancel(nil)
		ctx, state := observed.TrackPages(ctx)
		j := job(1)
		done := make(chan core.Outcome, 1)
		go func() { done <- runner.Run(ctx, j, approve) }()
		limit := time.Now().Add(10 * time.Second)
		for state() == 0 && time.Now().Before(limit) {
			time.Sleep(time.Millisecond)
		}
		if state() == 0 {
			t.Fatal("no progress")
		}
		switch action {
		case "disconnect":
			if err := runner.process.input.Close(); err != nil {
				t.Fatal(err)
			}
		case "kill":
			if err := runner.process.cmd.Process.Kill(); err != nil {
				t.Fatal(err)
			}
		case "cancel":
			cancel(cause)
		default:
			t.Fatal("missing action")
		}
		select {
		case out := <-done:
			return out
		case <-time.After(5 * time.Second):
			t.Fatal("cancel did not return")
			return core.Outcome{}
		}
	}
	for _, reason := range []error{observed.ErrRevoked, observed.ErrControlTimeout} {
		out := interrupt(reason, "cancel")
		if out.Failure == "" || out.Grade != nil || !out.Tests[0].Empty() || !runner.MatrixReady() {
			t.Fatal("lost authority returned a grade or killed sibling capacity")
		}
		if reason == observed.ErrRevoked && (out.Retryable || !strings.Contains(out.Failure, "withdrawn")) {
			t.Fatal(out.Failure)
		}
	}
	if out := runner.Run(t.Context(), job(4), approve); out.Grade == nil || out.Grade.Passed != 384 {
		t.Fatal("fresh job after cancellation", out.Failure)
	}
	if runner.runtime != nil {
		t.Fatal("duplicated matrix compilation")
	}
	out := interrupt(nil, "kill")
	if runner.MatrixReady() || out.Failure == "" || out.Grade != nil || out.Retryable || !out.Tests[0].Empty() {
		t.Fatal("lost child returned credit")
	}
	if out = runner.Run(t.Context(), job(1), approve); out.Failure == "" || out.Grade != nil {
		t.Fatal("unapproved fallback")
	}
	// Simulate the kernel closing the input pipe after the parent dies.
	// Keep the output reader open. The checker must exit on EOF by itself.
	runner, err = OpenMatrixWorker(t.Context(), c, 2, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Close()
	out = interrupt(nil, "disconnect")
	if runner.MatrixReady() || out.Failure == "" || out.Grade != nil || out.Retryable || !out.Tests[0].Empty() {
		t.Fatal("disconnected controller returned credit")
	}
	select {
	case <-runner.process.reaped:
		if !runner.process.cmd.ProcessState.Success() {
			t.Fatal("checker did not exit cleanly on EOF")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("checker survived loss of parent")
	}
	t.Log("4 overlapping jobs · 1,536 protected cases · 2 cancellations · clean reuse · lost checker and controller without grades")
}

func TestDispatchedCallWaitsForChildExit(t *testing.T) {
	// When the reader fails, the process is invalid immediately but can
	// still be computing. Let the supervisor report its exit separately.
	for _, revoked := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			p := &matrixProcess{slots: 1, calls: map[uint64]*pendingMatrix{}, write: make(chan engineCall), stopped: make(chan struct{}), reaped: make(chan struct{})}
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)
			done := make(chan error, 1)
			go func() {
				_, _, err := p.run(ctx, matrixInput{Manifest: workset.Manifest{JobSeconds: 60}})
				done <- err
			}()
			msg := <-p.write
			if msg.Input == nil {
				t.Fatal("missing dispatch")
			}
			if revoked {
				cancel(observed.ErrRevoked)
				if c := <-p.write; c.Input != nil || c.ID != msg.ID {
					t.Fatal("missing cancellation")
				}
			}
			close(p.stopped)
			synctest.Wait()
			select {
			case <-done:
				t.Errorf("returned before process exit, revoked=%t", revoked)
			default:
			}
			close(p.reaped)
			synctest.Wait()
			select {
			case err := <-done:
				if err != errEngine {
					t.Fatalf("invalid result %v", err)
				}
			default:
				t.Fatal("missing result after supervisor confirmed exit")
			}
		})
	}
}
