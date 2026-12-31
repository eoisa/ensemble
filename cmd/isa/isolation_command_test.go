package main

import (
	"github.com/eoisa/isa-harness/internal/staging"
	"strings"
	"testing"
)

func TestStartupCommand(t *testing.T) {
	t.Setenv(staging.StartupEnvironment, "invalid-sentinel")
	for _, args := range [][]string{{"check-isolation", "extra"}, {"check-isolation"}, {"serve"}, {"worker"}} {
		if err := run(t.Context(), args); err == nil || strings.Contains(err.Error(), "sentinel") {
			t.Fatal("failed to isolate or disclosed configuration")
		}
	}
	t.Setenv("ISA_CONFIG", "/run/isa/config.json")
	t.Setenv("ISA_DATABASE_URL", "synthetic-sentinel")
	if err := run(t.Context(), []string{"check-isolation"}); err == nil || !strings.Contains(err.Error(), "unexpected application settings") {
		t.Fatal(err)
	}
}
