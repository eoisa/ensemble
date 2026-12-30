package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/eoisa/isa-harness/internal/capacity"
	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/planning"
	"github.com/eoisa/isa-harness/internal/strictjson"
	"github.com/eoisa/isa-harness/internal/workset"
)

type measurement struct {
	Source   string             `json:"source"`
	Scenario *capacity.Scenario `json:"simulation,omitempty"`
	Result   capacity.Summary   `json:"result"`
}

func measure(args []string, out io.Writer) error {
	usage := "usage: isa capacity plan [--config FILE] LOAD.json | simulate [--scenario all] [--residents 35000] [--target 25000] [--seconds 1800] [--trace] | recount [--trace] [--corpus INPUT.ndjson] [--plan-id DIGEST] FILE.ndjson"
	if len(args) == 0 || args[0] == "--help" {
		fmt.Fprintln(out, usage)
		fmt.Fprintln(out, "Scenarios: "+strings.Join(capacity.Faults, ", "))
		return nil
	}
	f := flag.NewFlagSet("capacity "+args[0], flag.ContinueOnError)
	f.SetOutput(out)
	if args[0] == "plan" {
		path := f.String("config", env("ISA_CONFIG", ".local/config.json"), "deployment configuration with account limits")
		if err := f.Parse(args[1:]); err != nil {
			if err == flag.ErrHelp {
				return nil
			}
			return err
		}
		if f.NArg() != 1 {
			return errors.New(usage)
		}
		cfg, err := config.Read(*path)
		if err != nil {
			return err
		}
		file, err := os.Open(f.Arg(0))
		if err != nil {
			return err
		}
		defer file.Close()
		var load planning.Workload
		if err = strictjson.Decode(file, &load, 65536); err != nil {
			return err
		}
		plan, err := planning.Evaluate(cfg, load)
		if err != nil {
			return err
		}
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(plan)
	}
	trace := f.Bool("trace", false, "include per-second minima")
	enc := json.NewEncoder(out)
	switch args[0] {
	case "simulate":
		s := capacity.Scenario{}
		f.IntVar(&s.Residents, "residents", 35000, "logical residents, maximum 50000")
		f.IntVar(&s.Target, "target", 25000, "active worker target")
		f.IntVar(&s.Seconds, "seconds", 1800, "window in seconds, maximum 1800")
		f.Uint64Var(&s.Seed, "seed", 29, "phase seed")
		f.StringVar(&s.Fault, "scenario", "steady", "one of "+strings.Join(capacity.Faults, ", ")+", all")
		if err := f.Parse(args[1:]); err != nil {
			if err == flag.ErrHelp {
				return nil
			}
			return err
		}
		if f.NArg() != 0 {
			return errors.New(usage)
		}
		scenarios := []string{s.Fault}
		if s.Fault == "all" {
			scenarios = capacity.Faults
		}
		for _, scenario := range scenarios {
			s.Fault = scenario
			result, err := capacity.Simulate(s, *trace)
			if err != nil {
				return err
			}
			if err = enc.Encode(measurement{Source: "synthetic_schedule", Scenario: &s, Result: result}); err != nil {
				return err
			}
		}
		return nil
	case "recount":
		source := f.String("corpus", "", "compare job numbers and check digests against this original corpus")
		planID := f.String("plan-id", "", "require this original measurement plan")
		if err := f.Parse(args[1:]); err != nil {
			if err == flag.ErrHelp {
				return nil
			}
			return err
		}
		if f.NArg() != 1 {
			return errors.New(usage)
		}
		input := os.Stdin
		if f.Arg(0) != "-" {
			file, err := os.Open(f.Arg(0))
			if err != nil {
				return err
			}
			defer file.Close()
			input = file
		}
		var set *workset.Prepared
		if *source != "" {
			file, err := os.Open(*source)
			if err != nil {
				return err
			}
			defer file.Close()
			set, err = workset.Parse(file)
			if err != nil {
				return err
			}
		}
		result, err := capacity.RecountAgainst(input, *trace, set, *planID)
		if err != nil {
			return err
		}
		label := "supplied_records_unverified"
		if set != nil {
			label = "corpus_matched_timing_and_grades_unverified"
		}
		return enc.Encode(measurement{Source: label, Result: result})
	}
	return errors.New(usage)
}
