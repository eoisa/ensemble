package providers

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/execution"
)

// Dispatch through the real request and body-sealing path to a private
// loopback server. Lose the response after the server read the request.
// The worker has no broker or in-memory wake link to the control process.
func TestPauseInterruptsHTTP(t *testing.T)      { pauseHTTP(t, false, false) }
func TestPauseCancelsBeforeCommit(t *testing.T) { pauseHTTP(t, true, false) }
func TestPauseRollbackAfterCancel(t *testing.T) { pauseHTTP(t, true, true) }
func pauseHTTP(t *testing.T, beforeCommit, rollback bool) {
	if testing.Short() || os.Getenv("ENSEMBLE_DATABASE_URL") == "" {
		t.Skip("use make test")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	open := func() *core.Store {
		s, err := core.Open(ctx, os.Getenv("ENSEMBLE_DATABASE_URL"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Pool.Close)
		return s
	}
	controller, worker := open(), open()
	cfg := configs(t)
	w := cfg.Workspaces[0]
	p := core.Principal{Scope: w.Scope, User: "owner"}
	if err := controller.Provision(ctx, p.Scope, core.Workspace{ID: "home", Name: "Acme", Budget: 5_000_000, MaxWorkers: 32}, []core.Member{{ID: p.User, Name: "Owner", Role: "admin"}}); err != nil {
		t.Fatal(err)
	}
	var id string
	if err := controller.Write(ctx, p, func(tx *core.Tx) error {
		r, err := tx.Create(core.NewMission{Goal: "Keep invitation context through sign-in", Mode: core.Connected, Binding: w.Binding(), Budget: 1_000_000})
		id = r.ID
		return err
	}); err != nil {
		t.Fatal(err)
	}
	arrived, lost := make(chan struct{}, 1), make(chan struct{}, 1)
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if calls.Add(1) != 1 || r.Method != http.MethodPost || r.URL.Path != "/v1/responses" {
			t.Error("unexpected request")
			return
		}
		if n, err := io.Copy(io.Discard, r.Body); err != nil || n < 1 {
			t.Error("empty request")
			return
		}
		arrived <- struct{}{}
		select {
		case <-r.Context().Done():
			lost <- struct{}{}
		case <-ctx.Done():
		}
	}))
	t.Cleanup(server.Close)
	endpoint, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	tr := server.Client().Transport.(*http.Transport).Clone()
	tr.Proxy = nil
	defer tr.CloseIdleConnections()
	g := &Gateway{Config: cfg, Transport: roundtrip(func(req *http.Request) (*http.Response, error) {
		local := req.Clone(req.Context())
		local.URL.Scheme = endpoint.Scheme
		local.URL.Host = endpoint.Host
		local.Host = endpoint.Host
		return tr.RoundTrip(local)
	})}
	e := execution.Engine{Store: worker, Pricing: g.Price, Dispatch: g.Dispatch}
	done := make(chan error, 1)
	go func() { done <- e.Step(ctx, p.Scope) }()
	select {
	case <-arrived:
	case err = <-done:
		t.Fatal("worker returned before request", err)
	case <-ctx.Done():
		t.Fatal("no request")
	}
	cancelled := errors.New("simulate aborted command")
	err = controller.Write(ctx, p, func(tx *core.Tx) error {
		start := time.Now()
		_, err := tx.CommandMission(id, core.Control{Action: "pause"})
		if err == nil && beforeCommit {
			select {
			case <-lost:
				t.Log("pause command to HTTP disconnect, before COMMIT", time.Since(start))
			case <-time.After(4 * time.Second):
				return errors.New("transport still active with stop pending")
			}
			select {
			case <-done:
				return errors.New("worker returned without committed billing decision")
			default:
			}
			if rollback {
				return cancelled
			}
		}
		return err
	})
	if rollback && !errors.Is(err, cancelled) || !rollback && err != nil {
		t.Fatalf("unexpected result on abort=%v: %v", rollback, err)
	}
	if !beforeCommit {
		paused := time.Now()
		select {
		case <-lost:
		case <-time.After(4 * time.Second):
			t.Fatal("transport continued after pause")
		}
		t.Log("pause commit to observed HTTP disconnect", time.Since(paused))
	}
	select {
	case err = <-done:
		if err != nil && !errors.Is(err, core.ErrStale) {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("missing settlement")
	}
	if err = controller.View(ctx, p, func(tx *core.Tx) error {
		d, err := tx.Detail(id)
		if err != nil {
			return err
		}
		if calls.Load() != 1 || d.Mission.State != "paused" || d.Mission.Spent != 0 || len(d.Artifacts) != 0 || d.Counts.Leased != 0 ||
			len(d.Expenses) != 1 || d.Expenses[0].State != "unknown" || d.Mission.Held <= 0 || d.Mission.Held != d.Expenses[0].Reserved {
			return errors.New("lost provider acknowledgment was retried or released")
		}
		r, err := tx.Recall(id, 0, "")
		if err != nil {
			return err
		}
		if r.Returned != 1 || r.Assigned != 1 || r.UnknownBills != 1 || r.AtRisk != d.Mission.Held || r.LastReturn == nil || r.LastResolution != nil {
			return errors.New("HTTP cancellation and unsettled bill were conflated")
		}
		if rollback {
			if r.Actor != "ensemble-system" || r.Generation != 2 || d.Mission.Result != "Provider receipt missing or above reserved maximum" {
				return errors.New("rolled back human decision confused with the billing hold")
			}
		} else if r.Actor != p.User {
			return errors.New("human stop missing")
		}
		t.Log("transaction start to fence", r.FencedAt.Sub(r.StartedAt), "to local acknowledgment", r.LastReturn.Sub(r.StartedAt), "pending", r.UnknownBills)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
