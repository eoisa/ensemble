package publication

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
)

type pilotReply struct {
	response *http.Response
	err      error
}
type pilotCall struct {
	role    string
	request *http.Request
	reply   chan pilotReply
}
type pilotNetwork struct {
	t         *testing.T
	calls     chan pilotCall
	closed    chan struct{}
	processes []*trialProcess
}
type trialProcess struct {
	role   string
	cmd    *exec.Cmd
	result chan error
	logs   bytes.Buffer
}

func (n *pilotNetwork) endpoint(role string) *httptest.Server {
	return httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || !strings.HasPrefix(r.RemoteAddr, "127.0.0.1:") {
			n.t.Error("expected TLS from a local rehearsal process")
			http.Error(w, "invalid transport", 400)
			return
		}
		r.URL.Scheme, r.URL.Host = "https", r.Host
		call := pilotCall{role, r, make(chan pilotReply, 1)}
		select {
		case n.calls <- call:
		case <-n.closed:
			return
		case <-r.Context().Done():
			return
		}
		select {
		case v := <-call.reply:
			if v.err != nil {
				// Reproduce the dropped reply in the publication double. The
				// service must reconcile the previous write before attempting more.
				panic(http.ErrAbortHandler)
			}
			res := v.response
			defer res.Body.Close()
			for k, list := range res.Header {
				for _, s := range list {
					w.Header().Add(k, s)
				}
			}
			w.WriteHeader(res.StatusCode)
			if _, err := io.Copy(w, res.Body); err != nil {
				n.t.Error("could not write fixture reply")
			}
		case <-n.closed:
		}
	}))
}

func (n *pilotNetwork) start(ctx context.Context, cfg *config.Config, role, file string, refuse bool) {
	t := n.t
	t.Helper()
	bin := os.Getenv("ENSEMBLE_TEST_CHILD_BINARY")
	if !filepath.IsAbs(bin) || len(cfg.Workspaces) != 1 || cfg.Workspaces[0].ProcessLogins == nil {
		t.Fatal("expected a disposable split-process trial")
	}
	server := n.endpoint(role)
	t.Cleanup(server.Close)
	w := cfg.Workspaces[0]
	login := w.ProcessLogins.Tasks
	cred := []string{"ENSEMBLE_PILOT_OPENAI", "ENSEMBLE_PILOT_ANTHROPIC"}
	if role == "publisher" {
		login = w.ProcessLogins.Publisher
		cred = []string{w.GitHub.Key}
	}
	wire, err := json.Marshal(struct {
		Endpoint    string
		Certificate []byte
		Role        string
		Refuse      bool
	}{
		server.Listener.Addr().String(), server.Certificate().Raw, role, refuse,
	})
	if err != nil {
		t.Fatal(err)
	}
	dsn := os.Getenv("ENSEMBLE_DATABASE_URL")
	if !strings.Contains(dsn, "user=ensemble_runtime") || !strings.Contains(dsn, "dbname=ensemble_drill_") {
		t.Fatal("use a disposable exercise database")
	}
	dsn = strings.Replace(dsn, "user=ensemble_runtime", "user="+login, 1)
	child := exec.CommandContext(ctx, bin, "-test.run=^TestPilotChildProcess$", "-test.v", "-test.timeout=3m")
	proc := &trialProcess{role: role, cmd: child, result: make(chan error, 1)}
	child.Stdout = &proc.logs
	child.Stderr = &proc.logs
	child.Stdin = bytes.NewReader(wire)
	child.Env = []string{"ENSEMBLE_CONFIG=" + file, "ENSEMBLE_DATABASE_URL=" + dsn, "ENSEMBLE_POOL_LOGIN=" + login,
		"ENSEMBLE_TEST_PILOT_CHILD=yes", "ENSEMBLE_WORKERS=4", "GOMAXPROCS=2"}
	for _, name := range cred {
		val := os.Getenv(name)
		if val == "" {
			t.Fatal("missing disposable credential")
		}
		child.Env = append(child.Env, name+"="+val)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	n.processes = append(n.processes, proc)
	go func() { proc.result <- child.Wait(); close(proc.result) }()
}

func (n *pilotNetwork) stop() {
	close(n.closed)
	for _, p := range n.processes {
		_ = p.cmd.Process.Signal(syscall.SIGTERM)
	}
	for _, p := range n.processes {
		select {
		case err := <-p.result:
			if err != nil || !strings.Contains(p.logs.String(), "--- PASS: TestPilotChildProcess") {
				n.t.Errorf("%s process failed during shutdown: %v", p.role, err)
			}
		case <-time.After(12 * time.Second):
			_ = p.cmd.Process.Kill()
			<-p.result
			n.t.Errorf("%s did not exit after cancellation", p.role)
		}
	}
}

func runPilotProcesses(t *testing.T, cfg *config.Config, store *core.Store, p core.Principal, peers *modelPeers, remote *fake) core.Detail {
	t.Helper()
	n := pilotNetwork{t: t, calls: make(chan pilotCall), closed: make(chan struct{})}
	crash := os.Getenv("ENSEMBLE_TEST_CRASH_ISSUE") == "yes"
	timeout := 2 * time.Minute
	parallel := "coordinator"
	if peers.local != nil {
		// The lead chooses file assignment. Hold one builder reply until
		// the second authorized builder has also requested the model.
		parallel = "builder"
		timeout = 210 * time.Second
	}
	if crash {
		if os.Getenv("ENSEMBLE_OWNER_CASE") != "passed" {
			t.Fatal("crash trial requires owner acceptance")
		}
		timeout = 3 * time.Minute
	}
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	defer n.stop()
	path := filepath.Join(t.TempDir(), "trial.json")
	raw, err := json.Marshal(cfg)
	if err != nil || os.WriteFile(path, raw, 0600) != nil {
		t.Fatal("write rehearsal policy")
	}
	// Start the task service alone. It must reach the publishing handoff
	// without any publication process or GitHub credential.
	start := time.Now()
	n.start(ctx, cfg, "tasks", path, false)
	var sampled time.Time
	read := func() core.Detail {
		var d core.Detail
		if err := store.View(ctx, p, func(tx *core.Tx) error {
			var err error
			sampled = tx.Now
			d, err = tx.Detail(remote.mission)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return d
	}
	var second bool
	var held *pilotCall
	var first pilotReply
	var limit <-chan time.Time
	var overlap bool
	published, dropped := 0, 0
	var interrupted core.Effect
	var recovered bool
	var beforeRestart int
	tick := time.NewTicker(60 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			t.Fatal("deadline waiting for trial processes")
		case <-limit:
			t.Fatalf("%s requests failed to overlap", parallel)
		case c := <-n.calls:
			if c.role == "tasks" {
				if peers.requests == 0 {
					t.Logf("Task service reached the first model request in %v", time.Since(start))
				}
				before := peers.turns[parallel]
				res, err := peers.RoundTrip(c.request)
				if err != nil {
					t.Fatal("unexpected test provider failure")
				}
				result := pilotReply{res, err}
				// Withhold the first worker's reply until the second request
				// has arrived and both reservations have been verified independently.
				if !overlap && peers.turns[parallel] > before {
					if held == nil {
						held = &c
						first = result
						limit = time.After(10 * time.Second)
						continue
					}
					if c.request.Context().Err() != nil || held.request.Context().Err() != nil {
						t.Fatal("first request was canceled")
					}
					if lostModelReplies() {
						return n.lossBeforeReply(ctx, cfg, path, read, peers, remote, first, result)
					}
					overlap = true
					held.reply <- first
					held = nil
					limit = nil
				}
				c.reply <- result
				continue
			}
			if c.role != "publisher" || !second {
				t.Fatal("unexpected release traffic")
			}
			d := read()
			if d.Mission.State != "publishing" || len(d.Effects) != 4 || d.Effects[0].Holdout == nil || !d.Effects[0].Holdout.Passed ||
				peers.selected == "" || d.Mission.Candidate != peers.selected || d.Mission.Held != 0 {
				t.Fatal("publication attempted without an approved candidate")
			}
			if interrupted.ID != "" {
				retry := d.Effects[3]
				if retry.ID != interrupted.ID || retry.State != "dispatching" || retry.Attempt == interrupted.Attempt ||
					retry.Attempt == "" || sampled.Before(interrupted.Until) || retry.Artifact != interrupted.Artifact || retry.Verdict != interrupted.Verdict {
					t.Fatal("restart did not wait for a fresh dispatch of the same approved issue update")
				}
				if !recovered {
					t.Logf("Fresh publisher returned for read-back %v after the first dispatch expired", sampled.Sub(interrupted.Until))
					recovered = true
				}
				if c.request.Method != http.MethodGet && c.request.URL.Path != "/app/installations/12/access_tokens" && c.request.URL.Path != "/installation/token" {
					t.Fatal("restart attempted another repository write")
				}
			}
			published++
			res, err := remote.RoundTrip(c.request)
			if err != nil {
				if err.Error() != "connection lost after commit" {
					t.Fatal("unexpected test publication failure")
				}
				dropped++
				if crash {
					if interrupted.ID != "" || c.request.Method != http.MethodPost || !strings.HasSuffix(c.request.URL.Path, "/issues/7/comments") || remote.comment == "" {
						t.Fatal("expected one persisted issue comment")
					}
					interrupted = d.Effects[3]
					beforeRestart = remote.posts
					if interrupted.State != "dispatching" || interrupted.Target != "4-issue" || interrupted.Attempt == "" || interrupted.Until.Sub(sampled) < 75*time.Second {
						t.Fatal("no current issue dispatch to interrupt")
					}
					n.replaceUnacknowledged(ctx, cfg, path, interrupted, read)
					tick.Reset(250 * time.Millisecond)
				}
			}
			c.reply <- pilotReply{res, err}
		case <-tick.C:
			for _, proc := range n.processes {
				select {
				case err := <-proc.result:
					t.Fatalf("unexpected %s exit (%v): %s", proc.role, err, safeProcessResult(proc))
				default:
				}
			}
			d := read()
			switch d.Mission.State {
			case "running":
			case "publishing":
				if !second {
					if !overlap || d.Mission.Candidate == "" || len(d.Effects) != 4 || remote.calls != 0 || d.Effects[0].Holdout != nil {
						t.Fatal("unsafe publication handoff")
					}
					switch os.Getenv("ENSEMBLE_OWNER_CASE") {
					case "changed":
						n.rejectPublisher(ctx, cfg, path, d, read)
						t.Logf("Task and publisher subprocesses · 2 simultaneous %s requests · %d model requests · changed mount refused at startup, four effects left pending", parallel, peers.requests)
						return read()
					case "passed":
						n.recoverPublisher(ctx, cfg, path, d, read)
					}
					t.Logf("Starting publisher after %v", time.Since(start))
					n.start(ctx, cfg, "publisher", path, false)
					second = true
				}
			default:
				if crash && (!recovered || d.Mission.State != "delivered" || remote.posts != beforeRestart || len(d.Effects) != 4 || d.Effects[3].State != "confirmed" || d.Effects[3].ID != interrupted.ID) {
					t.Fatal("missing read-only recovery of the original issue comment")
				}
				if !second || !overlap || remote.calls != published || (d.Mission.State == "delivered" && dropped != 1) ||
					(d.Mission.State == "partial" && (dropped != 0 || published != 0)) {
					t.Logf("Trial service received %d model calls across %v", peers.requests, peers.turns)
					t.Fatalf("unexpected process state %s · handoff %t · overlap %t · publication requests %d · lost replies %d", d.Mission.State, second, overlap, published, dropped)
				}
				t.Logf("Task and publisher subprocesses · 2 simultaneous %s requests · %d model requests · %d publication requests · %d dropped replies", parallel, peers.requests, published, dropped)
				return d
			}
		}
	}
}

// Report only known stage labels. A worker's raw diagnostics can contain
// database paths or credentials and do not belong in CI output.
func safeProcessResult(p *trialProcess) string {
	log := p.logs.String()
	switch {
	case strings.Contains(log, "withheld on changed owner examples"):
		return "rejected changed owner examples"
	case strings.Contains(log, "starting pilot "+p.role):
		return "entered worker command"
	default:
		return "no worker startup marker"
	}
}

// A deployment with the wrong owner examples must stop before touching a
// queued effect. Repair only the disposable mount, with the original bytes,
// and require the next publisher to resume the same four effects.
func (n *pilotNetwork) recoverPublisher(ctx context.Context, cfg *config.Config, file string, before core.Detail, read func() core.Detail) {
	t := n.t
	t.Helper()
	pin := cfg.Workspaces[0].Sandbox.Function.Holdout
	original, err := os.ReadFile(pin.File)
	if err != nil || core.Digest(original) != pin.SHA256 {
		t.Fatal("missing approved owner examples")
	}
	if err := os.WriteFile(pin.File, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	n.rejectPublisher(ctx, cfg, file, before, read)
	if err := os.WriteFile(pin.File, original, 0600); err != nil {
		t.Fatal(err)
	}
	t.Log("A publisher refused changed owner checks before contacting GitHub. All four effects remained unchanged. Restored the approved bytes for a fresh publisher.")
}

func (n *pilotNetwork) rejectPublisher(ctx context.Context, cfg *config.Config, file string, before core.Detail, read func() core.Detail) {
	t := n.t
	t.Helper()
	n.start(ctx, cfg, "publisher", file, true)
	bad := n.processes[len(n.processes)-1]
	select {
	case <-n.calls:
		t.Fatal("request during invalid publisher startup")
	case <-time.After(14 * time.Second):
		t.Fatal("publisher did not reject the changed mount promptly")
	case err := <-bad.result:
		if err != nil || !strings.Contains(bad.logs.String(), "withheld on changed owner examples") {
			t.Fatalf("expected owner checker failure: %s", safeProcessResult(bad))
		}
	}
	n.processes = n.processes[:len(n.processes)-1]
	after := read()
	a, _ := json.Marshal(before.Effects)
	b, _ := json.Marshal(after.Effects)
	if !bytes.Equal(a, b) || after.Mission.State != "publishing" || after.Mission.Candidate != before.Mission.Candidate || after.Mission.Spent != before.Mission.Spent {
		t.Fatal("queued work changed during rejected startup")
	}
	for _, e := range after.Effects {
		if e.State != "pending" || e.Attempt != "" || e.Holdout != nil {
			t.Fatal("effect left its queue during refused startup")
		}
	}
}

// The simulated issue service has recorded the POST. Keep the connection
// open until the test child has actually exited. The next process has
// no access to the first process's memory and must honor the real lease.
func (n *pilotNetwork) replaceUnacknowledged(ctx context.Context, cfg *config.Config, file string, e core.Effect, read func() core.Detail) {
	t := n.t
	t.Helper()
	n.interruptLast("publisher")
	d := read()
	if d.Mission.State != "publishing" || len(d.Effects) != 4 || d.Effects[3].State != "dispatching" || d.Effects[3].ID != e.ID || d.Effects[3].Attempt != e.Attempt || !d.Effects[3].Until.Equal(e.Until) {
		t.Fatal("could not recover the outstanding dispatch after process loss")
	}
	t.Log("Stopped the disposable publisher after the issue POST. Waiting for the original 90-second lease with a new publisher.")
	n.start(ctx, cfg, "publisher", file, false)
}
