package execution

import (
	"bytes"
	"context"
	"fmt"
	"github.com/eoisa/isa-harness/internal/core"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
)

func TestWorkerServiceLog(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var output bytes.Buffer
		saved := slog.Default()
		slog.SetDefault(slog.New(slog.NewJSONHandler(&output, nil)))
		defer slog.SetDefault(saved)
		const private = "private-synthetic-task"
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		a, b := core.Scope{Tenant: "first", Space: "space"}, core.Scope{Tenant: "other", Space: "space"}
		var claimed atomic.Bool
		go runPool(ctx, []core.Scope{a, b}, 2, nil, nil, func(_ context.Context, s core.Scope, _ int) ([]func() error, error) {
			if s == a {
				return nil, fmt.Errorf("%s: %w", private, core.ErrLimit)
			}
			if claimed.Swap(true) {
				return nil, core.ErrIdle
			}
			return []func() error{func() error { return fmt.Errorf("%s: %w", private, core.ErrDenied) }}, nil
		})
		synctest.Wait()
		stop()
		synctest.Wait()
		got := output.String()
		if strings.Contains(got, private) || !strings.Contains(got, `"cause":"limit"`) || !strings.Contains(got, `"cause":"permission"`) {
			t.Fatal("private detail in worker failure or missing category")
		}
	})
}
