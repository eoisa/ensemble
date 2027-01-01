package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/staging"
	"github.com/eoisa/ensemble/internal/strictjson"
	"github.com/eoisa/ensemble/internal/workset"
)

func stage(path string, args []string, out io.Writer) error {
	if len(args) != 1 || args[0] == "" {
		return errors.New("set ENSEMBLE_CONFIG and run ensemble stage PLAN.json")
	}
	c, err := config.Read(path)
	if err != nil {
		return errors.New("unable to read a valid workspace policy from ENSEMBLE_CONFIG")
	}
	p, err := loadPlan(args[0])
	if err != nil {
		return err
	}
	return staging.Render(out, c, p)
}

func loadPlan(file string) (staging.Plan, error) {
	f, err := os.Open(file)
	if err != nil {
		return staging.Plan{}, errors.New("cannot open staging plan")
	}
	defer f.Close()
	var p staging.Plan
	if strictjson.Decode(f, &p, 128<<10) != nil {
		return staging.Plan{}, errors.New("invalid or oversized staging plan")
	}
	return p, nil
}

func reviewStages(args []string, out io.Writer) error {
	if len(args) < 4 || len(args)%2 != 0 || len(args) > 2*staging.MaxInputs {
		return errors.New("use ensemble stage-review CONFIG PLAN CONFIG PLAN ... with 2 to 32 pairs")
	}
	inputs := make([]staging.StageInput, len(args)/2)
	for i := range inputs {
		c, err := config.Read(args[2*i])
		if err != nil {
			return fmt.Errorf("cannot read a valid policy for pair %d", i+1)
		}
		p, err := loadPlan(args[2*i+1])
		if err != nil {
			return fmt.Errorf("cannot read a valid staging plan for pair %d", i+1)
		}
		inputs[i] = staging.StageInput{Policy: c, Plan: p}
	}
	report, err := staging.ReviewSet(inputs)
	if err != nil {
		return err
	}
	if err = json.NewEncoder(out).Encode(report); err != nil {
		return err
	}
	if len(report.Findings) > 0 {
		return errors.New("review the reported workspace conflicts before staging")
	}
	return nil
}

func checkStage(c *config.Config, command string) error {
	raw, ok := os.LookupEnv(staging.Environment)
	if !ok {
		return nil
	}
	return staging.Check(c, command, raw, os.Getenv)
}

func stageCapacity(args []string, out io.Writer) error {
	const usage = "use ensemble stage-capacity CONFIG PLAN MATRIX TARGET LOST_REPLICAS or TARGET --nodes N PODS"
	nodes := len(args) == 7 && args[4] == "--nodes"
	if len(args) != 5 && !nodes {
		return errors.New(usage)
	}
	target, e1 := strconv.Atoi(args[3])
	count := args[4]
	if nodes {
		count = args[5]
	}
	lost, e2 := strconv.Atoi(count)
	if e1 != nil || e2 != nil || target <= 0 || lost < 0 || strconv.Itoa(target) != args[3] || strconv.Itoa(lost) != count || nodes && lost == 0 {
		return errors.New(usage)
	}
	c, err := config.Read(args[0])
	if err != nil {
		return errors.New("cannot read the workspace policy")
	}
	p, err := loadPlan(args[1])
	if err != nil {
		return err
	}
	f, err := os.Open(args[2])
	if err != nil {
		return errors.New("cannot open the matrix")
	}
	defer f.Close()
	source, err := workset.Parse(f)
	if err != nil {
		return errors.New("cannot read a valid matrix")
	}
	var report staging.CapacityCheck
	if nodes {
		pods := os.Stdin
		if args[6] != "-" {
			pods, err = os.Open(args[6])
			if err != nil {
				return errors.New("cannot open the worker pod list")
			}
			defer pods.Close()
		}
		report, err = staging.CheckWorkerNodes(c, p, source, target, lost, pods)
	} else {
		report, err = staging.CheckCapacity(c, p, source, target, lost)
	}
	if err != nil {
		return err
	}
	if err = json.NewEncoder(out).Encode(report); err != nil {
		return err
	}
	if len(report.Findings) > 0 {
		return errors.New("the current worker plan falls short of the requested scenario")
	}
	return nil
}
