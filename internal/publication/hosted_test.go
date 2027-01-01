package publication

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/httpapi"
	"github.com/eoisa/ensemble/internal/project"
	"github.com/eoisa/ensemble/internal/providers"
	"github.com/eoisa/ensemble/internal/testkit"
	"github.com/jackc/pgx/v5"
)

// Rehearse a deployment with a dedicated database login in a disposable
// database. All HTTPS endpoints are local. Only the outbound model and
// repository responses and the person's identity are fixtures.
func TestHostedDelivery(t *testing.T) { hostedTrial(t, "hosted") }

func TestHostedInference(t *testing.T) {
	if os.Getenv("ENSEMBLE_HOSTED_INFERENCE") != "yes" {
		t.Skip("make hosted-model")
	}
	hostedTrial(t, "inference")
}

func hostedTrial(t *testing.T, scenario string) {
	if testing.Short() || os.Getenv("ENSEMBLE_HOSTED_DRILL") != "yes" {
		t.Skip("make hosted")
	}
	cfg, err := pgx.ParseConfig(os.Getenv("ENSEMBLE_ADMIN_URL"))
	if err != nil || cfg.User != "ensemble_setup" || !strings.HasPrefix(cfg.Database, "ensemble_drill_") ||
		!strings.HasSuffix(cfg.Host, "/.local/ensemble/pg") || cfg.Port != 55439 {
		t.Fatal("requires scripts/scale hosted")
	}
	runtime, err := pgx.ParseConfig(os.Getenv("ENSEMBLE_DATABASE_URL"))
	if err != nil || runtime.User != "ensemble_runtime" || runtime.Host != cfg.Host || runtime.Port != cfg.Port || runtime.Database != cfg.Database ||
		!strings.Contains(os.Getenv("ENSEMBLE_DATABASE_URL"), "user=ensemble_runtime") {
		t.Fatal("unexpected runtime database")
	}
	if err = core.Migrate(t.Context(), os.Getenv("ENSEMBLE_ADMIN_URL")); err != nil {
		t.Fatal(err)
	}
	runConnectedMission(t, scenario)
}

type apiPair struct {
	next     atomic.Uint32
	handlers [2]http.Handler
}
type browser struct {
	t      *testing.T
	client http.Client
	origin string
}

// Cookies and every application response pass through a loopback TLS
// connection. Never follow a redirect or include query values in diagnostics.
func (b browser) send(path string, body any, key string, want int) []byte {
	b.t.Helper()
	method := "GET"
	var payload []byte
	if body != nil {
		method = "POST"
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			b.t.Fatal(err)
		}
	}
	req, err := http.NewRequestWithContext(b.t.Context(), method, b.origin+path, bytes.NewReader(payload))
	if err != nil {
		b.t.Fatal("invalid request")
	}
	if body != nil {
		req.Header.Set("Origin", b.origin)
		req.Header.Set("Content-Type", "application/json")
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
	}
	result, err := b.client.Do(req)
	route, _, _ := strings.Cut(path, "?")
	if err != nil {
		b.t.Fatal("local HTTPS request failed", method, route)
	}
	defer result.Body.Close()
	data, err := io.ReadAll(io.LimitReader(result.Body, 2<<20))
	if err != nil || result.StatusCode != want {
		b.t.Fatalf("%s %s: got %d, want %d", method, route, result.StatusCode, want)
	}
	for _, env := range []string{"ENSEMBLE_PILOT_OPENAI", "ENSEMBLE_PILOT_ANTHROPIC", "ENSEMBLE_OIDC_FIXTURE", "ENSEMBLE_APP_TEST"} {
		v := os.Getenv(env)
		if v == "" || bytes.Contains(data, []byte(v)) || bytes.Contains(data, []byte(core.Digest([]byte(v)))) {
			b.t.Fatal("credential or credential fingerprint in response", env)
		}
	}
	return data
}

func (b browser) once(path string, body any) string {
	b.t.Helper()
	return b.agreedReceipt(path, body, core.ID("launch"))
}

func (b browser) agreedReceipt(path string, body any, key string) string {
	b.t.Helper()
	first := b.send(path, body, key, 200)
	second := b.send(path, body, key, 200)
	var receipt core.Receipt
	if !bytes.Equal(first, second) || json.Unmarshal(first, &receipt) != nil || !core.ValidID(receipt.ID) {
		b.t.Fatal("replicas did not agree on the receipt after a lost response")
	}
	return receipt.ID
}

func hostedWorker(t *testing.T, d core.Deployment, login string) (*core.Store, string, func()) {
	t.Helper()
	ctx := t.Context()
	admin := os.Getenv("ENSEMBLE_ADMIN_URL")
	c, err := pgx.Connect(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close(context.Background()) })
	if login == "" {
		login = core.ID("ensemble_pool_test")
	}
	role := pgx.Identifier{login}.Sanitize()
	if _, err = c.Exec(ctx, "CREATE ROLE "+role+" LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS INHERIT"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := c.Exec(context.Background(), "DROP ROLE "+role); err != nil {
			t.Error(err)
		}
	})
	if _, err = c.Exec(ctx, "GRANT ensemble_runtime TO "+role+" WITH INHERIT TRUE, SET FALSE"); err != nil {
		t.Fatal(err)
	}
	approved, err := core.PoolAccess(ctx, admin, "allow", login, "hosted-exercise", &d)
	if err != nil {
		t.Fatal(err)
	}
	bound := openPool(t, login, []core.Deployment{d})
	return bound, approved.PoolTag, func() {
		if _, err := core.PoolAccess(ctx, admin, "revoke", login, "hosted-retirement", nil); err != nil {
			t.Fatal(err)
		}
		if err := bound.Ready(ctx); err == nil {
			t.Fatal("retired worker remained ready")
		}
	}
}

func hostedLaunch(t *testing.T, setup *core.Store, cfg *config.Config, src project.Snapshot, checker config.Sandbox, files []string, investigate bool, split *splitStores, remote *fake, evidence *pilotEvidence) (*core.Store, string, func(core.Detail)) {
	t.Helper()
	ctx := t.Context()
	var live atomic.Pointer[apiPair]
	var retireAPI func()
	front := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pair := live.Load()
		if pair == nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		pair.handlers[(pair.next.Add(1)-1)%2].ServeHTTP(w, r)
	}))
	t.Cleanup(front.Close)
	idp := testkit.NewIdentity(t, front.URL)
	cfg.Origin = front.URL
	cfg.OIDC = idp.Settings()
	primary := cfg.Workspaces[0]
	customer := func(w config.Workspace, subject string) config.Workspace {
		w.Policy = core.Workspace{ID: w.Space, Name: "Pilot", Budget: 5_000_000, MaxWorkers: 32}
		w.Accounts = []config.Account{{Member: core.Member{ID: "owner", Name: "Owner", Role: "admin"}, Subject: subject}}
		return w
	}
	primary = customer(primary, "named-subject")
	peer := customer(config.Workspace{Scope: core.Scope{Tenant: core.ID("peer"), Space: primary.Space}}, "second-subject")
	// Stage the source behind its own deployment. No model or publication
	// route exists until an administrator pins the imported source.
	first := *cfg
	first.Workspaces = []config.Workspace{customer(config.Workspace{Scope: primary.Scope}, "named-subject"), peer}
	stage := func(c *config.Config, upgrade bool) *apiPair {
		t.Helper()
		if err := c.Validate(); err != nil {
			t.Fatal(err)
		}
		if err := providers.Validate(c); err != nil {
			t.Fatal(err)
		}
		if err := Validate(c); err != nil {
			t.Fatal(err)
		}
		for _, d := range c.Installation() {
			if err := setup.Configure(ctx, d, upgrade); err != nil {
				t.Fatal(err)
			}
		}
		pair := new(apiPair)
		for i := range pair.handlers {
			var bound *core.Store
			deployments := c.Installation()
			if ids := c.Workspaces[0].ProcessLogins; ids != nil {
				if i == 0 {
					bound, _, retireAPI = hostedWorker(t, deployments[0], ids.API)
					split.api = bound
				} else {
					bound = openPool(t, ids.API, deployments)
				}
			} else {
				bound = openPool(t, "", deployments)
			}
			var err error
			pair.handlers[i], err = (&httpapi.Server{Config: c, Store: bound}).Handler(idp.Context(ctx))
			if err != nil {
				t.Fatal(err)
			}
		}
		return pair
	}
	signIn := func(w config.Workspace, mode string) browser {
		t.Helper()
		jar, err := cookiejar.New(nil)
		if err != nil {
			t.Fatal(err)
		}
		b := browser{t, *front.Client(), front.URL}
		b.client.Jar = jar
		b.client.Timeout = 5 * time.Second
		b.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		data := b.send("/auth/login", map[string]string{"tenant": w.Tenant, "space": w.Space}, "", 200)
		var challenge struct{ Location string }
		if json.Unmarshal(data, &challenge) != nil || challenge.Location == "" {
			t.Fatal("missing OIDC location")
		}
		b.send(idp.Callback(t, challenge.Location, mode), nil, "", 303)
		data = b.send("/v1/overview", nil, "", 200)
		var view struct {
			Tenant string
			Actor  core.Member
		}
		if json.Unmarshal(data, &view) != nil || view.Tenant != w.Tenant || view.Actor.ID != "owner" || !view.Actor.Admin() {
			t.Fatal("wrong customer after sign-in")
		}
		return b
	}
	live.Store(stage(&first, false))
	old, other := signIn(primary, "valid"), signIn(peer, "listedWrong")
	root := "/v1/workspaces/" + primary.Space + "/"
	if checker.Function != nil {
		// A tenant may submit the public projection. The original, carrying
		// a suite, must still be rejected at the connected import boundary.
		old.send(root+"snapshots", project.Submission{Snapshot: src, Checks: &project.FunctionChecks{}}, core.ID("import"), 403)
	}
	source := old.once(root+"snapshots", src)
	launch := core.NewMission{Goal: "Make onboarding better.", Mode: core.Connected, Deliverable: "change", Snapshot: source, Forum: true, Publish: true, Budget: core.Micro}
	old.send(root+"missions", launch, core.ID("start"), 403)
	old.send(root+"mission-preview", launch, core.ID("preview"), 403)
	checker.Snapshot = source
	primary.Sandbox = &checker
	primary.GitHub.Snapshot = source
	primary.GitHub.Files = files
	// Exercise the same customer launch limit with distinct task and
	// publisher processes, including each forced loss of a response.
	primary.Policy.SinglePilot = split != nil
	cfg.Workspaces = []config.Workspace{primary, peer}
	if split != nil {
		primary.ProcessLogins = &core.ProcessLogins{API: core.ID("ensemble_pool_api"), Tasks: core.ID("ensemble_pool_tasks"), Publisher: core.ID("ensemble_pool_publisher")}
		cfg.Workspaces = []config.Workspace{primary}
	}
	next := stage(cfg, true)
	// A new API rejects the revoked session. An unchanged customer session
	// works only while that customer is still served by this deployment.
	old.send("/v1/overview", nil, "", 503)
	live.Store(next)
	old.send("/v1/overview", nil, "", 401)
	peerRequest := func(path string, body any, key string, want int) []byte {
		if split != nil {
			want = http.StatusUnauthorized
		}
		return other.send(path, body, key, want)
	}
	data := peerRequest("/v1/overview", nil, "", 200)
	if bytes.Contains(data, []byte(source)) || bytes.Contains(data, []byte(primary.GitHub.Repository)) {
		t.Fatal("cross-tenant source or repository")
	}
	peerRequest(root+"missions", launch, core.ID("start"), 403)
	user := signIn(primary, "valid")
	if idp.Exchanges.Load() != 3 {
		t.Fatal("wrong number of identity exchanges")
	}
	var view struct {
		Workspace    core.Workspace
		PairedSource string
		Destination  struct {
			Snapshot, Repository string
			Issue                int
		}
	}
	data = user.send("/v1/overview", nil, "", 200)
	if json.Unmarshal(data, &view) != nil || view.Workspace.SinglePilot != primary.Policy.SinglePilot || view.Destination.Snapshot != source || view.Destination.Repository != primary.GitHub.Repository || view.Destination.Issue != primary.GitHub.Issue {
		t.Fatal("wrong publication consent details")
	}
	var allowed string
	if checker.Function != nil && checker.Function.PairStatements {
		allowed = source
	}
	if view.PairedSource != allowed {
		t.Fatal("wrong paired source")
	}
	// Clients cannot add, remove or otherwise override the operator pin.
	if checker.Function != nil {
		for _, field := range []string{"detachedPair", "pairStatements", "sourceReview", "requireHoldout", "requireEachFile", "holdout"} {
			raw, err := json.Marshal(launch)
			if err != nil {
				t.Fatal(err)
			}
			v := map[string]any{}
			if err = json.Unmarshal(raw, &v); err != nil {
				t.Fatal(err)
			}
			v[field] = !checker.Function.PairStatements
			user.send(root+"missions", v, core.ID("fake"), 400)
		}
	}
	peerRequest(root+"mission-preview", launch, core.ID("preview"), 403)
	var terms struct {
		core.LaunchPreview
		Destination struct {
			Repository, Base   string
			Issue, RepairLimit int
			Files              []string
		}
	}
	data = user.send(root+"mission-preview", launch, core.ID("preview"), 200)
	if json.Unmarshal(data, &terms) != nil || terms.ID == "" || !terms.Publish || terms.Destination.Repository != primary.GitHub.Repository || terms.Destination.Issue != primary.GitHub.Issue ||
		terms.Destination.Base != primary.GitHub.Base || terms.Destination.RepairLimit != launch.RepairLimit || !slices.Equal(terms.Destination.Files, files) ||
		bytes.Contains(data, []byte("installationId")) || bytes.Contains(data, []byte("privateKey")) {
		t.Fatal("wrong publication preview")
	}
	ownerChecks := checker.Function != nil && checker.Function.Holdout != nil
	eachFile := ownerChecks && checker.Function.Holdout.RequireEachFile
	if terms.SinglePilot != primary.Policy.SinglePilot {
		t.Fatal("launch receipt disagrees with workspace limit")
	}
	if terms.RequireHoldout != ownerChecks {
		t.Fatal("extra check missing from launch preview")
	}
	if ownerChecks {
		checkOwnerBoundary(t, data, checker)
	}
	if evidence != nil {
		var checked core.LaunchPreview
		if json.Unmarshal(data, &checked) != nil || checked.Pilot == nil || checked.Pilot.SinglePilot != primary.Policy.SinglePilot || checked.Pilot.Preview != terms.ID || checked.RequireEachFile != eachFile || checked.Pilot.RequireEachFile != eachFile {
			t.Fatal("missing pilot launch receipt")
		}
		evidence.save(t, "launch", checked.Pilot)
		evidence.prepare(t, cfg, src, launch.Budget)
	}
	launch.PreviewID = terms.ID
	disabled := launch
	disabled.Publish = false
	user.send(root+"missions", disabled, core.ID("different"), 400)
	if split != nil {
		unchecked := launch
		unchecked.PreviewID = ""
		user.send(root+"missions", unchecked, core.ID("unchecked"), 400)
	}
	startKey := core.ID("launch")
	id := user.agreedReceipt(root+"missions", launch, startKey)
	path := "/v1/missions/" + id
	peerRequest(path, nil, "", 404)
	peerRequest(path+"/commands", core.Control{Action: "stop"}, core.ID("stop"), 404)
	ds := cfg.Installation()
	var tasks string
	if split != nil {
		tasks = primary.ProcessLogins.Tasks
	}
	worker, tag, retire := hostedWorker(t, ds[0], tasks)
	viewStore := worker
	var retirePublisher func()
	if split != nil {
		viewStore = split.api
		split.tasks = worker
		split.publisher, _, retirePublisher = hostedWorker(t, ds[0], primary.ProcessLogins.Publisher)
		if _, err := setup.Bind(ctx, ds); err == nil {
			t.Fatal("shared pool accepted split deployment")
		}
		split.verify(t, primary.Scope)
		split.verifyReports(t, primary.Scope)
	}
	if err := worker.View(ctx, core.Principal{Scope: peer.Scope, User: "owner"}, func(*core.Tx) error { t.Fatal("worker reached the wrong workspace"); return nil }); err == nil {
		t.Fatal("worker bound to wrong customer")
	}
	return viewStore, id, func(want core.Detail) {
		if split != nil {
			defer retireAPI()
			if !lostModelReplies() {
				split.verifyReleasePolicy(t, primary.Scope)
			} else if len(want.Effects) != 0 {
				t.Fatal("model receipt loss reached publication")
			}
			if err := split.publisher.Ready(ctx); err != nil {
				t.Fatal(err)
			}
			retirePublisher()
		}
		t.Helper()
		if err := worker.Ready(ctx); err != nil {
			t.Fatal(err)
		}
		if split != nil && os.Getenv("ENSEMBLE_TEST_CHILD_BINARY") != "" && os.Getenv("ENSEMBLE_OWNER_CASE") == "changed" {
			// verifyReports registered a two-slot publisher at setup. A check-in
			// remains visible even after retirement. Observe its natural expiry
			// before expecting the workspace to flag the absent process.
			for reading := 0; ; reading++ {
				var f core.Fleet
				data := user.send("/v1/fleet", nil, "", 200)
				if json.Unmarshal(data, &f) != nil || !f.CheckinSummaryValid() || !f.SeparatePublisher ||
					f.Demand.Running != 0 || f.Demand.Publishing != 1 || f.Demand.TaskGap {
					t.Fatal("wrong process demand after startup failure", f.Demand)
				}
				if f.Demand.PublisherGap && f.PublisherSlots == 0 {
					break
				}
				var remaining time.Duration
				for _, item := range f.Items {
					if item.ProcessRole == core.PublisherProcess && item.Recent {
						remaining = max(remaining, item.Seen.Add(time.Duration(f.WindowSeconds)*time.Second).Sub(f.At))
					}
				}
				if reading > 0 || remaining <= 0 || remaining > 30*time.Second || f.PublisherSlots != 2 {
					t.Fatal("publisher start failure did not reach the workspace check-in report", f.Demand)
				}
				t.Logf("Allowing the earlier publisher report to expire in %s", remaining.Round(time.Millisecond))
				time.Sleep(remaining + 250*time.Millisecond)
			}
			t.Log("The workspace showed one mission awaiting a publisher and no recent publisher check-in")
		}
		if split != nil {
			// After a crash, withholding, or delivery, retrying must
			// converge on the first committed ID. No fresh proposal.
			if again := user.agreedReceipt(root+"missions", launch, startKey); again != id {
				t.Fatal("original launch lost after processing")
			}
			user.send(root+"missions", launch, core.ID("another"), 400)
			fresh := launch
			fresh.PreviewID = ""
			if !bytes.Contains(user.send(root+"mission-preview", fresh, core.ID("recheck"), 400), []byte("already started")) {
				t.Fatal("pilot allowance reopened after processing")
			}
			t.Log("A repeated start returned the same mission. Fresh starts and previews remain closed.")
		}
		if investigate {
			hostedInvestigation(t, cfg, worker, user, other, want)
		}
		retire()
		if lostModelReplies() {
			peerRequest(path+"/expense-review", nil, "", 404)
			verifyLostModelReceipts(t, user, path, want, tag)
			return
		}
		var got core.Detail
		data := user.send(path, nil, "", 200)
		if json.Unmarshal(data, &got) != nil || got.Mission.ID != id || got.Mission.State != want.Mission.State || got.Mission.Snapshot != source ||
			got.Mission.Held != 0 || got.Mission.Spent != want.Mission.Spent || got.Mission.Candidate != want.Mission.Candidate ||
			got.Counts.Accepted != want.Counts.Accepted || len(got.Effects) != 4 {
			t.Fatal("HTTPS receipts disagree with authoritative ledger")
		}
		totals := user.send("/v1/workspace-outcomes?window=24h", nil, "", 200)
		var report core.WorkspaceChangeReport
		if json.Unmarshal(totals, &report) != nil || !report.Complete || len(report.Groups) != 1 || bytes.Contains(totals, []byte(id)) || bytes.Contains(totals, []byte(source)) {
			t.Fatal("wrong workspace report or unexpected identifiers")
		}
		group := report.Groups[0]
		if group.Route != "publish" || group.Started != 1 || group.Spent != got.Mission.Spent || group.Held != 0 {
			t.Fatal("workspace totals missed a connected attempt", group)
		}
		if got.Mission.State == "delivered" {
			if group.Initial+group.Reentered != 1 || group.PerDelivery == nil || *group.PerDelivery != got.Mission.Spent || group.MedianDeliveryMS == nil {
				t.Fatal("missing verified delivery", group)
			}
		} else if group.Initial+group.Reentered != 0 || group.PerDelivery != nil || group.MedianDeliveryMS != nil {
			t.Fatal("undelivered publication got credit", group)
		}
		if ownerChecks {
			checkOwnerBoundary(t, data, checker)
			h := got.Effects[0].Holdout
			expected := want.Effects[0].Holdout
			if !got.Mission.RequireHoldout || got.Mission.RequireEachFile != eachFile || (h == nil) != (expected == nil) || h != nil && (expected.Checked != h.Checked || expected.Attempt != h.Attempt || expected.Passed != h.Passed) {
				t.Fatal("HTTPS owner decision disagreed")
			}
		}
		traced := map[string]bool{}
		for _, bill := range want.Expenses {
			provider, _, _ := strings.Cut(bill.Provider, "/")
			if bill.Input < 1 || bill.Charged < 1 || traced[provider] {
				continue
			}
			q := core.ResponseQuery{Provider: provider, SHA256: core.Digest([]byte(bill.Reference))}
			reply := user.send(root+"model-response", q, "", 200)
			var trace core.ResponseTrace
			if json.Unmarshal(reply, &trace) != nil || trace.Scope != primary.Scope || trace.ResponseQuery != q || trace.Multiple || trace.More || len(trace.Matches) != 1 || bytes.Contains(reply, []byte(bill.Reference)) {
				t.Fatal("unexpected response trace")
			}
			hit := trace.Matches[0]
			// Ordinary mission detail intentionally omits the quota identity.
			// Check the restricted trace against the independently configured
			// route for the task at the end of the delegation chain.
			if bill.Account != "" || len(hit.Chain) == 0 || hit.Chain[len(hit.Chain)-1].ID != bill.Task {
				t.Fatal("account in ordinary detail or missing billed assignment")
			}
			route, exists := primary.Routes[hit.Chain[len(hit.Chain)-1].Role]
			if !exists || route.Provider != provider || route.Model != hit.Model || hit.Account != route.QuotaID() ||
				hit.Attempt != bill.Attempt || hit.Mission != got.Mission.ID || hit.Owner != "owner" ||
				hit.Revision != got.Mission.Revision || hit.Charged != bill.Charged || hit.Pool != tag || len(hit.Request) != 64 {
				t.Fatal("unattributed metered response")
			}
			peerRequest(root+"model-response", q, "", 404)
			traced[provider] = true
		}
		if !traced["openai"] || !traced["anthropic"] {
			t.Fatal("expected metered responses for both roles")
		}
		var usage core.Page[core.ExecutorUsage]
		data = user.send(path+"/executors", nil, "", 200)
		if json.Unmarshal(data, &usage) != nil || len(usage.Items) != 1 || usage.Next != "" || usage.Revision != got.Mission.Revision {
			t.Fatal("missing executor receipts")
		}
		ledger := usage.Items[0]
		if ledger.PoolTag != tag || tag == "" || tag == "shared" || ledger.Settled != ledger.Issued || ledger.Issued != len(want.Expenses) || ledger.Issued < 2 ||
			ledger.Reserved != 0 || ledger.Charged != want.Mission.Spent || ledger.Unknown+ledger.Outstanding+ledger.Expired != 0 {
			t.Fatal("wrong assignment attribution or unsettled charges", ledger.Issued, ledger.Settled, ledger.Charged)
		}
		if got.Mission.State != "delivered" {
			failedStartup := split != nil && os.Getenv("ENSEMBLE_TEST_CHILD_BINARY") != "" && os.Getenv("ENSEMBLE_OWNER_CASE") == "changed"
			if !ownerChecks || (got.Mission.State != "partial" && !(failedStartup && got.Mission.State == "publishing")) {
				t.Fatal("unexpected failed delivery")
			}
			user.send(path+"/patch", nil, "", 404)
			user.send(path+"/github-record", nil, "", 404)
			peerRequest(path+"/patch", nil, "", 404)
			return
		}
		var patch core.PatchExport
		data = user.send(path+"/patch", nil, "", 200)
		if json.Unmarshal(data, &patch) != nil || patch.Candidate != got.Mission.Candidate || patch.Diff == "" || patch.Digest != core.Digest([]byte(patch.Diff)) || patch.Snapshot != source || patch.BaseHash != src.Hash() {
			t.Fatal("patch is not the selected change")
		}
		for _, sub := range []string{"executors", "patch", "github-record", "pilot-record", "expenses", "tasks", "messages"} {
			peerRequest(path+"/"+sub, nil, "", 404)
		}
		var record core.GitHubRecord
		raw := user.send(path+"/github-record", nil, "", 200)
		if json.Unmarshal(raw, &record) != nil || record.Scope != primary.Scope || record.Mission != got.Mission.ID || record.Snapshot != source || record.Base.Commit != src.Base || record.Base.Files != src.Hash() || len(record.Commits) != 1 || record.Commits[0].Files != patch.CandidateHash || record.Record != record.Digest() || !slices.Equal(record.Paths, src.Paths()) {
			t.Fatal("wrong GitHub record")
		}
		user.send(path+"/github-record?after=cursor", nil, "", 400)
		audit := verifyLiveRecord(t, cfg, remote, record)
		var proof core.PilotRecord
		raw = user.send(path+"/pilot-record", nil, "", 200)
		if json.Unmarshal(raw, &proof) != nil || !proof.Consistent() || proof.GitHub.Record != record.Record ||
			proof.SinglePilot != primary.Policy.SinglePilot || got.Mission.SinglePilot != primary.Policy.SinglePilot ||
			proof.Usage.Spent != got.Mission.Spent || proof.OwnerChecked != ownerChecks || proof.EachFileChecked != eachFile ||
			proof.Budget != got.Mission.Budget || proof.SourceReview != got.Mission.SourceReview {
			t.Fatal("inconsistent pilot record")
		}
		user.send(path+"/pilot-record?after=cursor", nil, "", 400)
		if evidence != nil {
			evidence.compare(t, proof, audit)
		}
		seen := map[string]bool{}
		for _, effect := range got.Effects {
			if effect.State != "confirmed" || effect.Head != afterID || effect.Artifact != got.Mission.Candidate || effect.Verdict != patch.Verdict || seen[effect.Target] {
				t.Fatal("wrong delivery receipt")
			}
			seen[effect.Target] = true
			if effect.Target == "2-pull-request" || effect.Target == "4-issue" {
				q := core.DeliveryQuery{Reference: effect.Reference}
				var trace core.DeliveryTrace
				receipt := user.send(root+"delivery", q, "", 200)
				if json.Unmarshal(receipt, &trace) != nil || trace.Mission != got.Mission.ID || trace.Snapshot != source ||
					len(trace.Rounds) != len(got.Mission.Repairs)+1 || trace.Spent != got.Mission.Spent || trace.Held != 0 {
					t.Fatal("unmatched delivery")
				}
				last := trace.Rounds[len(trace.Rounds)-1]
				c := last.Change
				if last.Matched != effect.Target || c.Patch.Artifact != patch.Candidate || c.Verification.Artifact != patch.Verdict ||
					c.Patch.Attempt == c.Verification.Attempt || !c.Passed || c.Patch.Request == "" || c.Base != patch.BaseHash ||
					len(last.Steps) != 4 || last.Steps[3].Head != afterID || (ownerChecks && (last.Steps[0].Holdout == nil || !*last.Steps[0].Holdout)) {
					t.Fatal("wrong delivery lineage")
				}
				peerRequest(root+"delivery", q, "", 404)
			}
		}
		for _, k := range []string{"1-branch", "2-pull-request", "3-checks", "4-issue"} {
			if !seen[k] {
				t.Fatal("missing effect", k)
			}
		}
		t.Logf("Retired pool · %d settled assignments and %d simulated microdollars · exact verified patch downloaded over HTTPS", ledger.Settled, ledger.Charged)
		peerRequest(path, nil, "", 404)
		peerView := peerRequest("/v1/overview", nil, "", 200)
		if bytes.Contains(peerView, []byte(id)) || bytes.Contains(peerView, []byte(source)) || bytes.Contains(peerView, []byte(got.Mission.Candidate)) {
			t.Fatal("mission details reached the other customer")
		}
		if split != nil {
			t.Logf("Loopback TLS · 2 API stores, 3 dedicated logins, task and publisher retirement, %d confirmed simulated publication receipts", len(got.Effects))
		} else {
			t.Logf("Loopback TLS · 2 API stores, 2 customers, 3 signed logins, 1 policy change, 1 retired worker login, %d confirmed simulated publication receipts", len(got.Effects))
		}
	}
}
