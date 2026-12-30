package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sync"

	"github.com/eoisa/isa-harness/internal/capacity"
	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/sandbox"
	"github.com/eoisa/isa-harness/internal/workset"
)

func replay(ctx context.Context, args []string, out io.Writer) error {
	f := flag.NewFlagSet("replay", flag.ContinueOnError)
	f.SetOutput(out)
	module := f.String("module", env("ISA_EVALUATOR", env("ISA_DEVICE_CHECKER", ".local/inference/invitecheck.wasm")), "trusted local checker file")
	planID := f.String("plan-id", "", "require a separately saved plan digest")
	matrix := f.String("matrix-id", "", "approve the exact manifest digest and local execution time")
	workers := f.Int("workers", 4, "parallel local rechecks (1–16)")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 2 || *workers < 1 || *workers > 16 {
		return errors.New("use isa corpus replay [--module FILE] [--workers N] [--plan-id DIGEST] [--matrix-id DIGEST] CORPUS.ndjson TRACE.ndjson")
	}
	source, err := os.Open(f.Arg(0))
	if err != nil {
		return err
	}
	defer source.Close()
	set, err := workset.Parse(source)
	if err != nil {
		return err
	}
	if m := set.Manifest(); (m.Matrix != "" && *matrix != m.Digest) || (m.Matrix == "" && *matrix != "") {
		return errors.New("matrix replay requires --matrix-id with the approved manifest digest from isa corpus check")
	}
	trace, err := os.Open(f.Arg(1))
	if err != nil {
		return err
	}
	defer trace.Close()
	summary, grades, err := capacity.Grades(trace, set, *planID)
	if err != nil {
		return err
	}
	// A record cannot choose a path. Require a byte match against the
	// operator's own checker before re-executing a single example.
	e, err := sandbox.OpenEvaluator(ctx, config.Evaluator{Module: *module, Digest: summary.Window.Corpus.Checker})
	if err != nil {
		return err
	}
	defer e.Close()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var wg sync.WaitGroup
	width := min(*workers, set.Manifest().Jobs)
	for slot := range width {
		wg.Go(func() {
			for n := slot + 1; n <= set.Manifest().Jobs && ctx.Err() == nil; n += width {
				pass, err := e.Replay(ctx, set, n)
				if err != nil {
					cancel(fmt.Errorf("could not recheck job %d: %w", n, err))
					return
				}
				if pass != grades[n] {
					cancel(fmt.Errorf("replayed grade differs for job %d", n))
					return
				}
			}
		})
	}
	wg.Wait()
	if err := context.Cause(ctx); err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(measurement{Source: "replayed_grades_unverified_timing", Result: summary})
}
