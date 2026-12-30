package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/sandbox"
	"github.com/eoisa/isa-harness/internal/staging"
)

// Hosted workspaces pin an operator-approved path and digest in the
// deployment. The local demo may instead use its own build output.
type evaluators struct {
	profiles map[core.Scope]string
	modules  map[core.Scope]*sandbox.Evaluator
	opened   map[string]*sandbox.Evaluator
}

func (e *evaluators) Close() {
	for _, runner := range e.opened {
		runner.Close()
	}
}

func (e *evaluators) Open(ctx context.Context, cfg *config.Config, slots, threads int) error {
	e.profiles = map[core.Scope]string{}
	e.modules = map[core.Scope]*sandbox.Evaluator{}
	e.opened = map[string]*sandbox.Evaluator{}
	var demo *config.Evaluator
	if module := env("ISA_EVALUATOR", os.Getenv("ISA_DEVICE_CHECKER")); module != "" {
		if !cfg.Demo || !filepath.IsAbs(module) {
			return errors.New("ISA_EVALUATOR requires an absolute module path in a loopback demo")
		}
		b, err := boundedFile(module, 32<<20)
		if err != nil {
			return err
		}
		demo = &config.Evaluator{Module: module, Digest: core.Digest(b)}
	}
	for _, w := range cfg.Workspaces {
		profile := w.Evaluator
		if profile == nil {
			profile = demo
		}
		if profile == nil {
			if threads != 0 {
				return errors.New("matrix child needs an approved evaluator")
			}
			continue
		}
		e.profiles[w.Scope] = profile.Digest
		if slots == 0 {
			continue
		}
		if _, ok := e.opened[profile.Digest]; !ok {
			var runner *sandbox.Evaluator
			var err error
			if threads == 0 {
				runner, err = sandbox.OpenEvaluator(ctx, *profile)
			} else {
				runner, err = sandbox.OpenMatrixWorker(ctx, *profile, threads, slots)
			}
			if err != nil {
				return err
			}
			e.opened[profile.Digest] = runner
		}
		e.modules[w.Scope] = e.opened[profile.Digest]
	}
	return nil
}

func matrixParallelism(cfg *config.Config, workerOnly bool) (int, error) {
	raw := os.Getenv("ISA_MATRIX_CHILD_THREADS")
	if raw == "" {
		return 0, nil
	}
	_, staged := os.LookupEnv(staging.Environment)
	if !workerOnly || len(cfg.Workspaces) != 1 || os.Getenv("ISA_POOL_LOGIN") == "" || staged {
		return 0, errors.New("matrix child requires an independent single-workspace worker and dedicated login")
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > 512 {
		return 0, errors.New("invalid ISA_MATRIX_CHILD_THREADS")
	}
	return n, nil
}

func (e *evaluators) ready() bool {
	for _, runner := range e.opened {
		if !runner.MatrixReady() {
			return false
		}
	}
	return true
}
