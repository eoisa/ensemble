package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/intake"
	"github.com/eoisa/ensemble/internal/project"
	"github.com/eoisa/ensemble/internal/strictjson"
)

var errSnapshotUsage = errors.New("use ensemble snapshot locate --under SUBDIRECTORY --commit FULL_ID [--repo DIR] [--out NEW] PORTFOLIO.json, ensemble snapshot split [--pair-statements] --out NEW_DIR PROTECTED.json, ensemble snapshot prepare [--portfolio] [--repo DIR] [--commit FULL_ID] [--out NEW] PLAN.json or ensemble snapshot check [--portfolio] [--repo DIR] [--commit FULL_ID] PLAN.json SNAPSHOT.json")

func snapshotCommand(ctx context.Context, args []string, out io.Writer) error {
	if len(args) > 0 && args[0] == "locate" {
		return locateCommand(ctx, args[1:], out)
	}
	if len(args) > 0 && args[0] == "split" {
		return splitSnapshot(ctx, args[1:], out)
	}
	if len(args) == 0 || args[0] != "prepare" && args[0] != "check" {
		return errSnapshotUsage
	}
	verify := args[0] == "check"
	flags := flag.NewFlagSet("snapshot", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	portfolio := flags.Bool("portfolio", false, "survey all permitted areas with the local protected checker")
	dir := flags.String("repo", ".", "checkout root")
	commit := flags.String("commit", "", "full commit ID, defaults to HEAD")
	var dest string
	if !verify {
		flags.StringVar(&dest, "out", "", "create a new private file")
	}
	if flags.Parse(args[1:]) != nil || *dir == "" || dest == "-" || verify && flags.NArg() != 2 || !verify && flags.NArg() != 1 {
		return errSnapshotUsage
	}
	var empty bool
	flags.Visit(func(f *flag.Flag) {
		if f.Value.String() == "" {
			empty = true
		}
	})
	if empty {
		return errSnapshotUsage
	}
	plan, err := snapshotInput(flags.Arg(0))
	if err != nil {
		return err
	}
	var receipt intake.Receipt
	var data []byte
	if *portfolio {
		receipt, data, err = survey(ctx, *dir, *commit, plan, "", nil)
	} else {
		receipt, data, err = intake.Prepare(ctx, *dir, *commit, plan)
	}
	if err != nil {
		return err
	}
	if receipt.Action == "no_change" {
		if verify {
			return errors.New("no qualifying change to match a snapshot")
		}
		return json.NewEncoder(out).Encode(receipt)
	}
	if verify {
		other, err := snapshotInput(flags.Arg(1))
		if err != nil {
			return err
		}
		if !bytes.Equal(other, data) {
			return errors.New("snapshot does not exactly match the plan and selected Git commit")
		}
		receipt.Action = "matched"
	} else if dest != "" {
		if err = writeSubmission(dest, data); err != nil {
			return err
		}
		receipt.Action = "created"
	}
	return json.NewEncoder(out).Encode(receipt)
}

func snapshotInput(name string) ([]byte, error) {
	// Reject pipes before opening, and keep paths, parsing errors and
	// possible private data in documents out of the command's output.
	info, err := os.Lstat(name)
	if err == nil && info.Mode().IsRegular() {
		if data, err := boundedFile(name, 4<<20); err == nil {
			return data, nil
		}
	}
	return nil, errors.New("expected a regular, nonempty JSON file up to 4 MiB")
}

func writeSubmission(name string, data []byte) error {
	f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return errors.New("choose a new output file in a writable, private directory")
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(name)
		return errors.New("could not finish writing the output file")
	}
	return nil
}

func (c apiClient) importSnapshot(ctx context.Context, path string, args []string, out io.Writer) error {
	var expect string
	if len(args) == 3 && args[0] == "--sha256" {
		expect = args[1]
		if len(expect) != 64 {
			return errors.New("supply the reviewed snapshot SHA-256")
		}
		args = args[2:]
	}
	if len(args) != 1 || args[0] == "--sha256" {
		return errors.New("use ensemble import [--sha256 DIGEST] SNAPSHOT.json")
	}
	data, err := snapshotInput(args[0])
	if err != nil {
		return err
	}
	if expect != "" && core.Digest(data) != strings.ToLower(expect) {
		return errors.New("reviewed digest differs, no upload attempted")
	}
	var sub project.Submission
	if err = strictjson.Decode(bytes.NewReader(data), &sub, 4<<20); err != nil {
		return err
	}
	if _, err = sub.Prepare(); err != nil {
		return err
	}
	// Send the exact bytes that passed validation and digest comparison.
	// Never reopen an operator-supplied path after the check.
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	response, err := c.send(ctx, http.MethodPost, path, "application/json", data)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	var receipt core.Receipt
	if err = json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&receipt); err != nil || !core.ValidID(receipt.ID) {
		return errors.New("missing import receipt, check the workspace before retrying")
	}
	return json.NewEncoder(out).Encode(receipt)
}

var errLocateUsage = errors.New("use ensemble snapshot locate --under SUBDIRECTORY --commit FULL_ID [--repo DIR] [--out NEW] PORTFOLIO.json")

func locateCommand(ctx context.Context, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("locate", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	// Do not accept a later scope or destination that silently replaces the first.
	once := func(name, initial, usage string) *string {
		seen := false
		flags.Func(name, usage, func(value string) error {
			if seen || value == "" {
				return errLocateUsage
			}
			seen = true
			initial = value
			return nil
		})
		return &initial
	}
	dir := once("repo", ".", "local checkout root")
	commit := once("commit", "", "full commit")
	under := once("under", "", "authorized repository subdirectory")
	dest := once("out", "", "new private portfolio")
	if flags.Parse(args) != nil || *dir == "" || *commit == "" || *under == "" || flags.NArg() != 1 || *dest == "-" {
		return errLocateUsage
	}
	raw, err := snapshotInput(flags.Arg(0))
	if err != nil {
		return err
	}
	receipt, data, err := intake.LocatePortfolio(ctx, *dir, *commit, *under, raw)
	if err != nil {
		return err
	}
	if *dest != "" {
		if err = writeSubmission(*dest, data); err != nil {
			return err
		}
	}
	return json.NewEncoder(out).Encode(receipt)
}
