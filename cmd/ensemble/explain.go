package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"time"

	"github.com/eoisa/ensemble/internal/project"
	"github.com/eoisa/ensemble/internal/sandbox"
	"github.com/eoisa/ensemble/internal/workset"
)

type policyDifference struct {
	Case     int                       `json:"case"`
	Input    map[string]project.Scalar `json:"input"`
	Expected bool                      `json:"expected"`
	Actual   bool                      `json:"actual"`
}
type policyExplanation struct {
	Source      string             `json:"source"`
	Manifest    string             `json:"manifest"`
	Grade       workset.Grade      `json:"grade"`
	Differences int                `json:"differences"`
	Examples    []policyDifference `json:"examples"`
}

// Reproduce one partition locally. Only the operator who still has the
// source sees example inputs. Nothing is sent to the API or another worker.
func explainPolicy(ctx context.Context, args []string, out io.Writer) error {
	f := flag.NewFlagSet("explain", flag.ContinueOnError)
	id := f.String("matrix-id", "", "digest of the approved manifest")
	number := f.Int("job", 0, "one-based job number")
	page := f.String("receipt", "", "optional page from ensemble mismatches")
	sample := f.Int("sample", 3, "maximum examples to print (1–20)")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 1 || !workset.Fingerprint(*id) || *number < 1 || *sample < 1 || *sample > 20 {
		return errors.New("use ensemble corpus explain --matrix-id DIGEST --job N [--receipt PAGE.json] [--sample 3] POLICY.ndjson")
	}
	b, err := boundedFile(f.Arg(0), 32<<20)
	if err != nil {
		return err
	}
	set, err := workset.Parse(bytes.NewReader(b))
	if err != nil {
		return err
	}
	m := set.Manifest()
	shard, ok := m.Shard(*number)
	if !ok || m.Engine != workset.PolicyEngine || m.Digest != *id {
		return errors.New("expected a registered CEL job in the specified manifest")
	}
	checker, err := sandbox.PolicyDigest()
	if err != nil {
		return err
	}
	r := policyExplanation{Source: "local_policy", Manifest: m.Digest,
		Grade: workset.Grade{Entry: shard.Entry(), Checker: checker}, Examples: []policyDifference{}}
	var receipt workset.Grade
	if *page != "" {
		receipt, err = readMismatch(*page, set, *number, checker)
		if err != nil {
			return err
		}
	}
	matrix := set.Matrix()
	t, err := matrix.Compile(m)
	if err != nil {
		return err
	}
	program, err := t.CompilePolicy(set.Source())
	if err != nil {
		return err
	}
	deadline, cancel := context.WithTimeout(ctx, time.Duration(m.JobSeconds)*time.Second)
	defer cancel()
	job := program.Start()
	err = t.Walk(r.Grade.Entry, func(checks *project.FunctionChecks) error {
		for _, c := range checks.Cases {
			if err := deadline.Err(); err != nil {
				return err
			}
			v, err := job.Decide(c.Args)
			if err != nil {
				return err
			}
			expect, ok := c.Expect.Value.(bool)
			if !ok {
				return errors.New("invalid policy expectation")
			}
			if v == expect {
				r.Grade.Passed++
				continue
			}
			r.Differences++
			if len(r.Examples) < *sample {
				input := map[string]project.Scalar{}
				for i, a := range matrix.Axes {
					input[a.Name] = c.Args[i]
				}
				index := shard.First + r.Grade.Passed + r.Differences
				r.Examples = append(r.Examples, policyDifference{Case: index, Input: input, Expected: expect, Actual: v})
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if r.Grade.Passed+r.Differences != shard.Count {
		return errors.New("missing comparisons")
	}
	if *page != "" {
		if r.Grade != receipt {
			return errors.New("local evaluation disagrees with the saved grade")
		}
		r.Source = "local_policy_matches_supplied_grade"
	}
	return json.NewEncoder(out).Encode(r)
}
