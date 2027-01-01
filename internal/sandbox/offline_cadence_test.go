package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/workset"
)

func offlineFixture(t *testing.T) (*Evaluator, *workset.Prepared) {
	t.Helper()
	raw, err := os.ReadFile("../../web/public/private-policy.ndjson")
	var d workset.Definition
	if err != nil || json.Unmarshal(raw, &d) != nil {
		t.Fatal("read policy", err)
	}
	for _, a := range d.Matrix.Axes[5:] {
		a.Range[1] = 912
	}
	d.Jobs, d.Cases = 33600, 64*912*912*912
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	set, err := workset.Parse(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	hash, err := PolicyDigest()
	if err != nil {
		t.Fatal(err)
	}
	e, err := OpenEvaluator(t.Context(), config.Evaluator{Engine: workset.PolicyEngine, Digest: hash})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	return e, set
}

// Repeat the same offline computations with only the cooperative yield
// changed. Every job must match its full count in both configurations.
func TestReplayScheduling(t *testing.T) {
	if os.Getenv("ISA_COMPARE_SCHEDULING") != "yes" {
		t.Skip("use the optional scheduling comparison")
	}
	e, set := offlineFixture(t)
	ctx := t.Context()
	manifest := set.Manifest()
	run := func(yield bool) time.Duration {
		const width = 6
		results := make(chan error, width)
		start := time.Now()
		for i := range width {
			go func() {
				for j := range 2 {
					// Include different capability and clock inputs, in a fixed order.
					n := 1 + (j*width+i)*2771
					entry, ok := set.Entry(n)
					table, err := set.Matrix().Compile(manifest)
					if !ok || err != nil {
						results <- fmt.Errorf("table %d", n)
						return
					}
					prior := 0
					ordered := true
					pass, capture, err := e.walkPages(ctx, set.Source(), table, entry, manifest.JobSeconds, func(checked int) {
						if checked <= prior || checked >= entry.Count {
							ordered = false
						}
						prior = checked
					}, nil, yield)
					if err != nil || pass != entry.Count || capture.Empty() || !ordered || prior == 0 {
						results <- fmt.Errorf("job %d count %d want %d progress %d: %v", n, pass, entry.Count, prior, err)
						return
					}
				}
				results <- nil
			}()
		}
		for range width {
			if err := <-results; err != nil {
				t.Error(err)
			}
		}
		if t.Failed() {
			t.FailNow()
		}
		return time.Since(start)
	}
	for i, first := range []bool{true, false, false, true} {
		a := run(first)
		b := run(!first)
		if !first {
			a, b = b, a
		}
		t.Logf("pair %d · yield first %t · live cadence %d ns · offline %d ns · ratio %.4f", i+1, first, a.Nanoseconds(), b.Nanoseconds(), float64(b)/float64(a))
	}
}

func TestOfflinePolicyCancellation(t *testing.T) {
	e, set := offlineFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if n, err := e.Replay(ctx, set, 1); err == nil || n != 0 {
		t.Fatal(n, err)
	}
	if n, err := e.Replay(t.Context(), set, set.Manifest().Jobs+1); err == nil || n != 0 {
		t.Fatal(n, err)
	}
}

func TestOfflinePolicyStopAfterFirstPage(t *testing.T) {
	e, set := offlineFixture(t)
	entry, ok := set.Entry(1)
	m := set.Manifest()
	if !ok {
		t.Fatal("no entry")
	}
	for _, cooperate := range []bool{false, true} {
		table, err := set.Matrix().Compile(m)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		progress, failures, callbacks := 0, 0, 0
		passed, timing, err := e.walkPages(ctx, set.Source(), table, entry, m.JobSeconds, func(n int) {
			callbacks++
			progress = n
			cancel()
		}, func(cause, page error) {
			if !errors.Is(cause, context.Canceled) || !errors.Is(page, context.Canceled) {
				t.Errorf("unexpected stop %v %v", cause, page)
			}
			failures++
		}, cooperate)
		cancel()
		var stop matrixStop
		if callbacks != 1 || failures != 1 || progress <= 0 || progress >= entry.Count || !errors.As(err, &stop) ||
			stop.reason != "the caller cancelled the job" || stop.completed != progress || stop.count != entry.Count || passed != 0 || !timing.Empty() {
			t.Fatalf("cooperate %t · %d passes · %d progress · %d callbacks · %d failures · stop %v", cooperate, passed, progress, callbacks, failures, err)
		}
	}
}
