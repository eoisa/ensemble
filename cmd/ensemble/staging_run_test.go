package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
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
	"sync/atomic"
	"testing"
	"time"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/sandbox"
	"github.com/eoisa/ensemble/internal/staging"
	"github.com/eoisa/ensemble/internal/testkit"
	"github.com/eoisa/ensemble/internal/workset"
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
							Name string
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
		if env["ENSEMBLE_CONFIG"] != "/run/ensemble/config/config.json" {
			t.Fatal("unexpected configuration path")
		}
		env["ENSEMBLE_CONFIG"] = file
		role := run.Args[0]
		if run.Name == "publisher" {
			if role != "worker" {
				t.Fatal("publisher command changed")
			}
			role = run.Name
		}
		if out[role] != nil {
			t.Fatal("duplicate process role")
		}
		out[role] = env
	}
	if (len(out) != 2 && (len(out) != 3 || out["publisher"] == nil)) || out["serve"] == nil || out["worker"] == nil {
		t.Fatal("missing process")
	}
	return out
}

// A deployment can be ready before the Service routes connections from
// the gateway. Wait through the actual proxy using only GET /readyz.
// Never retry a login exchange, mission or publication on an HTTP error.
func waitStageRoute(t *testing.T, front *httptest.Server) {
	t.Helper()
	client := *front.Client()
	client.Timeout = 4 * time.Second
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	until := time.Now().Add(45 * time.Second)
	for probe := 1; ; probe++ {
		reply, err := client.Get(front.URL + "/readyz")
		status := 0
		if err == nil {
			status = reply.StatusCode
			var body struct {
				OK bool `json:"ok"`
			}
			err = json.NewDecoder(io.LimitReader(reply.Body, 1024)).Decode(&body)
			reply.Body.Close()
			if err == nil && status == http.StatusOK && body.OK {
				t.Logf("gateway reached ready API after %d probes", probe)
				return
			}
		}
		if time.Now().After(until) {
			t.Fatalf("gateway could not reach a ready API, final status %d, error %v", status, err)
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func TestWaitStageRoute(t *testing.T) {
	var requests atomic.Int32
	front := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/readyz" || r.Header.Get("Cookie") != "" {
			t.Error("unexpected probe")
		}
		switch requests.Add(1) {
		case 1:
			w.WriteHeader(http.StatusBadGateway)
		case 2:
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Write([]byte(`{"ok":true}`))
		case 3:
			w.Write([]byte(`{"ok":false}`))
		default:
			w.Write([]byte(`{"ok":true}`))
		}
	}))
	defer front.Close()
	waitStageRoute(t, front)
	if requests.Load() != 4 {
		t.Fatal("route accepted before a successful readiness response")
	}
}

func stageClient(t *testing.T, front *httptest.Server, id *testkit.Identity, w config.Workspace) func(string, any, string, any) {
	t.Helper()
	send, _ := stageSession(t, front, id, w)
	return send
}

func stageSession(t *testing.T, front *httptest.Server, id *testkit.Identity, w config.Workspace) (func(string, any, string, any), *http.Client) {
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
		content := "application/json"
		status := 200
		var b bytes.Buffer
		if in != nil {
			method = "POST"
			if body, ok := in.([]byte); ok {
				content = "application/x-ndjson"
				b.Write(body)
			} else if err := json.NewEncoder(&b).Encode(in); err != nil {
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
			req.Header.Set("Content-Type", content)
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
	return send, &client
}

// Exercise the real child entry point from the race-instrumented test
// executable. Only the policy variant uses this worker so the instrumented
// API, worker and built-in evaluator share one exact executable checksum.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && (os.Args[1] == sandbox.MatrixPipeArgument || os.Args[1] == "worker" && os.Getenv(staging.Environment) != "") {
		main()
		return
	}
	os.Exit(m.Run())
}

func TestStagedProcesses(t *testing.T)       { runStagedProcesses(t, false, false) }
func TestStagedPolicyProcesses(t *testing.T) { runStagedProcesses(t, true, false) }
func TestStagedSplitProcesses(t *testing.T)  { runStagedProcesses(t, false, true) }

func runStagedProcesses(t *testing.T, policy, split bool) {
	if testing.Short() || os.Getenv("ENSEMBLE_STAGE_TEST") != "yes" {
		t.Skip("use make stage-smoke")
	}
	for _, key := range []string{"ENSEMBLE_ADMIN_URL", "ENSEMBLE_NATS_URL", "ENSEMBLE_DEVICE_SOCKET", "ENSEMBLE_DEVICE_CHECKER", "ENSEMBLE_MATRIX_CHILD_THREADS", "ENSEMBLE_EVALUATOR", "ENSEMBLE_VOICE_BIN", "ENSEMBLE_VOICE_MODEL", "ENSEMBLE_WORKERS", "ACME_OPENAI_TOKEN", "ACME_ANTHROPIC_TOKEN", "ACME_GITHUB"} {
		t.Setenv(key, "")
	}
	work := t.TempDir()
	bin, err := filepath.Abs("../../.local/bin/ensemble")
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
	example := "../../examples/staging/"
	if split {
		example += "publication/"
	}
	c, err := config.Read(example + "workspace.json")
	if err != nil {
		t.Fatal(err)
	}
	var p staging.Plan
	plan, err := os.ReadFile(example + "plan.json")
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
	if !split {
		w.Sandbox = nil
		p.CheckersClaim = ""
	} else {
		// Exercise the standalone publisher without optional extra examples.
		// The full private contract is covered by make hosted-split.
		w.Sandbox.Function = nil
		w.Sandbox.TestProgress = false
		p.OwnerChecksClaim = ""
		data, err := os.ReadFile("../../.local/inference/invitecheck.wasm")
		if err != nil {
			t.Fatal(err)
		}
		w.Sandbox.Digest = core.Digest(data)
		stageFile(t, filepath.Join(work, "verify.wasm"), data)
	}
	workerBinary := bin
	if policy {
		workerBinary, err = os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		digest, err := sandbox.PolicyDigest()
		if err != nil {
			t.Fatal(err)
		}
		p.Workers.MatrixThreads = 2
		w.Evaluator = &config.Evaluator{Digest: digest, Engine: workset.PolicyEngine,
			Matrix: &workset.MatrixLimits{Cases: 4096, JobSeconds: 60, WorkerSeconds: 960}}
	}
	secrets := map[string]map[string]string{
		p.API.Secret:     {c.OIDC.Secret: os.Getenv("ENSEMBLE_OIDC_FIXTURE")},
		p.Workers.Secret: {"ACME_OPENAI_TOKEN": rand.Text(), "ACME_ANTHROPIC_TOKEN": rand.Text()},
	}
	if split {
		private, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
		data := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(private)})
		secrets[p.Publisher.Secret] = map[string]string{w.GitHub.Key: string(data)}
	}
	t.Setenv("ENSEMBLE_OIDC_FIXTURE", "")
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
	if split {
		// There is no kubelet here. Relocate the checker mount under the
		// temporary test directory and explicitly repin the same policy for
		// all three local processes before initializing the database.
		before := c.Installation()[0].Digest
		w.Sandbox.Module = filepath.Join(work, "verify.wasm")
		after := c.Installation()[0].Digest
		if before == after || bytes.Count(list.Bytes(), []byte(before)) != 3 {
			t.Fatal("unexpected manifest bindings")
		}
		list = *bytes.NewBuffer(bytes.ReplaceAll(list.Bytes(), []byte(before), []byte(after)))
		data, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		stageFile(t, cfg, data)
	}
	init := exec.CommandContext(t.Context(), bin, "init")
	init.Env = []string{"ENSEMBLE_DATABASE_URL=" + db.runtime, "ENSEMBLE_ADMIN_URL=" + db.admin, "ENSEMBLE_CONFIG=" + cfg}
	if out, err := init.CombinedOutput(); err != nil {
		t.Fatal("initialize staged database", err, string(out))
	}
	d := c.Installation()[0]
	pools := []staging.Pool{p.API, p.Workers}
	if split {
		pools = append(pools, *p.Publisher)
	}
	for _, pool := range pools {
		secrets[pool.Secret]["ENSEMBLE_DATABASE_URL"] = db.grant(t, pool, d)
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
	urlWithoutPin := strings.Replace(env["serve"]["ENSEMBLE_DATABASE_URL"], "sslrootcert="+db.certificate, "", 1)
	t.Setenv("ENSEMBLE_DATABASE_URL", urlWithoutPin)
	if err := checkStage(c, "serve"); err == nil {
		t.Fatal("omitted CA accepted")
	}
	t.Setenv("ENSEMBLE_DATABASE_URL", env["serve"]["ENSEMBLE_DATABASE_URL"])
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
	start := func(role string) <-chan error {
		client := exec.CommandContext(t.Context(), workerBinary, "worker")
		client.Env = []string{}
		for name, value := range env[role] {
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
		return finished
	}
	finished := start("worker")
	var releaseDone <-chan error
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
		if split && releaseDone == nil && report.Mission.State == "publishing" {
			if report.Counts.Accepted != 8 || len(report.Effects) != 4 {
				t.Fatal("incomplete handoff")
			}
			for _, e := range report.Effects {
				if e.State == "confirmed" {
					t.Fatal("task process published")
				}
			}
			releaseDone = start("publisher")
		}
		if report.Mission.State == "delivered" {
			if split && releaseDone == nil {
				t.Fatal("delivered without a publisher")
			}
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
		case err := <-releaseDone:
			t.Fatal("staged publisher exited early", err)
		case <-time.After(120 * time.Millisecond):
		}
	}
	if policy {
		checkStagePolicy(t, send, *w)
	}
	db.assertEncrypted(t, p)
	if split {
		if _, err := core.PoolAccess(t.Context(), db.admin, "revoke", p.Publisher.Login, "ROTATION", nil); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-releaseDone:
			if err == nil {
				t.Fatal("no publication retirement error")
			}
		case err := <-finished:
			t.Fatal("task worker stopped with publisher", err)
		case <-time.After(10 * time.Second):
			t.Fatal("publisher did not drain")
		}
		var next core.Receipt
		send(route, input, core.ID("next"), &next)
		until = time.Now().Add(20 * time.Second)
		for {
			var d core.Detail
			send("/v1/missions/"+next.ID, nil, "", &d)
			if d.Mission.State == "publishing" && d.Counts.Accepted == 8 {
				break
			}
			if time.Now().After(until) || d.Mission.State == "delivered" {
				t.Fatal("second mission crossed retirement", d.Mission.State)
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Log("Independent TLS publisher completed the first handoff. Task execution continued after publisher retirement.")
	}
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
	t.Log("Verified TLS on all database logins, OIDC over HTTPS, one delivery with eight accepted tasks and four simulated effects, then worker retirement without API loss.")
}

func checkStagePolicy(t *testing.T, send func(string, any, string, any), w config.Workspace) {
	t.Helper()
	sample, err := os.ReadFile("../../web/public/private-policy.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	broken := bytes.Replace(sample, []byte("now < grantEnd"), []byte("now <= grantEnd"), 1)
	input, err := workset.Parse(bytes.NewReader(broken))
	if err != nil {
		t.Fatal(err)
	}
	root := "/v1/workspaces/" + w.Space
	var source struct {
		ID       string
		Manifest workset.Manifest
	}
	send(root+"/corpora", broken, core.ID("import"), &source)
	if !core.ValidID(source.ID) || source.Manifest != input.Manifest() {
		t.Fatal("different registered policy")
	}
	request := core.NewMission{Goal: "Test private reads", Mode: core.Evaluation, Snapshot: source.ID, MatrixID: source.Manifest.Digest}
	var receipt core.Receipt
	send(root+"/missions", request, core.ID("launch"), &receipt)
	if !core.ValidID(receipt.ID) {
		t.Fatal("missing policy mission")
	}
	until := time.Now().Add(30 * time.Second)
	for {
		var detail core.Detail
		send("/v1/missions/"+receipt.ID, nil, "", &detail)
		m := detail.Mission
		if m.State == "delivered" {
			expected := workset.Tally{Jobs: 16, Passing: 10, Cases: 4096, Passed: 4090}
			if m.Tally == nil || *m.Tally != expected || m.Corpus == nil || m.Corpus.Manifest != input.Manifest() || m.Corpus.Checker != w.Evaluator.Digest ||
				detail.Counts.Accepted != 17 || m.Spent != 0 || m.Held != 0 || len(detail.Effects) != 0 {
				t.Fatal("unverified decision, external spend or unexpected publication")
			}
			break
		}
		if time.Now().After(until) || m.State != "running" {
			t.Fatal("policy mission did not deliver", m.State)
		}
		time.Sleep(120 * time.Millisecond)
	}
	var page core.Mismatches
	send("/v1/missions/"+receipt.ID+"/mismatches", nil, "", &page)
	if len(page.Items) != 6 || page.Mission != receipt.ID || page.Next != "" {
		t.Fatal("incomplete mismatch report")
	}
	for i, job := range []int{2, 3, 4, 7, 8, 12} {
		row := page.Items[i]
		e, ok := input.Entry(job)
		if !ok || row.Entry != e || row.Passed != 255 || row.Checker != w.Evaluator.Digest {
			t.Fatal("wrong observed partition", job)
		}
	}
	t.Log("Staged private-thread policy identified all six extra reads through OIDC, two scoped logins and a pinned checker process.")
}
