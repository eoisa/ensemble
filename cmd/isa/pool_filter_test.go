package main

import (
	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"testing"
)

func TestDevicePoolBoundary(t *testing.T) {
	for _, key := range []string{"ISA_DEMO_SPLIT_DEVICE", "ISA_EVALUATOR", "ISA_POOL_LOGIN", "ISA_DEVICE_CHECKER", "ISA_DEVICE_SOCKET", "ISA_NATS_URL"} {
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
	t.Setenv("ISA_DEMO_SPLIT_DEVICE", "true")
	reject(false, false)
	reject(false, true)
	t.Setenv("ISA_DEVICE_CHECKER", "checker")
	t.Setenv("ISA_DEVICE_SOCKET", "socket")
	valid(false, core.OnDeviceTasks)
	reject(true, false)
	cfg.Demo = false
	reject(false, false)
	cfg.Demo = true
	t.Setenv("ISA_POOL_LOGIN", "dedicated")
	reject(false, false)
	reject(false, true)
	t.Setenv("ISA_DEVICE_SOCKET", "")
	reject(false, true)
	t.Setenv("ISA_DEVICE_CHECKER", "")
	valid(true, core.NonDeviceTasks)
	cfg.Workspaces = append(cfg.Workspaces, config.Workspace{})
	reject(false, true)
	cfg.Workspaces = cfg.Workspaces[:1]
	t.Setenv("ISA_NATS_URL", "remote")
	reject(false, true)
	t.Setenv("ISA_NATS_URL", "")
	t.Setenv("ISA_EVALUATOR", "unregistered")
	reject(false, true)
	t.Setenv("ISA_EVALUATOR", "")
	t.Setenv("ISA_DEMO_SPLIT_DEVICE", "typo")
	reject(false, true)
}
