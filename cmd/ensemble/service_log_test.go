package main

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/staging"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestWorkerLoginRefusal(t *testing.T) {
	cause := errors.Join(core.ErrPoolLogin, errors.New("private login value"))
	for _, step := range []processStage{"database connection", "database access checks"} {
		got := step.failure([]string{"worker"}, cause)
		if got.Error() != "worker failed during "+string(step)+" (pool_login)" {
			t.Fatal("expected a specific, bounded worker login error")
		}
	}
}

func TestStartupLog(t *testing.T) {
	const private = "synthetic-customer-config-name"
	var err error = &pgconn.PgError{Message: private, Code: "28P01"}
	phase := processStage("database connection")
	for _, action := range []string{"serve", "worker", "probe", "check-isolation"} {
		if got := phase.failure([]string{action, private}, err).Error(); got != action+" failed during database connection (database_login)" {
			t.Fatal("unbounded service diagnostic")
		}
	}
	for _, action := range []string{"init", "migrate", "sync", "recover", "clear-restore"} {
		raw := &pgconn.ParseConfigError{ConnString: private}
		got := phase.failure([]string{action}, raw).Error()
		if got != action+" failed during database connection (database_connection)" {
			t.Fatal("unbounded database diagnostic")
		}
		plain := errors.New("set ENSEMBLE_ADMIN_URL for migration")
		if phase.failure([]string{action}, plain) != plain {
			t.Fatal("lost setup guidance")
		}
	}
	if phase.failure([]string{"solve"}, err) != err || phase.failure(nil, err) != err {
		t.Fatal("changed the operator CLI")
	}
	t.Setenv("ENSEMBLE_CONFIG", filepath.Join(t.TempDir(), private))
	if _, set := os.LookupEnv(staging.StartupEnvironment); set {
		t.Skip("requires a non-staged test process")
	}
	for _, cmd := range []string{"serve", "worker", "probe"} {
		args := []string{cmd}
		var step processStage
		err := runCommand(t.Context(), args, func(string, string) (net.Listener, error) {
			t.Fatal("opened listener despite missing config")
			return nil, errors.New("bad listener")
		}, &step)
		if err == nil {
			t.Fatal("missing error")
		}
		got := step.failure(args, err).Error()
		if strings.Contains(got, private) || !strings.HasPrefix(got, cmd+" failed during ") || step == "startup" {
			t.Fatal("unbounded startup diagnostic", cmd)
		}
	}
}
