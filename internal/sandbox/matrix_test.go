package sandbox

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/observed"
	"github.com/eoisa/isa-harness/internal/workset"
)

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
	if out.Failure == "" || out.Grade != nil || !out.Tests[0].Empty() {
		t.Fatal("interrupted work counted")
	}
	if again, err := runner.Replay(t.Context(), set, 1); err != nil || again != 374 {
		t.Fatal(again, err)
	}
}
