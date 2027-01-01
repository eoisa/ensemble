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

	"github.com/eoisa/ensemble/internal/capacity"
	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/sandbox"
	"github.com/eoisa/ensemble/internal/workset"
)

func replay(ctx context.Context, args []string, out io.Writer) error {
	f := flag.NewFlagSet("replay", flag.ContinueOnError)
	f.SetOutput(out)
	module := f.String("module", env("ENSEMBLE_EVALUATOR", env("ENSEMBLE_DEVICE_CHECKER", ".local/inference/invitecheck.wasm")), "trusted local checker file")
	planID := f.String("plan-id", "", "require a separately saved plan digest")
	matrix := f.String("matrix-id", "", "approve the exact manifest digest and local execution time")
	progress := f.Bool("progress", false, "write comparison progress to standard error every 30 seconds")
	workers := f.Int("workers", 4, "parallel local rechecks (1–16)")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 2 || *workers < 1 || *workers > 16 {
		return errors.New("use ensemble corpus replay [--module FILE] [--workers N] [--progress] [--plan-id DIGEST] [--matrix-id DIGEST] CORPUS.ndjson TRACE.ndjson")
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
		return errors.New("matrix replay requires --matrix-id with the approved manifest digest from ensemble corpus check")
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
	checker := config.Evaluator{Engine: set.Manifest().Engine, Module: *module, Digest: summary.Window.Corpus.Checker}
	if checker.Engine != "" {
		provided := false
		f.Visit(func(v *flag.Flag) {
			if v.Name == "module" {
				provided = true
			}
		})
		if provided {
			return errors.New("policy replay uses this pinned Ensemble executable and accepts no --module")
		}
		checker.Module = ""
	}
	if err := replayJobs(ctx, checker, set, grades, *workers, *progress); err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(measurement{Source: "replayed_grades_unverified_timing", Result: summary})
}

func replayJobs(ctx context.Context, checker config.Evaluator, set *workset.Prepared, grades map[int]int, workers int, progress bool) error {
	if len(grades) != set.Manifest().Jobs || workers < 1 || workers > 16 {
		return errors.New("incomplete grades or invalid replay limits")
	}
	for n := 1; n <= set.Manifest().Jobs; n++ {
		if _, ok := grades[n]; !ok {
			return errors.New("missing grade")
		}
	}
	e, err := sandbox.OpenEvaluator(ctx, checker)
	if err != nil {
		return err
	}
	defer e.Close()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var wg sync.WaitGroup
	width := min(workers, set.Manifest().Jobs)
	var monitor *replayProgress
	if progress {
		monitor = startReplayProgress(os.Stderr, set.Manifest().Jobs, set.Manifest().Cases)
	}
	for slot := range width {
		wg.Go(func() {
			for n := slot + 1; n <= set.Manifest().Jobs && ctx.Err() == nil; n += width {
				pass, err := e.Replay(monitor.begin(ctx, n), set, n)
				if err != nil {
					cancel(fmt.Errorf("could not recheck job %d: %w", n, err))
					return
				}
				if pass != grades[n] {
					cancel(fmt.Errorf("replayed grade differs for job %d", n))
					return
				}
				if monitor != nil {
					entry, _ := set.Entry(n)
					monitor.match(n, entry.Count)
				}
			}
		})
	}
	wg.Wait()
	err = context.Cause(ctx)
	monitor.finish(err)
	return err
}
