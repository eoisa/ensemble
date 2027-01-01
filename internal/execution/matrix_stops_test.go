package execution

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/eoisa/isa-harness/internal/core"
)

func TestMatrixStopAccountingLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parent, cancel := context.WithCancel(t.Context())
		cancel()
		cancelled := &pgconn.PgError{Code: "57014"}
		for _, stop := range []error{nil, core.ErrStale, core.ErrDenied, context.DeadlineExceeded, context.Canceled, &pgconn.PgError{Code: "42501"}, errors.Join(cancelled, core.ErrStale)} {
			calls := 0
			err := recordMatrixStop(parent, func(ctx context.Context) error { calls++; return stop })
			if calls != 1 || err != stop {
				t.Fatalf("unexpected replay of %v: %d calls, got %v", stop, calls, err)
			}
		}
		for _, result := range []error{nil, cancelled, core.ErrStale} {
			calls := 0
			start := time.Now()
			err := recordMatrixStop(parent, func(ctx context.Context) error {
				if until, ok := ctx.Deadline(); !ok || until.Sub(start) != core.Lease || ctx.Err() != nil {
					t.Fatalf("incorrect accounting window: %v %v", until, ctx.Err())
				}
				calls++
				if calls == 1 {
					time.Sleep(core.Lease / 2)
					return cancelled
				}
				return result
			})
			if calls != 2 || err != result {
				t.Fatalf("expected one replay: %d calls, got %v", calls, err)
			}
		}
		calls := 0
		err := recordMatrixStop(parent, func(ctx context.Context) error {
			calls++
			<-ctx.Done()
			return cancelled
		})
		if calls != 1 || err != cancelled {
			t.Fatal("retried outside deadline")
		}
	})
}
