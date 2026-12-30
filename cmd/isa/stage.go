package main

import (
	"errors"
	"io"
	"os"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/staging"
	"github.com/eoisa/isa-harness/internal/strictjson"
)

func stage(path string, args []string, out io.Writer) error {
	if len(args) != 1 || args[0] == "" {
		return errors.New("set ISA_CONFIG and run isa stage PLAN.json")
	}
	c, err := config.Read(path)
	if err != nil {
		return errors.New("unable to read a valid workspace policy from ISA_CONFIG")
	}
	f, err := os.Open(args[0])
	if err != nil {
		return errors.New("cannot open staging plan")
	}
	defer f.Close()
	var p staging.Plan
	if strictjson.Decode(f, &p, 128<<10) != nil {
		return errors.New("invalid or oversized staging plan")
	}
	return staging.Render(out, c, p)
}

func checkStage(c *config.Config, command string) error {
	raw, ok := os.LookupEnv(staging.Environment)
	if !ok {
		return nil
	}
	return staging.Check(c, command, raw, os.Getenv)
}
