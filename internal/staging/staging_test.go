package staging

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"net/netip"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/strictjson"
	"github.com/eoisa/ensemble/internal/workset"
)

func example(t *testing.T) (*config.Config, Plan) {
	t.Helper()
	c, err := config.Read("../../examples/staging/workspace.json")
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open("../../examples/staging/plan.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var p Plan
	if err := strictjson.Decode(f, &p, 128<<10); err != nil {
		t.Fatal(err)
	}
	return c, p
}

func manifest(t *testing.T, c *config.Config, p Plan) map[string]object {
	t.Helper()
	var first, again bytes.Buffer
	if err := Render(&first, c, p); err != nil {
		t.Fatal(err)
	}
	if err := Render(&again, c, p); err != nil || !bytes.Equal(first.Bytes(), again.Bytes()) {
		t.Fatal("unstable rendering")
	}
	for _, s := range []string{"example-issuer-subject", c.Origin, c.OIDC.Issuer, c.OIDC.ClientID, "ENSEMBLE_ADMIN_URL", "envFrom", "hostNetwork", "hostPath", "NodePort", "LoadBalancer", "ACME_FAKE_SECRET", strings.Repeat("a", 64), strings.Repeat("b", 64)} {
		if bytes.Contains(first.Bytes(), []byte(s)) {
			t.Fatal("sensitive content or unexpected exposure", s)
		}
	}
	var list struct {
		Kind, APIVersion string
		Items            []object
	}
	count := 7
	if p.Publisher != nil {
		count += 3
	}
	if json.Unmarshal(first.Bytes(), &list) != nil || list.Kind != "List" || list.APIVersion != "v1" || len(list.Items) != count {
		t.Fatal("invalid resource list")
	}
	got := map[string]object{}
	for _, o := range list.Items {
		meta := o["metadata"].(object)
		key := o["kind"].(string) + "/" + meta["name"].(string)
		if got[key] != nil || meta["namespace"] != p.Namespace {
			t.Fatal("duplicate object or wrong namespace")
		}
		got[key] = o
	}
	return got
}

func at(v any, keys ...string) object {
	for _, k := range keys {
		v = v.(object)[k]
	}
	return v.(object)
}
func row(v object, k string) object { return v[k].([]any)[0].(object) }
func expect(t *testing.T, v object, attrs ...any) {
	t.Helper()
	for i := 0; i < len(attrs); i += 2 {
		name := attrs[i].(string)
		if !reflect.DeepEqual(v[name], attrs[i+1]) {
			t.Fatal("unexpected setting", name, v[name])
		}
	}
}

func TestComponents(t *testing.T) {
	c, p := example(t)
	t.Setenv("ACME_OPENAI_TOKEN", "ACME_FAKE_SECRET")
	items := manifest(t, c, p)
	svc := at(items["Service/ensemble-api"], "spec")
	expect(t, svc, "type", "ClusterIP", "selector", labels(api))
	expect(t, row(svc, "ports"), "targetPort", "http", "port", 7310.0)
	for kind, pool := range map[string]Pool{api: p.API, worker: p.Workers} {
		name := "ensemble-" + kind
		expect(t, items["ServiceAccount/"+name], "automountServiceAccountToken", false)
		d := at(items["Deployment/"+name], "spec")
		expect(t, d, "selector", selector(kind), "replicas", float64(pool.Replicas))
		expect(t, at(d, "template", "metadata"), "labels", labels(kind))
		pod := at(d, "template", "spec")
		expect(t, pod, "enableServiceLinks", false, "automountServiceAccountToken", false, "serviceAccountName", name)
		sec := at(pod, "securityContext")
		expect(t, sec, "runAsNonRoot", true, "runAsUser", 65532.0, "runAsGroup", 65532.0, "fsGroup", 65532.0)
		expect(t, at(sec, "seccompProfile"), "type", "RuntimeDefault")
		proc := row(pod, "containers")
		expect(t, proc, "image", p.Image)
		expect(t, at(proc, "securityContext"), "readOnlyRootFilesystem", true, "allowPrivilegeEscalation", false)
		expect(t, at(proc, "securityContext", "capabilities"), "drop", []any{"ALL"})
		expect(t, at(proc, "resources"), "limits", at(proc, "resources", "requests"))
		expect(t, at(row(pod, "volumes"), "secret"), "secretName", p.ConfigSecret, "defaultMode", float64(0440))
		wanted := []string{"ENSEMBLE_DATABASE_URL", "ACME_OIDC_SECRET"}
		if kind == worker {
			wanted = []string{"ENSEMBLE_DATABASE_URL", "ACME_ANTHROPIC_TOKEN", "ACME_OPENAI_TOKEN"}
		}
		var names []string
		env := map[string]string{}
		for _, v := range proc["env"].([]any) {
			variable := v.(object)
			key := variable["name"].(string)
			if _, ok := env[key]; ok {
				t.Fatal("duplicated environment entry")
			}
			if variable["valueFrom"] != nil {
				expect(t, at(variable, "valueFrom", "secretKeyRef"), "name", pool.Secret, "key", key)
				names = append(names, key)
				env[key] = "fixture"
			} else {
				env[key] = variable["value"].(string)
			}
		}
		if !slices.Equal(names, wanted) {
			t.Fatal("credentials crossed roles", kind, names)
		}
		env["ENSEMBLE_DATABASE_URL"] = dsn(p, pool)
		command := proc["args"].([]any)[0].(string)
		get := func(key string) string { return env[key] }
		if err := Check(c, command, env[Environment], get); err != nil {
			t.Fatal(err)
		}
		net := at(items["NetworkPolicy/"+name], "spec")
		expect(t, net, "podSelector", selector(kind), "policyTypes", []any{"Ingress", "Egress"})
		if kind == api {
			if command != "serve" || len(pod["volumes"].([]any)) != 1 || Check(c, "probe", env[Environment], get) != nil {
				t.Fatal("API isolation")
			}
			expect(t, at(proc, "readinessProbe", "exec"), "command", []any{"/ensemble", "probe"})
			peers := row(net, "ingress")["from"].([]any)
			if len(peers) != 1 {
				t.Fatal("gateway selectors must be conjunctive")
			}
			expect(t, at(peers[0], "podSelector", "matchLabels"), appKey, p.Gateway.Application)
			expect(t, at(peers[0], "namespaceSelector", "matchLabels"), "kubernetes.io/metadata.name", p.Gateway.Namespace)
		} else {
			if command != "worker" || proc["ports"] != nil || net["ingress"] != nil || len(pod["volumes"].([]any)) != 2 {
				t.Fatal("worker isolation")
			}
			expect(t, at(pod["volumes"].([]any)[1], "persistentVolumeClaim"), "claimName", p.CheckersClaim, "readOnly", true)
		}
		for _, v := range proc["volumeMounts"].([]any) {
			expect(t, at(v), "readOnly", true)
		}
		rules := net["egress"].([]any)
		want := p.Identity
		if kind == worker {
			want = p.Providers
		}
		if len(rules) != 3 {
			t.Fatal("unexpected egress count")
		}
		for i, cidrs := range [][]netip.Prefix{p.DNS, p.Database.Addresses, want} {
			r := rules[i].(object)
			peers := r["to"].([]any)
			if len(peers) != len(cidrs) {
				t.Fatal("target count")
			}
			for j, x := range peers {
				expect(t, at(x, "ipBlock"), "cidr", cidrs[j].String())
			}
			expect(t, row(r, "ports"), "port", []float64{53, float64(p.Database.Port), 443}[i])
		}
	}
}

func dsn(p Plan, pool Pool) string {
	return fmt.Sprintf("host=%s dbname=%s user=%s port=%d sslmode=verify-full pool_max_conns=%d password=SYNTHETIC", p.Database.Host, p.Database.Name, pool.Login, p.Database.Port, pool.Connections)
}

func TestStageRejections(t *testing.T) {
	for name, change := range map[string]func(*config.Config, *Plan){
		"demo":              func(c *config.Config, _ *Plan) { c.Demo = true },
		"multiple spaces":   func(c *config.Config, _ *Plan) { c.Workspaces = append(c.Workspaces, c.Workspaces[0]) },
		"tenant":            func(_ *config.Config, p *Plan) { p.Tenant = "other" },
		"space":             func(_ *config.Config, p *Plan) { p.Space = "other" },
		"default":           func(_ *config.Config, p *Plan) { p.Namespace = "default" },
		"system":            func(_ *config.Config, p *Plan) { p.Namespace = "kube-system" },
		"gateway":           func(_ *config.Config, p *Plan) { p.Gateway.Namespace = p.Namespace },
		"tag":               func(_ *config.Config, p *Plan) { p.Image = "registry.example.org/product/ensemble:latest" },
		"registry":          func(_ *config.Config, p *Plan) { p.Image = strings.Replace(p.Image, "registry.example.org/", "", 1) },
		"digest":            func(_ *config.Config, p *Plan) { p.Image += "a" },
		"privileged pool":   func(_ *config.Config, p *Plan) { p.Workers.Login = "ensemble_admin" },
		"shared pool":       func(_ *config.Config, p *Plan) { p.API.Login = p.Workers.Login },
		"shared secret":     func(_ *config.Config, p *Plan) { p.API.Secret = p.Workers.Secret },
		"config secret":     func(_ *config.Config, p *Plan) { p.ConfigSecret = p.API.Secret },
		"slots":             func(_ *config.Config, p *Plan) { p.API.Slots = 1 },
		"workers":           func(_ *config.Config, p *Plan) { p.Workers.Slots++ },
		"replicas":          func(_ *config.Config, p *Plan) { p.Workers.Replicas = 0 },
		"workers memory":    func(_ *config.Config, p *Plan) { p.Workers.Memory = -1 },
		"api cpu":           func(_ *config.Config, p *Plan) { p.API.CPU = 0 },
		"connection budget": func(_ *config.Config, p *Plan) { p.Database.Connections-- },
		"db host":           func(_ *config.Config, p *Plan) { p.Database.Host = "first,second" },
		"db addresses":      func(_ *config.Config, p *Plan) { p.Database.Addresses = nil },
		"wildcard":          func(_ *config.Config, p *Plan) { p.DNS[0] = netip.MustParsePrefix("0.0.0.0/0") },
		"host bits":         func(_ *config.Config, p *Plan) { p.DNS[0] = netip.MustParsePrefix("192.0.2.2/24") },
		"identity":          func(_ *config.Config, p *Plan) { p.Identity = nil },
		"providers":         func(_ *config.Config, p *Plan) { p.Providers = nil },
		"duplicate":         func(_ *config.Config, p *Plan) { p.Providers[0] = p.Providers[1] },
		"link local":        func(_ *config.Config, p *Plan) { p.Providers[0] = netip.MustParsePrefix("169.254.169.254/32") },
		"missing claim":     func(_ *config.Config, p *Plan) { p.CheckersClaim = "" },
		"wrong module": func(c *config.Config, _ *Plan) {
			c.Workspaces[0].Sandbox.Module = "/run/ensemble/checks/../config/config.json"
		},
		"wrong snapshot": func(c *config.Config, _ *Plan) { c.Workspaces[0].Sandbox.Snapshot = "" },
		"publication": func(c *config.Config, _ *Plan) {
			c.Workspaces[0].GitHub = &config.GitHub{TrustedCI: true, Key: "ACME_GITHUB", Snapshot: "src_example", Files: []string{"src/invite.js"}}
		},
		"credentials":      func(c *config.Config, _ *Plan) { c.OIDC.Secret = "ACME_OPENAI_TOKEN" },
		"voice":            func(c *config.Config, _ *Plan) { c.Workspaces[0].Voice = true },
		"proxy":            func(c *config.Config, _ *Plan) { c.OIDC.Secret = "HTTPS_PROXY" },
		"pool override":    func(c *config.Config, _ *Plan) { c.OIDC.Secret = "PGHOST" },
		"command override": func(c *config.Config, _ *Plan) { c.OIDC.Secret = "ENSEMBLE_ADMIN_URL" },
	} {
		t.Run(name, func(t *testing.T) {
			c, p := example(t)
			change(c, &p)
			var out bytes.Buffer
			if Render(&out, c, p) == nil || out.Len() != 0 {
				t.Fatal("unsafe or partial list")
			}
		})
	}
}

func TestStageCapabilities(t *testing.T) {
	c, p := example(t)
	w := &c.Workspaces[0]
	w.Routes = nil
	w.Evaluator = &config.Evaluator{Module: w.Sandbox.Module, Digest: w.Sandbox.Digest}
	w.Sandbox = nil
	if err := p.validate(c); err == nil {
		t.Fatal("provider egress for offline assessor")
	}
	p.Providers = nil
	p.DNS = append(p.DNS, netip.MustParsePrefix("2001:db8::53/128"))
	data := manifest(t, c, p)
	if len(at(data["NetworkPolicy/ensemble-worker"], "spec")["egress"].([]any)) != 2 {
		t.Fatal("unnecessary worker egress")
	}
	c, p = example(t)
	w = &c.Workspaces[0]
	w.GitHub = &config.GitHub{TrustedCI: true, Key: "ACME_GITHUB", Snapshot: w.Sandbox.Snapshot, Files: []string{"src/invite.js"}, Checks: map[string]int64{"tests": 1}, Base: "main", Repository: "acme/delivery", BotID: 1, App: 2, Installation: 3, RepoID: 4, Issue: 5, IssueID: 6}
	t.Setenv(w.GitHub.Key, "ACME_FAKE_SECRET")
	items := manifest(t, c, p)
	for _, role := range []string{"api", "worker"} {
		b, err := json.Marshal(items["Deployment/ensemble-"+role])
		if err != nil || bytes.Contains(b, []byte(w.GitHub.Key)) != (role == "worker") {
			t.Fatal("worker-only GitHub credential")
		}
	}
}

func TestStagePins(t *testing.T) {
	c, p := example(t)
	pool := p.Workers
	raw := p.binding(c.Installation()[0].Digest, worker, pool)
	db := dsn(p, pool)
	env := map[string]string{"ENSEMBLE_WORKERS": strconv.Itoa(pool.Slots), "ENSEMBLE_DATABASE_URL": db, "ENSEMBLE_POOL_LOGIN": pool.Login, "ACME_OPENAI_TOKEN": "SYNTHETIC", "ACME_ANTHROPIC_TOKEN": "SYNTHETIC"}
	check := func(cmd, pin string, changes map[string]string) error {
		e := maps.Clone(env)
		maps.Copy(e, changes)
		err := Check(c, cmd, pin, func(k string) string { return e[k] })
		if err != nil && strings.Contains(err.Error(), "SYNTHETIC") {
			t.Fatal("credential included in error")
		}
		return err
	}
	if err := check("worker", raw, nil); err != nil {
		t.Fatal(err)
	}
	for i, bad := range []string{"", "invalid,SYNTHETIC", db + " user=other", db + " dbname=other", db + " host=other.example.org", db + " port=2200", db + " sslmode=disable", db + " sslmode=require", db + " host=" + p.Database.Host + ",another.example.org", db + " pool_max_conns=12", db + " pool_min_conns=20", db + " pool_min_idle_conns=20"} {
		if check("worker", raw, map[string]string{"ENSEMBLE_DATABASE_URL": bad}) == nil {
			t.Fatalf("database substitution %d", i)
		}
	}
	for k, v := range map[string]string{"ENSEMBLE_API_ONLY": "true", "ENSEMBLE_LISTEN": "127.0.0.1:7310", "ENSEMBLE_POOL_LOGIN": p.API.Login, "ENSEMBLE_ADMIN_URL": "SYNTHETIC", "ACME_OIDC_SECRET": "SYNTHETIC", "ACME_OPENAI_TOKEN": "", "ENSEMBLE_WORKERS": "7", "ENSEMBLE_DEVICE_SOCKET": "/tmp/test", "ENSEMBLE_NATS_URL": "SYNTHETIC"} {
		if check("worker", raw, map[string]string{k: v}) == nil {
			t.Fatalf("accepted environment drift %s", k)
		}
	}
	for _, bad := range []string{"", raw + raw, `{"policy":"SYNTHETIC",` + raw[1:], p.binding(c.Installation()[0].Digest, "other", pool)} {
		if check("worker", bad, nil) == nil {
			t.Fatal("accepted invalid binding")
		}
	}
	for _, bad := range []string{"serve", "probe", "sync"} {
		if check(bad, raw, nil) == nil {
			t.Fatal("accepted other component")
		}
	}
	c.Workspaces[0].Accounts[0].Subject = "someone-else"
	if check("worker", raw, nil) == nil {
		t.Fatal("policy substitution")
	}
}

func TestAnalysisMount(t *testing.T) {
	c, p := example(t)
	w := &c.Workspaces[0]
	w.Tools = []config.Tool{config.ActivationExample(w.Sandbox.Module, w.Sandbox.Digest)}
	w.Sandbox = nil
	data := manifest(t, c, p)
	for _, role := range []string{"worker", "api"} {
		b, err := json.Marshal(data["Deployment/ensemble-"+role])
		if err != nil || bytes.Contains(b, []byte(checksDir)) != (role == "worker") || bytes.Contains(b, []byte(p.CheckersClaim)) != (role == "worker") {
			t.Fatal("wrong analysis mount", role, err)
		}
	}
	w.Tools[0].Program = "/tmp/unmounted.wasm"
	if p.validate(c) == nil {
		t.Fatal("unmounted program accepted")
	}
	w.Tools[0].Program = checksDir + "/activation.wasm"
	p.CheckersClaim = ""
	if p.validate(c) == nil {
		t.Fatal("missing analysis volume")
	}
}

func TestMatrixBinding(t *testing.T) {
	c, p := example(t)
	invalid := func() {
		t.Helper()
		var b bytes.Buffer
		if err := Render(&b, c, p); err == nil || b.Len() > 0 {
			t.Fatal("unreviewed evaluator settings rendered")
		}
	}
	c.Workspaces[0].Sandbox = nil
	p.CheckersClaim = ""
	p.Workers.MatrixThreads = 2
	invalid()
	limits := &workset.MatrixLimits{Cases: 4096, JobSeconds: 60, WorkerSeconds: 960}
	c.Workspaces[0].Evaluator = &config.Evaluator{Engine: workset.PolicyEngine, Digest: strings.Repeat("c", 64), Matrix: limits}
	for _, n := range []int{0, -1, 513} {
		p.Workers.MatrixThreads = n
		invalid()
	}
	p.Workers.MatrixThreads = 2
	p.API.MatrixThreads = 1
	invalid()
	p.API.MatrixThreads = 0
	p.CheckersClaim = "unused"
	invalid()
	p.CheckersClaim = ""
	items := manifest(t, c, p)
	for kind, pool := range map[string]Pool{worker: p.Workers, api: p.API} {
		pod := at(items["Deployment/ensemble-"+kind], "spec", "template", "spec")
		if len(pod["volumes"].([]any)) != 1 {
			t.Fatal("unneeded evaluator volume")
		}
		env := map[string]string{}
		for _, raw := range row(pod, "containers")["env"].([]any) {
			v := raw.(object)
			name := v["name"].(string)
			if value, ok := v["value"].(string); ok {
				env[name] = value
			} else {
				env[name] = "SYNTHETIC"
			}
		}
		env["ENSEMBLE_DATABASE_URL"] = dsn(p, pool)
		command := "worker"
		want := "2"
		if kind == api {
			command = "serve"
			want = ""
		}
		if env["ENSEMBLE_MATRIX_CHILD_THREADS"] != want {
			t.Fatal("wrong matrix configuration")
		}
		check := func() error { return Check(c, command, env[Environment], func(k string) string { return env[k] }) }
		if err := check(); err != nil {
			t.Fatal(kind, err)
		}
		for _, bad := range []string{"", "0", "1", "02", "3", "513"} {
			if bad == want {
				continue
			}
			env["ENSEMBLE_MATRIX_CHILD_THREADS"] = bad
			if check() == nil {
				t.Fatal("accepted changed process limit", kind, bad)
			}
		}
		env["ENSEMBLE_MATRIX_CHILD_THREADS"] = want
		env["ENSEMBLE_DEVICE_CHECKER"] = "/different"
		if check() == nil {
			t.Fatal("unexpected checker override")
		}
	}
	p.CheckersClaim = "approved"
	e := c.Workspaces[0].Evaluator
	e.Engine = ""
	e.Module = checksDir + "/checker.wasm"
	manifest(t, c, p)
	e.Matrix = nil
	invalid()
}

func TestWidePolicyBinding(t *testing.T) {
	c, p := example(t)
	w := &c.Workspaces[0]
	routes := w.Routes
	w.Sandbox, w.Routes = nil, nil
	w.Policy.MaxWorkers, w.Policy.AllowLarge = 26000, true
	w.Evaluator = &config.Evaluator{Engine: workset.PolicyEngine, Digest: strings.Repeat("c", 64), Matrix: &workset.MatrixLimits{Cases: 4096, JobSeconds: 60, WorkerSeconds: 960}}
	p.Providers = nil
	p.CheckersClaim = ""
	p.Workers.Replicas, p.Workers.Slots, p.Workers.MatrixThreads = 20, 1300, 1
	p.Database.Connections = p.API.Connections*p.API.Replicas + p.Workers.Connections*p.Workers.Replicas
	_ = manifest(t, c, p)
	env := map[string]string{"ENSEMBLE_MATRIX_CHILD_THREADS": "1", "ENSEMBLE_WORKERS": "1300", "ENSEMBLE_POOL_LOGIN": p.Workers.Login, "ENSEMBLE_DATABASE_URL": dsn(p, p.Workers)}
	check := func() error {
		raw := p.binding(c.Installation()[0].Digest, worker, p.Workers)
		return Check(c, "worker", raw, func(k string) string { return env[k] })
	}
	if err := check(); err != nil {
		t.Fatal(err)
	}
	env["ENSEMBLE_WORKERS"] = "1301"
	if err := check(); err == nil {
		t.Fatal("worker exceeded reviewed allocation")
	}
	env["ENSEMBLE_WORKERS"] = "1300"
	invalid := func() {
		t.Helper()
		var out bytes.Buffer
		if err := Render(&out, c, p); err == nil || out.Len() != 0 {
			t.Fatal("rendered a forbidden wide worker")
		}
	}
	p.Workers.Replicas++
	invalid()
	p.Workers.Replicas = 1
	p.Workers.MatrixThreads = 2
	env["ENSEMBLE_MATRIX_CHILD_THREADS"] = "2"
	invalid()
	if err := check(); err == nil {
		t.Fatal("worker exceeded single-thread scope")
	}
	p.Workers.MatrixThreads = 1
	env["ENSEMBLE_MATRIX_CHILD_THREADS"] = "1"
	w.Routes = routes
	invalid()
	if err := check(); err == nil {
		t.Fatal("wide checker had paid routes")
	}
	w.Routes = nil
	p.Workers.Slots = 4097
	env["ENSEMBLE_WORKERS"] = "4097"
	invalid()
	if err := check(); err == nil {
		t.Fatal("too many policy slots")
	}
}

func TestDedicatedNodePlacement(t *testing.T) {
	c, p := example(t)
	if !p.DedicatedNodes {
		t.Fatal("the admission exercise must cover reserved nodes")
	}
	strict := manifest(t, c, p)
	mode := p
	mode.DedicatedNodes = false
	ordinary := manifest(t, c, mode)
	seen := map[string]bool{}
	for _, kind := range []string{api, worker} {
		name := "Deployment/ensemble-" + kind
		pool := p.nodePool(kind)
		if !label.MatchString(pool) || seen[pool] {
			t.Fatal("invalid or shared label", pool)
		}
		seen[pool] = true
		pod := at(strict[name], "spec", "template", "spec")
		expect(t, pod, "nodeSelector", object{"kubernetes.io/os": "linux", placementKey: pool},
			"tolerations", []any{object{"key": placementKey, "operator": "Equal", "effect": "NoSchedule", "value": pool}})
		without := at(ordinary[name], "spec", "template", "spec")
		expect(t, without, "nodeSelector", object{"kubernetes.io/os": "linux"})
		if _, ok := without["tolerations"]; ok {
			t.Fatal("unreserved workload gained a toleration")
		}
		delete(pod, "tolerations")
		delete(at(pod, "nodeSelector"), placementKey)
		for _, change := range []func(*Plan){
			func(x *Plan) { x.Namespace += "2" }, func(x *Plan) { x.Space += "2" }, func(x *Plan) { x.Tenant += "2" },
		} {
			next := p
			change(&next)
			if next.nodePool(kind) == pool {
				t.Fatal("stale placement reused")
			}
		}
		next := p
		next.Image = "new"
		next.API.Replicas++
		next.ConfigSecret = "rotated"
		if next.nodePool(kind) != pool {
			t.Fatal("rollout changed node ownership")
		}
	}
	if !reflect.DeepEqual(strict, ordinary) {
		t.Fatal("unrelated change in placement templates")
	}
}
