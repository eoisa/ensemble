package execution

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/observed"
	"github.com/eoisa/isa-harness/internal/workset"
)

func TestRenewalSchedule(t *testing.T) {
	type report struct{ seconds, pages int }
	for _, tc := range []struct {
		name   string
		modify func(*core.Job)
		pages  int
		want   []report
	}{
		{"complete", nil, 71, []report{{2, 71}, {12, 83}, {22, 83}}},
		{"waiting", nil, 0, []report{{10, 83}, {20, 83}}},
		{"reserved", func(j *core.Job) { j.Reservation = 1 }, 71, []report{{10, 83}, {20, 83}}},
		{"request", func(j *core.Job) { j.Request = &core.ModelRequest{} }, 71, []report{{10, 83}, {20, 83}}},
		{"local", func(j *core.Job) { j.Mission.Mode = core.Local }, 71, []report{{10, 83}, {20, 83}}},
		{"other", func(j *core.Job) { j.Matrix = nil }, 71, []report{{10, 83}, {20, 83}}},
		{"missing", func(j *core.Job) { j.Task.Pack = nil }, 71, []report{{10, 83}, {20, 83}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				job := core.Job{Mission: core.Mission{Mode: core.Evaluation}, Matrix: &workset.Matrix{}, Task: core.Task{Pack: &workset.Entry{}}}
				if tc.modify != nil {
					tc.modify(&job)
				}
				ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
				defer cancel()
				ctx, pages := observed.TrackPages(ctx)
				go func() {
					time.Sleep(time.Second)
					if tc.pages > 0 {
						observed.PageComplete(ctx, tc.pages)
					}
					time.Sleep(3 * time.Second)
					observed.PageComplete(ctx, 83)
				}()
				start := time.Now()
				var got []report
				err := renewWhileRunning(ctx, job, pages, func(next core.Job) error {
					dt := time.Since(start)
					if dt%time.Second != 0 {
						t.Fatalf("unexpected time %v", dt)
					}
					got = append(got, report{int(dt / time.Second), next.PageCases})
					next.PageCases = 0
					if !reflect.DeepEqual(next, job) {
						t.Fatal("issued job changed")
					}
					return nil
				})
				if err != nil || !slices.Equal(got, tc.want) {
					t.Fatalf("got %+v (%v), want %+v", got, err, tc.want)
				}
			})
		})
	}
}

func TestRenewalStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		j := core.Job{Mission: core.Mission{Mode: core.Evaluation}, Matrix: &workset.Matrix{}, Task: core.Task{Pack: &workset.Entry{}}}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		positive := func() int { return 1 }
		if err := renewWhileRunning(ctx, j, positive, func(core.Job) error { t.Fatal("renewed a cancelled job"); return nil }); err != nil {
			t.Fatal(err)
		}
		for _, pages := range []func() int{positive, nil} {
			when := core.Lease / 3
			if pages != nil {
				when = 2 * time.Second
			}
			start := time.Now()
			err := renewWhileRunning(t.Context(), j, pages, func(core.Job) error { return observed.ErrRenewalTimeout })
			if !errors.Is(err, observed.ErrRenewalTimeout) || time.Since(start) != when {
				t.Fatal(err, time.Since(start))
			}
		}
	})
}
