package execution

// An opt-in load test with a real loopback HTTP listener, bearer identity,
// normal API routes and an isolated PostgreSQL cluster. Its busy customer
// has 35,000 synthetic leases. No paid models or remote writes are involved.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/httpapi"
)

const (
	forumBurst  = 16
	forumPeriod = 250 * time.Millisecond
	forumRoot   = "/v1/workspaces/product/"
)

type discussionProbe struct {
	host, peerHost, owner, peer, thread string
	client                              *http.Client
	accepted                            map[string]string
	// The poster records only Burst. The peer driver owns Missions. Read the
	// summary after joining both. No request IDs or bearer keys are published.
	result struct {
		Burst    []forumCounts `json:"bursts"`
		Missions []int64       `json:"submitPauseNs"`
		Visible  int           `json:"visible"`
		Times    []int64       `json:"acceptedAtUs"`
	}
}

type forumCounts struct {
	Started  int64 `json:"lastStartNs"`
	Accepted int   `json:"accepted"`
	Busy     int   `json:"busy"`
	Limited  int   `json:"limited"`
	Delay    int64 `json:"fromDueNs"`
}

func forumWorkspace(space string) core.Workspace {
	return core.Workspace{ID: space, Name: "Staggered control", Budget: core.Micro, MaxWorkers: journeys, AllowLarge: true}
}

func startDiscussion(t *testing.T, p, q core.Principal, peerURL string) *discussionProbe {
	t.Helper()
	ctx := t.Context()
	serve := func(dsn string, workspaces ...config.Workspace) *httptest.Server {
		t.Helper()
		api, err := core.Open(ctx, dsn+" pool_max_conns=4")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(api.Pool.Close)
		srv := httptest.NewUnstartedServer(nil)
		t.Cleanup(srv.Close)
		cfg := &config.Config{Demo: true, Origin: "http://" + srv.Listener.Addr().String(), Workspaces: workspaces}
		handler, err := (&httpapi.Server{Store: api, Config: cfg}).Handler(ctx)
		if err != nil {
			t.Fatal(err)
		}
		srv.Config.Handler = handler
		srv.Start()
		return srv
	}
	b := &discussionProbe{owner: core.ID("k"), peer: core.ID("k"), accepted: map[string]string{}}
	workspace := func(pr core.Principal, key string) config.Workspace {
		return config.Workspace{Scope: pr.Scope, Policy: forumWorkspace(pr.Space), Accounts: []config.Account{{Member: core.Member{ID: pr.User, Name: "Owner", Role: "admin"}, KeyDigest: core.Digest([]byte(key))}}}
	}
	clients := []config.Workspace{workspace(p, b.owner), workspace(q, b.peer)}
	if peerURL != "" {
		b.peerHost = serve(peerURL, clients[1]).URL
		clients = clients[:1]
	}
	srv := serve(os.Getenv("ENSEMBLE_DATABASE_URL"), clients...)
	b.host = srv.URL
	b.client = srv.Client()
	b.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	b.client.Timeout = 20 * time.Second
	// Keep connections resident across bursts on each loopback endpoint.
	tr := b.client.Transport.(*http.Transport)
	tr.Proxy = nil
	tr.MaxIdleConnsPerHost = forumBurst + 4
	if b.peerHost == "" {
		b.peerHost = b.host
	} else {
		for host, key := range map[string]string{b.host: b.peer, b.peerHost: b.owner} {
			code, _, err := b.postAt(ctx, host, key, forumRoot+"forum", core.ForumQuery{})
			if err != nil || code != http.StatusUnauthorized {
				t.Fatal("wrong endpoint accepted a foreign bearer", code, err)
			}
		}
	}
	receipt, err := b.command(ctx, b.owner, forumRoot+"threads", core.NewThread{Title: "Journey load observations"})
	if err != nil {
		t.Fatal(err)
	}
	b.thread = receipt.ID
	return b
}

func (b *discussionProbe) post(ctx context.Context, key, path string, body any) (int, []byte, error) {
	host := b.host
	if key == b.peer {
		host = b.peerHost
	}
	return b.postAt(ctx, host, key, path, body)
}

func (b *discussionProbe) postAt(ctx context.Context, host, key, path string, body any) (int, []byte, error) {
	encoded, err := json.Marshal(body)
	if err != nil {
		return 0, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", host+path, bytes.NewReader(encoded))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Idempotency-Key", core.ID("request"))
	req.Header.Set("Content-Type", "application/json")
	r, err := b.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer r.Body.Close()
	data, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	return r.StatusCode, data, err
}

func (b *discussionProbe) command(ctx context.Context, key, path string, body any) (core.Receipt, error) {
	code, data, err := b.post(ctx, key, path, body)
	if err != nil {
		return core.Receipt{}, err
	}
	var r core.Receipt
	if code != 200 || json.Unmarshal(data, &r) != nil || !core.ValidID(r.ID) {
		return r, fmt.Errorf("unexpected response to %s: %d", path, code)
	}
	return r, nil
}

func (b *discussionProbe) pause(ctx context.Context, id string) error {
	r, err := b.command(ctx, b.peer, "/v1/missions/"+id+"/commands", core.Control{Action: "pause"})
	if err != nil {
		return err
	}
	if r.State != "paused" || r.ID != id {
		return errors.New("wrong pause receipt")
	}
	return nil
}

// One fresh submission and pause in each timed condition. The other
// probes resume the same peer mission and also require a live lease.
func (b *discussionProbe) submit(ctx context.Context) error {
	start := time.Now()
	m, err := b.command(ctx, b.peer, forumRoot+"missions", struct {
		Goal string `json:"goal"`
	}{"Make onboarding better."})
	if err != nil {
		return err
	}
	if err = b.pause(ctx, m.ID); err != nil {
		return err
	}
	b.result.Missions = append(b.result.Missions, time.Since(start).Nanoseconds())
	return nil
}

func (b *discussionProbe) flood(ctx context.Context, start time.Time, bursts int) error {
	type reply struct {
		status           int
		msg, code, id    string
		err              error
		started, elapsed int64
	}
	// Schedule independently of previous response times. A stalled request
	// must not lower the offered rate or create an unbounded load generator.
	replies := make([][forumBurst]reply, bursts)
	running := make(chan struct{}, 8*forumBurst)
	var wait sync.WaitGroup
	defer wait.Wait()
	for n := range replies {
		due := start.Add(time.Duration(n) * forumPeriod)
		time.Sleep(time.Until(due))
		if err := ctx.Err(); err != nil {
			return err
		}
		begin := make(chan struct{})
		for i := range replies[n] {
			select {
			case running <- struct{}{}:
			default:
				close(begin)
				return errors.New("forum generator exceeded 128 concurrent HTTP requests")
			}
			wait.Go(func() {
				defer func() { <-running }()
				<-begin
				msg := fmt.Sprintf("Journey observation %04d · %02d", n, i)
				started := time.Since(due)
				code, body, err := b.post(ctx, b.owner, "/v1/threads/"+b.thread+"/posts", core.NewPost{Text: msg, Intent: "finding"})
				var r struct{ ID, Code string }
				if err == nil {
					err = json.Unmarshal(body, &r)
				}
				replies[n][i] = reply{code, msg, r.Code, r.ID, err, started.Nanoseconds(), time.Since(due).Nanoseconds()}
			})
		}
		close(begin)
	}
	wait.Wait()
	for _, batch := range replies {
		var totals forumCounts
		for _, r := range batch {
			totals.Started = max(totals.Started, r.started)
			totals.Delay = max(totals.Delay, r.elapsed)
			if r.err != nil {
				return r.err
			}
			switch {
			case r.status == 200 && core.ValidID(r.id) && b.accepted[r.id] == "":
				b.accepted[r.id] = r.msg
				totals.Accepted++
			case r.status == 429 && r.code == "forum_busy" && r.id == "":
				totals.Busy++
			case r.status == 429 && r.code == "" && r.id == "":
				totals.Limited++
			default:
				return fmt.Errorf("unexpected forum response: %d", r.status)
			}
		}
		b.result.Burst = append(b.result.Burst, totals)
	}
	return nil
}

func (b *discussionProbe) verify(ctx context.Context) error {
	// Confirm exactly the successful posts, including older pages. A count
	// alone could hide a lost reply and a duplicate.
	seen := map[string]bool{}
	q := core.ForumQuery{Thread: b.thread}
	for {
		code, data, err := b.post(ctx, b.owner, forumRoot+"forum", q)
		if err != nil {
			return err
		}
		var page core.ForumPage
		if code != 200 || json.Unmarshal(data, &page) != nil || page.Discussion == nil || page.Discussion.Thread.ID != b.thread {
			return errors.New("owner cannot inspect forum")
		}
		for _, x := range page.Discussion.Posts {
			if seen[x.ID] || x.Thread != b.thread || x.Text == "" || b.accepted[x.ID] != x.Text {
				return errors.New("lost, duplicated or changed finding")
			}
			seen[x.ID] = true
			b.result.Times = append(b.result.Times, x.Created.UnixMicro())
		}
		if page.Older == "" {
			break
		}
		if len(page.Discussion.Posts) == 0 {
			return errors.New("empty forum page")
		}
		q.Before = page.Older
	}
	if len(seen) == 0 || len(seen) != len(b.accepted) {
		return errors.New("unmatched receipts")
	}
	b.result.Visible = len(seen)
	slices.Sort(b.result.Times)
	for i, ts := range b.result.Times {
		if ts <= 0 || (i >= 30 && ts-b.result.Times[i-30] < time.Minute.Microseconds()) {
			return errors.New("rolling posting limit exceeded")
		}
	}
	code, data, err := b.post(ctx, b.peer, forumRoot+"forum", core.ForumQuery{Thread: b.thread})
	if err != nil {
		return err
	}
	var page core.ForumPage
	if code != 200 || json.Unmarshal(data, &page) != nil || page.Discussion != nil || len(page.Topics) != 0 || bytes.Contains(data, []byte(b.thread)) {
		return errors.New("forum visible to the other customer")
	}
	code, _, err = b.post(ctx, b.peer, "/v1/threads/"+b.thread+"/posts", core.NewPost{Text: "Wrong customer", Intent: "finding"})
	if err != nil || code != 404 {
		return errors.New("wrong cross-tenant response")
	}
	return nil
}

func TestDiscussionTraffic(t *testing.T) {
	if testing.Short() || os.Getenv("ENSEMBLE_ADMIN_URL") == "" || os.Getenv("ENSEMBLE_DATABASE_URL") == "" {
		t.Skip("requires isolated database")
	}
	ctx := t.Context()
	if err := core.Migrate(ctx, os.Getenv("ENSEMBLE_ADMIN_URL")); err != nil {
		t.Fatal(err)
	}
	s, err := core.Open(ctx, os.Getenv("ENSEMBLE_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Pool.Close()
	create := func() core.Principal {
		p := core.Principal{Scope: core.Scope{Tenant: core.ID("cases"), Space: "product"}, User: "owner"}
		if err := s.Provision(ctx, p.Scope, forumWorkspace(p.Space), []core.Member{{ID: p.User, Name: "Owner", Role: "admin"}}); err != nil {
			t.Fatal(err)
		}
		return p
	}
	for _, dsn := range []string{"", os.Getenv("ENSEMBLE_DATABASE_URL")} {
		b := startDiscussion(t, create(), create(), dsn)
		send := make(chan error, 1)
		go func() { send <- b.flood(ctx, time.Now(), 4) }()
		err = b.submit(ctx)
		if err2 := <-send; err2 != nil {
			t.Fatal(err2)
		}
		if err != nil {
			t.Fatal(err)
		}
		if err = b.verify(ctx); err != nil {
			t.Fatal(err)
		}
		t.Logf("4 bursts, separate endpoints=%t, %d receipts checked and a peer mission paused", dsn != "", b.result.Visible)
	}
}

type admissionEvidence struct {
	Calls   int   `json:"calls"`
	Slowest int64 `json:"slowestNs"`
	Drain   int64 `json:"drainNs"`
}

type admissionPulses struct {
	ctx      context.Context
	cancel   context.CancelCauseFunc
	stop     chan struct{}
	wg       sync.WaitGroup
	mu       sync.Mutex
	evidence admissionEvidence
}

func beginPulses(ctx context.Context) *admissionPulses {
	child, cancel := context.WithCancelCause(ctx)
	return &admissionPulses{ctx: child, cancel: cancel, stop: make(chan struct{})}
}

// Real workers renew after they enter service. Avoid giving an early
// arrival a longer lease while the other processes are still acquiring
// work. These calls are accounted separately from the timed cohort.
func (a *admissionPulses) join(e *Engine, jobs []core.Job) {
	first := time.Now().Add(staggerPeriod)
	for _, job := range jobs {
		a.wg.Go(func() {
			for due := first; ; due = due.Add(staggerPeriod) {
				timer := time.NewTimer(time.Until(due))
				select {
				case <-a.ctx.Done():
					timer.Stop()
					return
				case <-a.stop:
					timer.Stop()
					return
				case <-timer.C:
				}
				call, cancel := context.WithDeadline(a.ctx, due.Add(staggerPeriod))
				err := e.persist(call, job, nil, nil)
				cancel()
				lag := time.Since(due)
				if err != nil || lag >= staggerPeriod {
					a.cancel(fmt.Errorf("admission heartbeat after %s: %v", lag, err))
					return
				}
				a.mu.Lock()
				a.evidence.Calls++
				a.evidence.Slowest = max(a.evidence.Slowest, lag.Nanoseconds())
				a.mu.Unlock()
			}
		})
	}
}

func (a *admissionPulses) end() (admissionEvidence, error) {
	at := time.Now()
	close(a.stop)
	a.wg.Wait()
	defer a.cancel(nil)
	a.evidence.Drain = time.Since(at).Nanoseconds()
	return a.evidence, context.Cause(a.ctx)
}
