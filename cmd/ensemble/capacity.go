package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/eoisa/ensemble/internal/capacity"
	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/planning"
	"github.com/eoisa/ensemble/internal/strictjson"
	"github.com/eoisa/ensemble/internal/workset"
)

type measurement struct {
	Gaps     *capacity.GapAnalysis `json:"progressGaps,omitempty"`
	Source   string                `json:"source"`
	Observer *observerWindow       `json:"observer,omitempty"`
	Scenario *capacity.Scenario    `json:"simulation,omitempty"`
	Result   capacity.Summary      `json:"result"`
}

func measure(args []string, out io.Writer) error {
	usage := "usage: ensemble capacity plan [--config FILE] LOAD.json | simulate [--scenario all] [--residents 35000] [--target 25000] [--seconds 1800] [--trace] | recount [--trace|--timeline] [--gap-analysis] [--corpus INPUT.ndjson] [--plan-id DIGEST] [--offer-id DIGEST --choice MISSION.json] [--quiet-reads FILE --busy-reads FILE] FILE.ndjson"
	if len(args) == 0 || args[0] == "--help" {
		fmt.Fprintln(out, usage)
		fmt.Fprintln(out, "Scenarios: "+strings.Join(capacity.Faults, ", "))
		return nil
	}
	f := flag.NewFlagSet("capacity "+args[0], flag.ContinueOnError)
	f.SetOutput(out)
	if args[0] == "plan" {
		path := f.String("config", env("ENSEMBLE_CONFIG", ".local/ensemble/config.json"), "deployment configuration with account limits")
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
		gaps := f.Bool("gap-analysis", false, "find the tightest progress gap that still supports the declared target")
		timeline := f.Bool("timeline", false, "include per-second minima, peaks, missed time and available job limits")
		source := f.String("corpus", "", "compare job numbers and check digests against this original corpus")
		planID := f.String("plan-id", "", "require this original measurement plan")
		quiet := f.String("quiet-reads", "", "saved read sample from before launch")
		busy := f.String("busy-reads", "", "saved read sample during the declared window")
		offerID := f.String("offer-id", "", "original offer digest from the launch receipt")
		choicePath := f.String("choice", "", "selected mission object from the approved run")
		if err := f.Parse(args[1:]); err != nil {
			if err == flag.ErrHelp {
				return nil
			}
			return err
		}
		if f.NArg() != 1 {
			return errors.New(usage)
		}
		checkReads := false
		f.Visit(func(v *flag.Flag) {
			if v.Name == "quiet-reads" || v.Name == "busy-reads" {
				checkReads = true
			}
		})
		var pair readPair
		if checkReads {
			if *quiet == "" || *busy == "" || *source == "" || !workset.Fingerprint(*planID) {
				return errors.New("checking observer timing requires --quiet-reads, --busy-reads, --plan-id and --corpus")
			}
			var err error
			pair, err = readLatencyPair(*quiet, *busy)
			if err != nil {
				return err
			}
		}
		checkChoice := *offerID != "" || *choicePath != ""
		if checkChoice && (!workset.Fingerprint(*offerID) || !workset.Fingerprint(*planID) || *choicePath == "" || *source == "") {
			return errors.New("verifying the selection requires --offer-id, --choice, --plan-id and --corpus")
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
		var result capacity.Summary
		var checkErr error
		var analysis *capacity.GapAnalysis
		if *gaps {
			result, analysis, checkErr = capacity.RecountGaps(input, *trace || checkReads, *timeline, set, *planID)
		} else if *timeline {
			result, checkErr = capacity.RecountTimeline(input, set, *planID)
		} else {
			result, checkErr = capacity.RecountAgainst(input, *trace || checkReads, set, *planID)
		}
		if checkErr != nil {
			return checkErr
		}
		label := "supplied_records_unverified"
		if set != nil {
			label = "corpus_matched_timing_and_grades_unverified"
		}
		if checkChoice {
			file, err := os.Open(*choicePath)
			if err != nil {
				return err
			}
			defer file.Close()
			var m core.Mission
			if strictjson.Decode(file, &m, 1<<20) != nil || !m.MatchesChoice(*offerID, result.Window) {
				return errors.New("mission or selected program does not match the saved offer and plan")
			}
			label = "offer_and_corpus_matched_timing_and_grades_unverified"
		}
		m := measurement{Source: label, Result: result, Gaps: analysis}
		if checkReads {
			var err error
			m.Observer, err = pair.overlay(result)
			if err != nil {
				return err
			}
			if !*trace && !*timeline {
				m.Result.Trace = nil
			}
		}
		if err := enc.Encode(m); err != nil {
			return err
		}
		if checkReads && !m.Observer.MeetsBoth {
			return errors.New("measured work or staging read latency missed a target")
		}
		return nil
	}
	return errors.New(usage)
}
