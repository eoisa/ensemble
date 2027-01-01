package staging

import (
	"bytes"
	"encoding/json"
	"maps"
	"net/netip"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/strictjson"
)

func splitExample(t *testing.T) (*config.Config, Plan) {
	t.Helper()
	const base = "../../examples/staging/publication/"
	c, err := config.Read(base + "workspace.json")
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(base + "plan.json")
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

func TestPublisherIsolation(t *testing.T) {
	c, p := splitExample(t)
	list := manifest(t, c, p)
	w := c.Workspaces[0]
	keys := []string{c.OIDC.Secret, "ACME_ANTHROPIC_TOKEN", "ACME_OPENAI_TOKEN", w.GitHub.Key}
	nodes := map[string]bool{}
	for kind, pool := range map[string]Pool{api: p.API, worker: p.Workers, publisher: *p.Publisher} {
		name := "ensemble-" + kind
		d := list["Deployment/"+name]
		pod := at(d, "spec", "template", "spec")
		expect(t, pod, "serviceAccountName", name, "automountServiceAccountToken", false)
		expect(t, list["ServiceAccount/"+name], "automountServiceAccountToken", false)
		node := at(pod, "nodeSelector")[placementKey].(string)
		if nodes[node] || node != p.nodePool(kind) {
			t.Fatal("overlapping or unexpected node", kind)
		}
		nodes[node] = true
		proc := row(pod, "containers")
		env := map[string]string{}
		for _, v := range proc["env"].([]any) {
			entry := v.(object)
			k := entry["name"].(string)
			if _, exists := env[k]; exists {
				t.Fatal("duplicate setting", k)
			}
			if entry["valueFrom"] != nil {
				expect(t, at(entry, "valueFrom", "secretKeyRef"), "name", pool.Secret, "key", k)
				env[k] = "fixture"
				if k != "ENSEMBLE_DATABASE_URL" && !slices.Contains(keys, k) {
					t.Fatal("unexpected credential reference", kind, k)
				}
			} else {
				env[k] = entry["value"].(string)
			}
		}
		env["ENSEMBLE_DATABASE_URL"] = dsn(p, pool)
		command := proc["args"].([]any)[0].(string)
		check := func(e map[string]string) error {
			return Check(c, command, e[Environment], func(k string) string { return e[k] })
		}
		if err := check(env); err != nil {
			t.Fatal(kind, err)
		}
		for i, key := range keys {
			want := (i == 0 && kind == api) || ((i == 1 || i == 2) && kind == worker) || (i == 3 && kind == publisher)
			if (env[key] != "") != want {
				t.Fatal("credential crossed roles", kind, key)
			}
			changed := maps.Clone(env)
			if want {
				delete(changed, key)
			} else {
				changed[key] = "unexpected"
			}
			if check(changed) == nil {
				t.Fatal("accepted incorrect credentials", kind, key)
			}
		}
		altered := maps.Clone(env)
		other := p.Workers
		if kind == worker {
			other = *p.Publisher
		}
		altered["ENSEMBLE_POOL_LOGIN"] = other.Login
		altered["ENSEMBLE_DATABASE_URL"] = dsn(p, other)
		altered[Environment] = p.binding(c.Installation()[0].Digest, kind, other)
		altered["ENSEMBLE_WORKERS"] = strconv.Itoa(other.Slots)
		if check(altered) == nil {
			t.Fatal("accepted wrong database role", kind)
		}
		net := at(list["NetworkPolicy/"+name], "spec")
		data, _ := json.Marshal(net)
		for role, addresses := range map[string][]netip.Prefix{api: p.Identity, worker: p.Providers, publisher: p.Publication} {
			for _, address := range addresses {
				if strings.Contains(string(data), address.String()) != (role == kind) {
					t.Fatal("route crossed roles", role, kind)
				}
			}
		}
		volumes := pod["volumes"].([]any)
		mounts := proc["volumeMounts"].([]any)
		if kind == api {
			if len(volumes) != 1 || len(mounts) != 1 {
				t.Fatal("API received checker material")
			}
			continue
		}
		claim := p.CheckersClaim
		s := w.Sandbox
		want := []string{s.Module, s.Function.File}
		if kind == publisher {
			claim = p.OwnerChecksClaim
			want = append(want, s.Function.Holdout.File)
		}
		if len(volumes) != 2 || len(mounts) != 1+len(want) {
			t.Fatal("unexpected checker exposure", kind)
		}
		expect(t, at(volumes[1], "persistentVolumeClaim"), "claimName", claim, "readOnly", true)
		var found []string
		for _, m := range mounts[1:] {
			mount := m.(object)
			file := mount["mountPath"].(string)
			expect(t, mount, "name", "checks", "readOnly", true, "subPath", path.Base(file))
			found = append(found, file)
		}
		slices.Sort(found)
		slices.Sort(want)
		if !slices.Equal(found, want) {
			t.Fatal("wrong files visible", kind, found)
		}
	}
	c.Workspaces[0].Sandbox.Function.Holdout = nil
	p.OwnerChecksClaim = ""
	pub := at(manifest(t, c, p)["Deployment/ensemble-publisher"], "spec", "template", "spec")
	if len(pub["volumes"].([]any)) != 1 || len(row(pub, "containers")["volumeMounts"].([]any)) != 1 {
		t.Fatal("unnecessary publication mount")
	}
}

func TestPublisherPlanRejections(t *testing.T) {
	for label, edit := range map[string]func(*config.Workspace, *Plan){
		"login mismatch": func(w *config.Workspace, p *Plan) { p.Publisher.Login = "ensemble_pool_other" },
		"duplicate login": func(w *config.Workspace, p *Plan) {
			p.Publisher.Login = p.API.Login
			w.ProcessLogins.Publisher = p.API.Login
		},
		"wrong tasks":          func(w *config.Workspace, p *Plan) { p.Workers.Login = "ensemble_pool_other" },
		"no binding":           func(w *config.Workspace, p *Plan) { w.ProcessLogins = nil },
		"no pool":              func(w *config.Workspace, p *Plan) { p.Publisher = nil },
		"no provider":          func(w *config.Workspace, p *Plan) { p.Providers = nil },
		"no GitHub":            func(w *config.Workspace, p *Plan) { w.GitHub = nil },
		"no publication":       func(w *config.Workspace, p *Plan) { p.Publication = nil },
		"no claim":             func(w *config.Workspace, p *Plan) { p.OwnerChecksClaim = "" },
		"shared claim":         func(w *config.Workspace, p *Plan) { p.OwnerChecksClaim = p.CheckersClaim },
		"unnecessary claim":    func(w *config.Workspace, p *Plan) { w.Sandbox.Function.Holdout = nil },
		"shared secret":        func(w *config.Workspace, p *Plan) { p.Publisher.Secret = p.Workers.Secret },
		"shared policy secret": func(w *config.Workspace, p *Plan) { p.Publisher.Secret = p.ConfigSecret },
		"overlapping routes": func(w *config.Workspace, p *Plan) {
			p.Publication = []netip.Prefix{netip.MustParsePrefix("203.0.113.0/24")}
		},
		"identity route":    func(w *config.Workspace, p *Plan) { p.Publication = p.Identity },
		"database route":    func(w *config.Workspace, p *Plan) { p.Database.Addresses = p.Publication; p.Database.Port = 443 },
		"connection budget": func(w *config.Workspace, p *Plan) { p.Database.Connections-- },
		"thread count":      func(w *config.Workspace, p *Plan) { p.Publisher.MatrixThreads = 1 },
		"deployment slots":  func(w *config.Workspace, p *Plan) { p.Publisher.Slots++ },
		"no slots":          func(w *config.Workspace, p *Plan) { p.Publisher.Slots = 0 },
	} {
		t.Run(label, func(t *testing.T) {
			c, p := splitExample(t)
			edit(&c.Workspaces[0], &p)
			var b bytes.Buffer
			if Render(&b, c, p) == nil || b.Len() != 0 {
				t.Fatal("accepted invalid staging plan")
			}
		})
	}
}
