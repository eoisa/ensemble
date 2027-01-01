package main

import (
	"os"
	"testing"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/staging"
)

func TestMatrixProcessScope(t *testing.T) {
	t.Setenv(staging.Environment, "unbound")
	if err := os.Unsetenv(staging.Environment); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ENSEMBLE_EVALUATOR", "")
	t.Setenv("ENSEMBLE_DEVICE_CHECKER", "")
	t.Setenv("ENSEMBLE_POOL_LOGIN", "dedicated")
	t.Setenv("ENSEMBLE_MATRIX_CHILD_THREADS", "")
	single := &config.Config{Workspaces: []config.Workspace{{}}}
	if n, err := matrixParallelism(single, false); n != 0 || err != nil {
		t.Fatal("disabled", n, err)
	}
	for _, value := range []string{"0", "-1", "513", "2.5", "bogus", "1 "} {
		t.Setenv("ENSEMBLE_MATRIX_CHILD_THREADS", value)
		if _, err := matrixParallelism(single, true); err == nil {
			t.Fatal("accepted", value)
		}
	}
	t.Setenv("ENSEMBLE_MATRIX_CHILD_THREADS", "2")
	if _, err := matrixParallelism(single, false); err == nil {
		t.Fatal("combined API")
	}
	if _, err := matrixParallelism(&config.Config{Workspaces: []config.Workspace{{}, {}}}, true); err == nil {
		t.Fatal("multiple workspaces")
	}
	if n, err := matrixParallelism(single, true); err != nil || n != 2 {
		t.Fatal("valid worker", n, err)
	}
	var e evaluators
	if err := e.Open(t.Context(), single, 4, 2); err == nil {
		t.Fatal("missing evaluator")
	}
	t.Setenv("ENSEMBLE_POOL_LOGIN", "")
	if _, err := matrixParallelism(single, true); err == nil {
		t.Fatal("no dedicated role")
	}
	t.Setenv("ENSEMBLE_POOL_LOGIN", "dedicated")
	t.Setenv(staging.Environment, "")
	if _, err := matrixParallelism(single, true); err == nil {
		t.Fatal("staged worker not covered by the binding")
	}
}
