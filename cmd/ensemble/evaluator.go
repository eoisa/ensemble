package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/sandbox"
	"github.com/eoisa/ensemble/internal/staging"
)

// Hosted workspaces pin an operator-approved path and digest in the
// deployment. The local demo may instead use its own build output.
type evaluators struct {
	profiles  map[core.Scope]string
	modules   map[core.Scope]*sandbox.Evaluator
	verifiers map[core.Scope]*sandbox.Evaluator
	opened    map[string]*sandbox.Evaluator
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
	fallback := os.Getenv("ENSEMBLE_DEVICE_CHECKER")
	if os.Getenv("ENSEMBLE_DEMO_SPLIT_DEVICE") == "true" {
		// A chooser cannot promise that checker workers have its device's WASI file.
		fallback = ""
	}
	if module := env("ENSEMBLE_EVALUATOR", fallback); module != "" {
		if !cfg.Demo || !filepath.IsAbs(module) {
			return errors.New("ENSEMBLE_EVALUATOR requires an absolute module path in a loopback demo")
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
		if profile.Engine != "" {
			if err := sandbox.ValidateEvaluator(*profile); err != nil {
				return err
			}
			if slots != 0 && threads == 0 {
				return errors.New("policy checks require a dedicated worker with ENSEMBLE_MATRIX_CHILD_THREADS")
			}
		}
		e.profiles[w.Scope] = profile.Digest
		if slots == 0 {
			continue
		}
		binding := profile.Engine + ":" + profile.Digest
		if _, ok := e.opened[binding]; !ok {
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
			e.opened[binding] = runner
		}
		e.modules[w.Scope] = e.opened[binding]
	}
	return nil
}

// A connected task worker can need a source verifier without having
// permission to run arbitrary evaluation jobs. Keep the two maps distinct.
// A dedicated matrix process cannot serve this path. Only an in-process
// WASI module for the same approved bytes can be shared.
func (e *evaluators) prepareVerifiers(ctx context.Context, cfg *config.Config, threads int) error {
	e.verifiers = make(map[core.Scope]*sandbox.Evaluator)
	for _, w := range cfg.Workspaces {
		pin := w.Sandbox
		if pin == nil {
			continue
		}
		key := ":" + pin.Digest
		if threads != 0 {
			key = "verifier:" + pin.Digest
		}
		if e.opened[key] == nil {
			runner, err := sandbox.OpenEvaluator(ctx, config.Evaluator{Module: pin.Module, Digest: pin.Digest})
			if err != nil {
				return err
			}
			e.opened[key] = runner
		}
		e.verifiers[w.Scope] = e.opened[key]
	}
	return nil
}

func matrixParallelism(cfg *config.Config, workerOnly bool) (int, error) {
	raw := os.Getenv("ENSEMBLE_MATRIX_CHILD_THREADS")
	if raw == "" {
		return 0, nil
	}
	_, staged := os.LookupEnv(staging.Environment)
	if !workerOnly || len(cfg.Workspaces) != 1 || os.Getenv("ENSEMBLE_POOL_LOGIN") == "" || staged && checkStage(cfg, "worker") != nil {
		return 0, errors.New("matrix child requires an independent single-workspace worker and dedicated login")
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > 512 {
		return 0, errors.New("invalid ENSEMBLE_MATRIX_CHILD_THREADS")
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

// A split device demo keeps the local model in the combined loopback
// process. Dedicated single-workspace logins handle every other task.
// These filters narrow claims, never replace workspace membership.
func demoAssignmentPool(c *config.Config, apiOnly, workerOnly bool) (core.AssignmentPool, error) {
	raw := os.Getenv("ENSEMBLE_DEMO_SPLIT_DEVICE")
	if raw == "" || raw == "false" {
		return core.AllTasks, nil
	}
	denied := errors.New("ENSEMBLE_DEMO_SPLIT_DEVICE=true needs the combined loopback device and dedicated demo workers")
	if raw != "true" || c == nil || !c.Demo || apiOnly || os.Getenv("ENSEMBLE_NATS_URL") != "" || os.Getenv("ENSEMBLE_EVALUATOR") != "" {
		return 0, denied
	}
	socket := os.Getenv("ENSEMBLE_DEVICE_SOCKET")
	checker := os.Getenv("ENSEMBLE_DEVICE_CHECKER")
	if workerOnly {
		if len(c.Workspaces) != 1 || os.Getenv("ENSEMBLE_POOL_LOGIN") == "" || socket != "" || checker != "" {
			return 0, denied
		}
		return core.NonDeviceTasks, nil
	}
	if socket == "" || checker == "" || os.Getenv("ENSEMBLE_POOL_LOGIN") != "" {
		return 0, denied
	}
	return core.OnDeviceTasks, nil
}
