package main

import (
	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"testing"
)

func TestDevicePoolBoundary(t *testing.T) {
	for _, key := range []string{"ENSEMBLE_DEMO_SPLIT_DEVICE", "ENSEMBLE_EVALUATOR", "ENSEMBLE_POOL_LOGIN", "ENSEMBLE_DEVICE_CHECKER", "ENSEMBLE_DEVICE_SOCKET", "ENSEMBLE_NATS_URL"} {
		t.Setenv(key, "")
	}
	cfg := &config.Config{Demo: true, Workspaces: []config.Workspace{{}}}
	valid := func(worker bool, want core.AssignmentPool) {
		t.Helper()
		if got, err := demoAssignmentPool(cfg, false, worker); err != nil || got != want {
			t.Fatal(got, err)
		}
	}
	reject := func(api, worker bool) {
		t.Helper()
		if _, err := demoAssignmentPool(cfg, api, worker); err == nil {
			t.Fatal("accepted inconsistent deployment")
		}
	}
	valid(false, core.AllTasks)
	t.Setenv("ENSEMBLE_DEMO_SPLIT_DEVICE", "true")
	reject(false, false)
	reject(false, true)
	t.Setenv("ENSEMBLE_DEVICE_CHECKER", "checker")
	t.Setenv("ENSEMBLE_DEVICE_SOCKET", "socket")
	valid(false, core.OnDeviceTasks)
	reject(true, false)
	cfg.Demo = false
	reject(false, false)
	cfg.Demo = true
	t.Setenv("ENSEMBLE_POOL_LOGIN", "dedicated")
	reject(false, false)
	reject(false, true)
	t.Setenv("ENSEMBLE_DEVICE_SOCKET", "")
	reject(false, true)
	t.Setenv("ENSEMBLE_DEVICE_CHECKER", "")
	valid(true, core.NonDeviceTasks)
	cfg.Workspaces = append(cfg.Workspaces, config.Workspace{})
	reject(false, true)
	cfg.Workspaces = cfg.Workspaces[:1]
	t.Setenv("ENSEMBLE_NATS_URL", "remote")
	reject(false, true)
	t.Setenv("ENSEMBLE_NATS_URL", "")
	t.Setenv("ENSEMBLE_EVALUATOR", "unregistered")
	reject(false, true)
	t.Setenv("ENSEMBLE_EVALUATOR", "")
	t.Setenv("ENSEMBLE_DEMO_SPLIT_DEVICE", "typo")
	reject(false, true)
}
