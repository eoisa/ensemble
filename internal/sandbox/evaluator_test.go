package sandbox

import (
	"bytes"
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/workset"
)

func TestIsolatedCorpusChecker(t *testing.T) {
	module := os.Getenv("ISA_TEST_INVITE_MODULE")
	if module == "" || testing.Short() {
		t.Skip("make checker")
	}
	wasm, err := os.ReadFile(module)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	bad := config.Evaluator{Module: module, Digest: core.Digest([]byte("other"))}
	if err := ValidateEvaluator(bad); err == nil {
		t.Fatal("unauthenticated checker")
	}
	profile := config.Evaluator{Module: module, Digest: core.Digest(wasm)}
	runner, err := OpenEvaluator(ctx, profile)
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Close()
	var raw bytes.Buffer
	if err = workset.Waitlist(&raw, 9, 8); err != nil {
		t.Fatal(err)
	}
	set, err := workset.Parse(bytes.NewReader(raw.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	job := func(n int) core.Job {
		checks, err := set.Checks(n)
		if err != nil {
			t.Fatal(err)
		}
		src := set.Source()
		src.ID = "src_example"
		pack, _ := set.Entry(n)
		return core.Job{Mission: core.Mission{Revision: 1, Mode: core.Evaluation, Snapshot: src.ID, Corpus: &workset.Profile{Manifest: set.Manifest(), Checker: runner.Digest()}},
			Task:   core.Task{Role: "analyst", Parent: "parent", Grant: core.Grant{Verify: true}, Provider: core.CorpusChecker, Partition: &workset.Range{First: n, Last: n}, Pack: &pack},
			Checks: checks, Snapshot: src}
	}
	for i := range 5 {
		j := job(1)
		switch i {
		case 0:
			j.Mission.Corpus.Checker = bad.Digest
		case 1:
			j.Checks, _ = set.Checks(2)
		case 2:
			j.Task.Pack.Number++
		case 3:
			j.Task.Grant.Read = true
		case 4:
			j.Snapshot.Files[j.Checks.Path] = "unregistered source"
		}
		result := runner.Run(ctx, j, func(*core.ModelRequest) error { t.Fatal("dispatched changed job"); return nil })
		if result.Failure == "" || result.Grade != nil {
			t.Fatal(i)
		}
	}
	if result := runner.Run(ctx, job(1), func(*core.ModelRequest) error { return core.ErrStale }); result.Failure == "" || result.Grade != nil {
		t.Fatal("revoked grant")
	}
	var wg sync.WaitGroup
	// Cancel a guest evaluating a non-terminating function. Siblings and
	// later evaluations must retain their own memory and progress callback.
	stall := strings.Replace(raw.String(), "const waitlist = [];", "while(true){}", 1)
	stalled, err := workset.Parse(strings.NewReader(stall))
	if err != nil {
		t.Fatal(err)
	}
	wg.Go(func() {
		short, stop := context.WithTimeout(ctx, 150*time.Millisecond)
		defer stop()
		if _, err := runner.Replay(short, stalled, 1); err == nil {
			t.Error("unbounded guest returned a grade")
		}
	})
	for i := 1; i <= 8; i++ {
		j := job(i)
		wg.Go(func() {
			calls := 0
			result := runner.Run(ctx, j, func(request *core.ModelRequest) error {
				calls++
				if request != nil {
					return core.ErrDenied
				}
				return nil
			})
			if calls != 1 || result.Grade == nil || result.Grade.Number != i || result.Grade.Passed != 8 || result.Tests[0].Empty() {
				t.Errorf("failed worker %d: %s", i, result.Failure)
			}
		})
	}
	wg.Wait()
	if n, err := runner.Replay(ctx, set, 9); err != nil || n != 8 {
		t.Fatal("replay", err, n)
	}
}
