package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/staging"
	"github.com/eoisa/isa-harness/internal/testkit"
)

// Reconstruct only the keys actually mounted by the rendered deployment.
// Both fake credentials and the mounted workspace policy are ephemeral.
func workloadEnvironments(t *testing.T, data []byte, file string, secrets map[string]map[string]string) map[string]map[string]string {
	t.Helper()
	var list struct {
		Items []struct {
			Kind string
			Spec struct {
				Template struct {
					Spec struct {
						Containers []struct {
							Args []string
							Env  []struct {
								Name, Value string
								ValueFrom   *struct{ SecretKeyRef struct{ Name, Key string } }
							}
						}
					}
				}
			}
		}
	}
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]string{}
	for _, o := range list.Items {
		if o.Kind != "Deployment" {
			continue
		}
		run := o.Spec.Template.Spec.Containers[0]
		env := map[string]string{}
		for _, v := range run.Env {
			value := v.Value
			if v.ValueFrom != nil {
				ref := v.ValueFrom.SecretKeyRef
				value = secrets[ref.Name][ref.Key]
			}
			if value == "" || env[v.Name] != "" {
				t.Fatal("unresolved or repeated environment value", v.Name)
			}
			env[v.Name] = value
		}
		if env["ISA_CONFIG"] != "/run/isa/config/config.json" {
			t.Fatal("unexpected configuration path")
		}
		env["ISA_CONFIG"] = file
		out[run.Args[0]] = env
	}
	if len(out) != 2 || out["serve"] == nil || out["worker"] == nil {
		t.Fatal("missing process")
	}
	return out
}

func stageClient(t *testing.T, front *httptest.Server, id *testkit.Identity, w config.Workspace) func(string, any, string, any) {
	t.Helper()
	client := *front.Client()
	client.Timeout = 8 * time.Second
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client.Jar = jar
	send := func(route string, in any, key string, out any) {
		t.Helper()
		method := "GET"
		status := 200
		var b bytes.Buffer
		if in != nil {
			method = "POST"
			if err := json.NewEncoder(&b).Encode(in); err != nil {
				t.Fatal(err)
			}
		} else if out == nil {
			status = 303
		}
		req, err := http.NewRequestWithContext(t.Context(), method, front.URL+route, &b)
		if err != nil {
			t.Fatal("assemble request")
		}
		if in != nil {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", front.URL)
			if key != "" {
				req.Header.Set("Idempotency-Key", key)
			}
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal("staging request failed")
		}
		defer res.Body.Close()
		if res.StatusCode != status {
			path, _, _ := strings.Cut(route, "?")
			t.Fatalf("%s %s returned %d, want %d", method, path, res.StatusCode, status)
		}
		if out != nil && json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(out) != nil {
			t.Fatal("invalid staging response")
		}
	}
	var challenge struct{ Location string }
	send("/auth/login", w.Scope, "", &challenge)
	send(id.Callback(t, challenge.Location, "valid"), nil, "", nil)
	var view struct {
		Tenant string
		Actor  core.Member
	}
	send("/v1/overview", nil, "", &view)
	if view.Tenant != w.Tenant || view.Actor.ID != w.Accounts[0].ID || !view.Actor.Admin() {
		t.Fatal("wrong authenticated account")
	}
	return send
}

func TestStagedProcesses(t *testing.T) {
	if testing.Short() || os.Getenv("ISA_STAGE_TEST") != "yes" {
		t.Skip("use make stage-smoke")
	}
	for _, key := range []string{"ISA_ADMIN_URL", "ISA_NATS_URL", "ISA_DEVICE_SOCKET", "ISA_EVALUATOR", "ISA_VOICE_BIN", "ISA_VOICE_MODEL", "ISA_WORKERS", "ACME_OPENAI_TOKEN", "ACME_ANTHROPIC_TOKEN"} {
		t.Setenv(key, "")
	}
	work := t.TempDir()
	bin, err := filepath.Abs("../../.local/bin/isa")
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	target := &url.URL{Scheme: "http", Host: listener.Addr().String()}
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.Transport = &http.Transport{DisableKeepAlives: true}
	front := httptest.NewTLSServer(proxy)
	t.Cleanup(front.Close)
	id := testkit.NewIdentity(t, front.URL)
	c, err := config.Read("../../examples/staging/workspace.json")
	if err != nil {
		t.Fatal(err)
	}
	var p staging.Plan
	plan, err := os.ReadFile("../../examples/staging/plan.json")
	if err != nil || json.Unmarshal(plan, &p) != nil {
		t.Fatal("read staging plan")
	}
	db := newStageDatabase(t, &p)
	trust, err := os.ReadFile(db.certificate)
	if err != nil {
		t.Fatal(err)
	}
	p.Database.CA = core.Digest(trust)
	db.certificate = filepath.Join(work, "database-ca.pem")
	stageFile(t, db.certificate, trust)
	c.Origin = front.URL
	c.OIDC = id.Settings()
	c.OIDC.Secret = "ACME_OIDC_SECRET"
	w := &c.Workspaces[0]
	w.Accounts[0].Subject = "named-subject"
	// Exercise a worker with real credential checking but no external calls.
	w.Sandbox = nil
	p.CheckersClaim = ""
	secrets := map[string]map[string]string{
		p.API.Secret:     {c.OIDC.Secret: os.Getenv("ISA_OIDC_FIXTURE")},
		p.Workers.Secret: {"ACME_OPENAI_TOKEN": rand.Text(), "ACME_ANTHROPIC_TOKEN": rand.Text()},
	}
	t.Setenv("ISA_OIDC_FIXTURE", "")
	for role, route := range w.Routes {
		route.KeyDigest = core.Digest([]byte(secrets[p.Workers.Secret][route.Secret]))
		w.Routes[role] = route
	}
	cfg := filepath.Join(work, "config.json")
	planPath := filepath.Join(work, "plan.json")
	for name, value := range map[string]any{cfg: c, planPath: p} {
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		stageFile(t, name, data)
	}
	var list bytes.Buffer
	if err := stage(cfg, []string{planPath}, &list); err != nil {
		t.Fatal(err)
	}
	init := exec.CommandContext(t.Context(), bin, "init")
	init.Env = []string{"ISA_DATABASE_URL=" + db.runtime, "ISA_ADMIN_URL=" + db.admin, "ISA_CONFIG=" + cfg}
	if out, err := init.CombinedOutput(); err != nil {
		t.Fatal("initialize staged database", err, string(out))
	}
	d := c.Installation()[0]
	for _, pool := range []staging.Pool{p.API, p.Workers} {
		secrets[pool.Secret]["ISA_DATABASE_URL"] = db.grant(t, pool, d)
	}
	env := workloadEnvironments(t, list.Bytes(), cfg, secrets)
	for k, v := range env["serve"] {
		t.Setenv(k, v)
	}
	stageFile(t, db.certificate, append(bytes.Clone(trust), '\n'))
	if err := checkStage(c, "serve"); err == nil || !strings.Contains(err.Error(), "CA file") {
		t.Fatal("modified CA accepted")
	}
	stageFile(t, db.certificate, trust)
	urlWithoutPin := strings.Replace(env["serve"]["ISA_DATABASE_URL"], "sslrootcert="+db.certificate, "", 1)
	t.Setenv("ISA_DATABASE_URL", urlWithoutPin)
	if err := checkStage(c, "serve"); err == nil {
		t.Fatal("omitted CA accepted")
	}
	t.Setenv("ISA_DATABASE_URL", env["serve"]["ISA_DATABASE_URL"])
	if err := checkStage(c, "probe"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(id.Context(t.Context()))
	stopped := make(chan error, 1)
	ready := make(chan struct{})
	go func() {
		stopped <- runWithListener(ctx, []string{"serve"}, func(network, addr string) (net.Listener, error) {
			if network != "tcp" || addr != "0.0.0.0:7310" {
				return nil, errors.New("container listen address changed")
			}
			close(ready)
			return listener, nil
		})
		close(stopped)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-stopped:
			if err != nil && !errors.Is(err, context.Canceled) {
				t.Error("staged API stopped", err)
			}
		case <-time.After(15 * time.Second):
			t.Error("API failed to drain")
		}
	})
	select {
	case <-ready:
	case err := <-stopped:
		t.Fatal("API startup failed", err)
	case <-time.After(15 * time.Second):
		t.Fatal("API startup timed out")
	}
	if err := probe(t.Context(), c, listener.Addr().String()); err != nil {
		t.Fatal(err)
	}
	send := stageClient(t, front, id, *w)
	client := exec.CommandContext(t.Context(), bin, "worker")
	client.Env = []string{}
	for name, value := range env["worker"] {
		client.Env = append(client.Env, name+"="+value)
	}
	if err := client.Start(); err != nil {
		t.Fatal(err)
	}
	finished := make(chan error, 1)
	go func() { finished <- client.Wait(); close(finished) }()
	t.Cleanup(func() {
		_ = client.Process.Kill()
		<-finished
	})
	var first, again core.Receipt
	key := core.ID("launch")
	route := "/v1/workspaces/" + w.Space + "/missions"
	input := core.NewMission{Goal: "Make onboarding better.", Mode: core.Local, Forum: true}
	send(route, input, key, &first)
	send(route, input, key, &again)
	if !core.ValidID(first.ID) || first.ID != again.ID {
		t.Fatal("duplicate launch")
	}
	until := time.Now().Add(30 * time.Second)
	for {
		var report core.Detail
		send("/v1/missions/"+first.ID, nil, "", &report)
		if report.Mission.State == "delivered" {
			if report.Counts.Accepted != 8 || len(report.Effects) != 4 {
				t.Fatal("incomplete delivery")
			}
			break
		}
		if time.Now().After(until) {
			t.Fatal("local exercise did not finish", report.Mission.State)
		}
		select {
		case err := <-finished:
			t.Fatal("staged worker exited early", err)
		case <-time.After(120 * time.Millisecond):
		}
	}
	db.assertEncrypted(t, p)
	if _, err := core.PoolAccess(t.Context(), db.admin, "revoke", p.Workers.Login, "ROTATION", nil); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-finished:
		if err == nil {
			t.Fatal("worker did not report retirement")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("worker did not drain")
	}
	if err := probe(t.Context(), c, listener.Addr().String()); err != nil {
		t.Fatal("worker retirement affected API", err)
	}
	t.Log("Verified TLS on both database logins, OIDC over HTTPS, one delivery with eight accepted tasks and four simulated effects, then worker retirement without API loss.")
}
