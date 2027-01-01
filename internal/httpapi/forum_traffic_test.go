package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/eoisa/ensemble/internal/core"
)

// Use a blocked customer writer as the start barrier. The second customer's
// HTTP calls must finish before the first customer's transaction ends.
func TestForumTraffic(t *testing.T) {
	dsn := os.Getenv("ENSEMBLE_DATABASE_URL")
	if testing.Short() || dsn == "" || os.Getenv("ENSEMBLE_ADMIN_URL") == "" {
		t.Skip("requires isolated database")
	}
	sep := " "
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		sep = "?"
		if strings.Contains(dsn, "?") {
			sep = "&"
		}
	}
	t.Setenv("ENSEMBLE_DATABASE_URL", dsn+sep+"pool_max_conns=4")
	a := setup(t)
	peer := a
	peer.workspace.Scope.Tenant = os.Getenv("ENSEMBLE_TEST_NAMESPACE") + "juniper"
	other := peer.login(t, "alex", 200)
	const root = "/v1/workspaces/product/"
	th := expect(t, request(a.first, a.user, "POST", root+"threads", `{"title":"Local observations"}`), 200)
	// Use a completely independent connection for the writer we control.
	locker, err := core.Open(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer locker.Pool.Close()
	start := make(chan struct{})
	locked := make(chan struct{})
	unlock := sync.OnceFunc(func() { close(locked) })
	done := make(chan error, 1)
	go func() {
		done <- locker.Write(t.Context(), core.Principal{Scope: a.workspace.Scope, User: "alex"}, func(*core.Tx) error {
			close(start)
			<-locked
			return nil
		})
	}()
	defer unlock()
	select {
	case <-start:
	case err := <-done:
		t.Fatal("cannot hold test transaction", err)
	case <-time.After(5 * time.Second):
		t.Fatal("no writer")
	}
	const total = 64
	answers := make(chan *httptest.ResponseRecorder, total)
	var senders sync.WaitGroup
	defer func() { unlock(); senders.Wait() }()
	for i := range total {
		senders.Go(func() {
			switch i % 4 {
			case 0:
				answers <- request(a.first, a.user, "POST", "/v1/threads/"+th.ID+"/posts", fmt.Sprintf(`{"text":"Observation %d","intent":"finding"}`, i))
			case 1:
				answers <- request(a.first, a.user, "POST", root+"threads", fmt.Sprintf(`{"title":"Topic %d"}`, i))
			case 2:
				answers <- request(a.first, a.admin, "POST", root+"forum", `{"search":"observation"}`)
			case 3:
				answers <- request(a.first, a.user, "GET", root+"threads", "")
			}
		})
	}
	timer := time.NewTimer(4 * time.Second)
	defer timer.Stop()
	for i := range total - 1 {
		select {
		case r := <-answers:
			expect(t, r, 429)
			if r.Header().Get("Retry-After") != "1" || !strings.Contains(r.Body.String(), "forum_busy") {
				t.Fatal("missing overload guidance")
			}
		case <-timer.C:
			t.Fatalf("sent %d fast replies, board is holding %d/%d API connections", i, a.store.Pool.Stat().AcquiredConns(), a.store.Pool.Stat().MaxConns())
		}
	}
	if n := a.store.Pool.Stat().AcquiredConns(); n > 2 {
		t.Fatalf("board using %d connections", n)
	}
	foreign := expect(t, request(a.first, other, "POST", root+"threads", `{"title":"Another customer's board"}`), 200)
	expect(t, request(a.first, other, "POST", "/v1/threads/"+foreign.ID+"/posts", `{"intent":"finding","text":"Local to Juniper"}`), 200)
	page := request(a.first, other, "POST", root+"forum", `{}`)
	expect(t, page, 200)
	if strings.Contains(page.Body.String(), th.ID) || !strings.Contains(page.Body.String(), foreign.ID) {
		t.Fatal("forum crossed tenant boundaries")
	}
	mission := expect(t, request(a.first, other, "POST", root+"missions", `{"goal":"Make onboarding better."}`), 200)
	expect(t, request(a.first, other, "POST", "/v1/missions/"+mission.ID+"/commands", `{"action":"pause"}`), 200)
	expect(t, request(a.second, a.admin, "GET", "/v1/missions/"+mission.ID, ""), 404)
	unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	senders.Wait()
	expect(t, <-answers, 200)
	expect(t, request(a.first, a.user, "POST", "/v1/threads/"+th.ID+"/posts", `{"text":"Back to work","intent":"finding"}`), 200)
	expect(t, request(a.first, other, "POST", "/v1/threads/"+th.ID+"/posts", `{"text":"Wrong customer","intent":"finding"}`), 404)
	t.Logf("While one writer was held, %d of %d board calls were shed and a second customer created and paused a mission", total-1, total)
}

func TestForumAdmission(t *testing.T) {
	ctx := t.Context()
	g := newForumAdmission(8)
	ok := func() error { return nil }
	reject := errors.New("session invalid")
	missing := func() error { return reject }
	never := func() error { t.Fatal("forbidden transaction"); return nil }
	want := func(err, errorType error) {
		t.Helper()
		if !errors.Is(err, errorType) {
			t.Fatalf("expected %v, got %v", errorType, err)
		}
	}
	cancelled, stop := context.WithCancel(ctx)
	stop()
	want(g.do(cancelled, "one", never, never), context.Canceled)
	want(g.do(ctx, "one", missing, never), reject)
	want(g.do(ctx, "one", ok, func() error {
		// One tenant, two authenticated requests across its workspaces.
		return g.do(ctx, "one", ok, func() error {
			want(g.do(ctx, "one", missing, never), reject)
			want(g.do(ctx, "one", ok, never), errForumBusy)
			return g.do(ctx, "two", ok, func() error {
				return g.do(ctx, "three", ok, func() error {
					want(g.do(ctx, "four", never, never), errForumBusy)
					return reject
				})
			})
		})
	}), reject)
	want(g.do(ctx, "one", ok, ok), nil)
	if len(g.pending) != 0 || len(g.slots) != 0 || len(g.active) != 0 {
		t.Fatal("leaked slot or tenant")
	}
}

func TestInterventionTypes(t *testing.T) {
	for _, in := range []any{core.Control{Action: "pause"}, core.Control{Action: "stop"}, core.SafetyChange{Action: "freeze"}, core.SafetyChange{Action: "suspend"}} {
		if !intervention(in) {
			t.Errorf("missing priority for %#v", in)
		}
	}
	for _, in := range []any{core.Control{Action: "resume"}, core.Control{Action: "scale"}, core.SafetyChange{Action: "restore"}, core.SafetyChange{Action: "reopen"}, core.NewPost{Text: "stop"}, core.NewThread{Title: "freeze"}, core.NewMission{Goal: "pause"}} {
		if intervention(in) {
			t.Errorf("unexpected priority for %#v", in)
		}
	}
}

func TestForumRefreshOverlap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate := newForumAdmission(4)
		ok := func() error { return nil }
		done := make(chan error, 4)
		ready := make(chan struct{})
		go func() { done <- gate.do(t.Context(), "one", ok, func() error { <-ready; return nil }) }()
		synctest.Wait()
		launched := false
		go func() { done <- gate.do(t.Context(), "one", ok, func() error { launched = true; return nil }) }()
		synctest.Wait()
		if launched || len(gate.slots) != 1 || len(gate.pending) != 2 {
			t.Fatal("waiting refresh occupied the shared pool")
		}
		if err := gate.do(t.Context(), "two", ok, ok); err != nil {
			t.Fatal(err)
		}
		ctx, stop := context.WithCancel(t.Context())
		go func() {
			done <- gate.do(ctx, "one", ok, func() error { return errors.New("cancelled request admitted") })
		}()
		synctest.Wait()
		stop()
		if err := <-done; err != context.Canceled {
			t.Fatal(err)
		}
		close(ready)
		for range 2 {
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		}
		if !launched || len(gate.slots)+len(gate.active)+len(gate.pending) != 0 {
			t.Fatal("lost refresh or leaked permit")
		}
	})
}
