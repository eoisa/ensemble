package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/sandbox"
	"github.com/eoisa/isa-harness/internal/strictjson"
	"github.com/eoisa/isa-harness/internal/workset"
)

type localGrade struct {
	Source      string        `json:"source"`
	Manifest    string        `json:"manifest"`
	Grade       workset.Grade `json:"grade"`
	Differences int           `json:"differences"`
}

// Execute exactly one complete, explicitly approved job without a server,
// provider, workspace or activity ledger. The input file cannot select a
// checker executable. An optional page supplies a grade to compare only.
func gradeCorpus(ctx context.Context, args []string, out io.Writer) error {
	f := flag.NewFlagSet("grade", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	manifest := f.String("manifest-id", "", "expected corpus digest")
	checker := f.String("checker-id", "", "expected checker digest")
	number := f.Int("job", 0, "one-based job number")
	module := f.String("module", ".local/inference/invitecheck.wasm", "trusted local checker file")
	page := f.String("receipt", "", "optional page from isa mismatches")
	if f.Parse(args) != nil || f.NArg() != 1 || *number < 1 || !workset.Fingerprint(*manifest) || !workset.Fingerprint(*checker) {
		return errors.New("use isa corpus grade --manifest-id DIGEST --checker-id DIGEST --job N [--module FILE] [--receipt PAGE.json] CORPUS.ndjson")
	}
	var hasModule, hasReceipt bool
	f.Visit(func(v *flag.Flag) {
		switch v.Name {
		case "module":
			hasModule = true
		case "receipt":
			hasReceipt = true
		}
	})
	if err := ctx.Err(); err != nil {
		return err
	}
	b, err := boundedFile(f.Arg(0), workset.MaxBytes)
	if err != nil {
		return err
	}
	set, err := workset.Parse(bytes.NewReader(b))
	if err != nil {
		return err
	}
	m := set.Manifest()
	entry, ok := set.Entry(*number)
	if !ok || *manifest != m.Digest {
		return errors.New("job or approved manifest differs from the input")
	}
	cfg := config.Evaluator{Engine: m.Engine, Digest: *checker, Module: *module}
	if m.Engine != "" {
		if hasModule {
			return errors.New("the built-in policy checker accepts no module")
		}
		cfg.Module = ""
	}
	var receipt workset.Grade
	if hasReceipt {
		receipt, err = readMismatch(*page, set, *number, *checker)
		if err != nil {
			return err
		}
	}
	e, err := sandbox.OpenEvaluator(ctx, cfg)
	if err != nil {
		return err
	}
	defer e.Close()
	passed, err := e.Replay(ctx, set, *number)
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if passed < 0 || passed > entry.Count {
		return errors.New("inconsistent checker total")
	}
	result := localGrade{Source: "local_job", Manifest: m.Digest, Grade: workset.Grade{Entry: entry, Checker: e.Digest(), Passed: passed}, Differences: entry.Count - passed}
	if hasReceipt {
		if result.Grade != receipt {
			return errors.New("local evaluation disagrees with the saved grade")
		}
		result.Source = "local_job_matches_supplied_grade"
	}
	return json.NewEncoder(out).Encode(result)
}

// Check the whole supplied page. A well-formed match does not establish
// the origin of the receipt, its timing or a result for any other job.
func readMismatch(path string, set *workset.Prepared, number int, checker string) (workset.Grade, error) {
	var receipt workset.Grade
	data, err := boundedFile(path, 64<<10)
	if err != nil {
		return receipt, err
	}
	var page core.Mismatches
	if strictjson.Decode(bytes.NewReader(data), &page, 64<<10) != nil || len(page.Items) > 24 || !core.ValidID(page.Mission) {
		return receipt, errors.New("expected one page from isa mismatches")
	}
	previous := 0
	for _, x := range page.Items {
		entry, found := set.Entry(x.Number)
		if !found || x.Entry != entry || x.Checker != checker || x.Number <= previous ||
			x.Passed < 0 || x.Passed >= x.Count || !core.ValidID(x.Attempt) || !core.ValidID(x.Task) {
			return workset.Grade{}, errors.New("mismatch page differs from this checker or corpus")
		}
		previous = x.Number
		if x.Number == number {
			receipt = x.Grade
		}
	}
	if receipt.Number == 0 {
		return receipt, errors.New("requested job is absent from the mismatch page")
	}
	return receipt, nil
}
