package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/sandbox"
	"github.com/eoisa/isa-harness/internal/workset"
)

func corpusCommand(ctx context.Context, args []string, out io.Writer) error {
	if len(args) > 0 && args[0] == "grade" {
		return gradeCorpus(ctx, args[1:], out)
	}
	if len(args) > 0 && args[0] == "explain" {
		return explainPolicy(ctx, args[1:], out)
	}
	if len(args) == 1 && args[0] == "policy-digest" {
		digest, err := sandbox.PolicyDigest()
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(map[string]string{"engine": workset.PolicyEngine, "sha256": digest})
	}
	if len(args) > 0 && args[0] == "replay" {
		return replay(ctx, args[1:], out)
	}
	if len(args) >= 1 && args[0] == "example" {
		f := flag.NewFlagSet("example", flag.ContinueOnError)
		waitlist := f.Bool("waitlist", false, "check invitation priority and ties on a waiting list")
		count := f.Int("jobs", 32, "number of distinct tool jobs")
		size := f.Int("cases", 16, "examples for each job")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if f.NArg() != 0 {
			return errors.New("use --jobs and --cases")
		}
		if *waitlist {
			return workset.Waitlist(out, *count, *size)
		}
		return workset.Example(out, *count, *size)
	}
	if len(args) == 2 && args[0] == "check" {
		file, err := os.Open(args[1])
		if err != nil {
			return err
		}
		defer file.Close()
		set, err := workset.Parse(file)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(set.Manifest())
	}
	return errors.New("use isa corpus example, check, grade, explain, replay or policy-digest")
}

func (c apiClient) importCorpus(ctx context.Context, path, file string, out io.Writer) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	// Send only the exact bytes that passed validation even if a file is replaced.
	var data bytes.Buffer
	set, err := workset.Parse(io.TeeReader(f, &data))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	res, err := c.send(ctx, "POST", path, "application/x-ndjson", data.Bytes())
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var receipt struct {
		core.Receipt
		Manifest workset.Manifest `json:"manifest"`
	}
	if err = json.NewDecoder(res.Body).Decode(&receipt); err != nil || !core.ValidID(receipt.ID) || receipt.Manifest != set.Manifest() {
		return errors.New("registration receipt differs from the verified corpus")
	}
	return json.NewEncoder(out).Encode(receipt)
}
