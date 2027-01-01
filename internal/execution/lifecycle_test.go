package execution

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/project"
)

// Unlike the bulk admission drill, every assignment here must actually
// finish. No sleeps are inserted into the local policy and no lease count is
// used as a measurement of active workers.
func TestLifecycle(t *testing.T) {
	if testing.Short() || os.Getenv("ENSEMBLE_LIFECYCLE_TEST") != "yes" {
		t.Skip("use make lifecycle")
	}
	if err := core.Migrate(t.Context(), os.Getenv("ENSEMBLE_ADMIN_URL")); err != nil {
		t.Fatal(err)
	}
	for _, slots := range []int{16, 100} {
		t.Run(fmt.Sprint(slots, " slots"), func(t *testing.T) { exerciseLifecycle(t, slots) })
	}
}

func exerciseLifecycle(t *testing.T, slots int) {
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Second)
	defer cancel()
	store, err := core.Open(ctx, os.Getenv("ENSEMBLE_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Pool.Close()
	principal := func() core.Principal {
		p := core.Principal{Scope: core.Scope{Tenant: core.ID("life"), Space: "data"}, User: "owner"}
		if err := store.Provision(ctx, p.Scope, core.Workspace{ID: p.Space, Name: "Lifecycle lab", MaxWorkers: 100, Budget: 100 * core.Micro},
			[]core.Member{{ID: p.User, Name: "Owner", Role: "admin"}}); err != nil {
			t.Fatal(err)
		}
		return p
	}
	p, q := principal(), principal()
	write := func(owner core.Principal, f func(*core.Tx) error) {
		if err := store.Write(ctx, owner, f); err != nil {
			t.Fatal(err)
		}
	}
	snap := project.Snapshot{Name: "500 unique text documents", Base: "manifest-1", Files: map[string]string{}}
	for i := range 500 {
		path := fmt.Sprintf("documents/%03d.md", i)
		var b strings.Builder
		for row := range 5 + i%13 {
			fmt.Fprintf(&b, "%03d/%02d  document %d · observation %d\n", i, row, i, (i+1)*(row+3))
		}
		snap.Files[path] = b.String()
	}
	var id, small, control string
	write(p, func(tx *core.Tx) error {
		src, err := tx.Import(snap)
		if err != nil {
			return err
		}
		r, err := tx.Create(core.NewMission{Goal: "Inventory the source files.", Snapshot: src.ID})
		id = r.ID
		return err
	})
	if slots > 16 {
		var decision core.Decision
		write(p, func(tx *core.Tx) error {
			r, err := tx.CommandMission(id, core.Control{Action: "scale", Revision: 1, Generation: 1, Proposed: int64(slots), Text: "Check all 500 files in the manifest."})
			if err != nil {
				return err
			}
			d, err := tx.Detail(id)
			if err != nil {
				return err
			}
			if len(d.Decisions) != 1 || d.Decisions[0].ID != r.ID {
				return errors.New("missing scale decision")
			}
			decision = d.Decisions[0]
			return nil
		})
		write(p, func(tx *core.Tx) error {
			_, err := tx.Respond(decision.ID, core.Response{Accept: true, Digest: decision.Digest})
			return err
		})
	}
	write(q, func(tx *core.Tx) error {
		r, err := tx.Create(core.NewMission{Goal: "Make onboarding better."})
		if err != nil {
			return err
		}
		control = r.ID
		_, err = tx.CommandMission(control, core.Control{Action: "pause"})
		return err
	})
	measure := func() (time.Duration, error) {
		start := time.Now()
		err := store.View(ctx, q, func(tx *core.Tx) error {
			m, err := tx.Mission(control)
			if err != nil || m.State != "paused" || tx.Head() == 0 {
				return errors.New("control read invalid")
			}
			return nil
		})
		return time.Since(start), err
	}
	const samples = 1000
	baseline := make([]time.Duration, samples)
	for i := range baseline {
		baseline[i], err = measure()
		if err != nil {
			t.Fatal(err)
		}
	}
	slices.Sort(baseline)
	engine := Engine{Store: store, Signal: make(chan struct{}, 1), Hints: make(chan core.Scope, 16), Slots: slots + 4, Scopes: []core.Scope{p.Scope, q.Scope}}
	store.Wake = engine.Hint
	start := time.Now()
	execCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); engine.Run(execCtx) }()
	defer func() { stop(); <-done }()
	var concurrent []time.Duration
	var smallStart time.Time
	var smallDone, largeDone time.Duration
	seen := map[string]bool{}
	read := func(owner core.Principal, id string) core.Detail {
		var d core.Detail
		if err := store.View(ctx, owner, func(tx *core.Tx) error { var err error; d, err = tx.Detail(id); return err }); err != nil {
			t.Fatal(err)
		}
		if d.Mission.State != "running" && d.Mission.State != "publishing" && d.Mission.State != "delivered" {
			t.Fatal(d.Mission.State, d.Mission.Result)
		}
		return d
	}
	peak := 0
	var d core.Detail
	for largeDone == 0 || smallDone == 0 {
		if ctx.Err() != nil {
			t.Fatal(ctx.Err())
		}
		if largeDone == 0 {
			d = read(p, id)
			peak = max(peak, d.Counts.Leased)
			if d.Counts.Leased > slots || d.Mission.Slots != slots {
				t.Fatal("exceeded approved slots")
			}
			if d.Mission.State == "delivered" {
				largeDone = time.Since(start)
			}
			if small == "" && d.Counts.Total >= 26 {
				smallStart = time.Now()
				write(q, func(tx *core.Tx) error {
					r, err := tx.Create(core.NewMission{Goal: "Make onboarding better."})
					small = r.ID
					return err
				})
			}
		}
		if small != "" && smallDone == 0 {
			second := read(q, small)
			if second.Mission.State == "delivered" {
				smallDone = time.Since(smallStart)
				if second.Counts.Accepted != 8 || len(second.Effects) != 4 || second.Mission.Candidate == "" {
					t.Fatal("incomplete second customer workflow")
				}
			}
		}
		if largeDone == 0 && len(concurrent) < samples {
			for range min(32, samples-len(concurrent)) {
				latency, err := measure()
				if err != nil {
					t.Fatal(err)
				}
				concurrent = append(concurrent, latency)
			}
		} else {
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-time.After(5 * time.Millisecond):
			}
		}
	}
	stop()
	<-done
	if len(concurrent) == 0 {
		t.Fatal("no secondary observations")
	}
	slices.Sort(concurrent)
	median, p95 := concurrent[len(concurrent)/2], concurrent[len(concurrent)*95/100]
	if d.Counts.Total != 521 || d.Counts.Leased != 0 || d.Counts.Ready != 0 || d.Counts.Accepted != 521 || len(d.Effects) != 0 || d.Mission.Spent != 0 || d.Mission.Held != 0 || !strings.Contains(d.Mission.Result, snap.Hash()) {
		t.Fatal("incomplete workflow", d.Counts, d.Mission)
	}
	// Recount independent per-file evidence and settled attempts beyond the
	// bounded detail page. No retry, duplicate or unaccounted work is accepted.
	expenses := 0
	err = store.View(ctx, p, func(tx *core.Tx) error {
		after := ""
		for {
			page, err := tx.Evidence(d.Mission, after)
			if err != nil {
				return err
			}
			for _, a := range page.Items {
				if a.Kind != "finding" {
					continue
				}
				path, rest, _ := strings.Cut(a.Body, "\n")
				body, ok := snap.Files[path]
				if !ok {
					continue
				}
				want := fmt.Sprintf("%d bytes · %d lines\nSHA-256 · %x", len(body), strings.Count(body, "\n"), sha256.Sum256([]byte(body)))
				if rest != want || seen[path] {
					return fmt.Errorf("incorrect or repeated report for %s", path)
				}
				seen[path] = true
			}
			after = page.Next
			if after == "" {
				break
			}
		}
		for {
			page, err := tx.Expenses(d.Mission, after)
			if err != nil {
				return err
			}
			for _, c := range page.Items {
				if c.State != "settled" || c.Charged != 0 {
					return errors.New("unsettled attempt")
				}
				expenses++
			}
			after = page.Next
			if after == "" {
				break
			}
		}
		return nil
	})
	if err != nil || len(seen) != 500 || expenses != 542 {
		t.Fatal("wrong evidence", err, len(seen), expenses)
	}
	t.Logf("%d unique files · %d assignments · %d turns · elapsed %v · %.1f turns/s · peak sampled leases %d/%d", len(seen), d.Counts.Total, expenses, largeDone, float64(expenses)/largeDone.Seconds(), peak, slots)
	t.Logf("Second tenant delivered in %v · reads n=%d p50=%v p95=%v · isolated p95=%v · ratio %.2f", smallDone, len(concurrent), median, p95, baseline[950], float64(p95)/float64(baseline[950]))
}
