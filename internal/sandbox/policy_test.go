package sandbox

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/observed"
	"github.com/eoisa/isa-harness/internal/workset"
)

func TestIsolatedPolicyChecker(t *testing.T) {
	raw, err := os.ReadFile("../../web/public/private-policy.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	digest, err := PolicyDigest()
	if err != nil {
		t.Fatal(err)
	}
	c := config.Evaluator{Engine: workset.PolicyEngine, Digest: digest}
	for _, bad := range []config.Evaluator{{Engine: "plugin", Digest: digest}, {Engine: c.Engine, Digest: core.Digest(nil)}, {Engine: c.Engine, Digest: digest, Module: "/tmp/other"}} {
		if _, err := OpenEvaluator(t.Context(), bad); err == nil {
			t.Fatal("unapproved engine")
		}
	}
	runner, err := OpenMatrixWorker(t.Context(), c, 2, 16)
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Close()
	if runner.runtime != nil {
		t.Fatal("unexpected WASI fallback")
	}
	replay, err := OpenEvaluator(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	defer replay.Close()
	approve := func(*core.ModelRequest) error { return nil }
	cases := []struct {
		text     string
		failures int
	}{
		{string(raw), 0},
		// A grant used at the exact second of expiry. Six out of 4,096
		// tuples have an unexpired matching session and no other read path.
		{strings.Replace(string(raw), "now < grantEnd", "now <= grantEnd", 1), 6},
		{string(raw), 0},
	}
	for _, tc := range cases {
		set, err := workset.Parse(strings.NewReader(tc.text))
		if err != nil {
			t.Fatal(err)
		}
		src := set.Source()
		src.ID = "src_board"
		profile := &workset.Profile{Manifest: set.Manifest(), Checker: digest}
		job := func(i int) core.Job {
			entry, _ := set.Entry(i)
			return core.Job{Mission: core.Mission{Revision: 1, Mode: core.Evaluation, Snapshot: src.ID, Corpus: profile},
				Task: core.Task{Role: "analyst", Parent: "parent", Grant: core.Grant{Verify: true}, Provider: core.PolicyChecker,
					Partition: &workset.Range{First: i, Last: i}, Pack: &entry}, Matrix: set.Matrix(), Snapshot: src}
		}
		wrong := job(1)
		wrong.Task.Provider = core.CorpusChecker
		if r := runner.Run(t.Context(), wrong, approve); r.Grade != nil || r.Failure == "" {
			t.Fatal("engine switch")
		}
		first := runner.process.serial
		if r := runner.Run(t.Context(), job(1), func(*core.ModelRequest) error { return core.ErrStale }); r.Grade != nil || first != runner.process.serial {
			t.Fatal("lost authority")
		}
		type result struct {
			i       int
			grade   core.Outcome
			partial int
		}
		responses := make(chan result, profile.Jobs)
		for n := 1; n <= profile.Jobs; n++ {
			j := job(n)
			go func() {
				ctx, count := observed.TrackPages(t.Context())
				r := runner.Run(ctx, j, approve)
				responses <- result{n, r, count()}
			}()
		}
		failures := 0
		for range profile.Jobs {
			r := <-responses
			g := r.grade.Grade
			if g == nil || g.Checker != digest || r.grade.Tests[0].Empty() || r.grade.Failure != "" || r.partial != 170 {
				t.Fatal("missing progress or grade", r.i, r.partial, r.grade.Failure)
			}
			count, err := replay.Replay(t.Context(), set, r.i)
			if err != nil || count != g.Passed {
				t.Fatal("replay", r.i, err)
			}
			failures += g.Count - count
		}
		if failures != tc.failures {
			t.Fatalf("expected %d different outcomes, got %d", tc.failures, failures)
		}
		t.Logf("%d independent jobs · %d decisions · %d mismatches · all reproduced", profile.Jobs, profile.Cases, failures)
	}
	for _, fromTo := range [][2]string{{"cel-v1", "native"}, {"cel-v1", ""}, {"private.cel", "private.js"}, {"now < sessionEnd", "now < sessionEnd + 1"}, {"role != 0", "unknown != 0"}, {"allow\",\"jobs", "not_allow\",\"jobs"}} {
		changed := bytes.ReplaceAll(raw, []byte(fromTo[0]), []byte(fromTo[1]))
		if bytes.Equal(raw, changed) {
			t.Fatal("unexercised mutation", fromTo)
		}
		if _, err := workset.Parse(bytes.NewReader(changed)); err == nil {
			t.Fatal("accepted", fromTo)
		}
	}
}
