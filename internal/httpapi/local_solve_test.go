package httpapi

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
)

func TestLocalSolvePinsAndRollback(t *testing.T) {
	a := setup(t)
	cfg := &config.Config{Demo: true, Origin: origin, Workspaces: []config.Workspace{a.workspace}}
	profile := core.DeviceBinding(strings.Repeat("a", 64))
	handler := func(binding string) http.Handler {
		h, err := (&Server{Config: cfg, Store: a.store, DeviceBinding: binding}).Handler(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	h := handler(profile)
	raw, err := os.ReadFile("../../examples/setup.json")
	if err != nil {
		t.Fatal(err)
	}
	raw = []byte(strings.Replace(string(raw), "setup-v1", strings.Repeat("e", 40), 1))
	path := "/v1/workspaces/product/local-solves"
	view := a.workspace.Scope.Tenant + "/product/alex/admin"
	input := localSolve{Source: raw, Goal: "Improve onboarding.", Binding: profile, SHA256: core.Digest(raw)}
	encode := func(in localSolve) string {
		b, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	post := func(handler http.Handler, actor *http.Cookie, in localSolve, v, device string, want int) core.Receipt {
		t.Helper()
		return expect(t, request(handler, actor, "POST", path, encode(in), "Idempotency-Key", "one_solve", "X-Ensemble-View", v, "X-Ensemble-Device", device), want)
	}
	counts := func() (int, int) {
		var o struct {
			Sources  []json.RawMessage `json:"sources"`
			Missions []core.Mission    `json:"missions"`
		}
		w := request(h, a.admin, "GET", "/v1/overview", "")
		expect(t, w, 200)
		if err := json.Unmarshal(w.Body.Bytes(), &o); err != nil {
			t.Fatal(err)
		}
		return len(o.Sources), len(o.Missions)
	}
	ns, nm := counts()
	expect(t, request(h, a.admin, "POST", path, encode(input), "X-Ensemble-Device", profile), 409)
	expect(t, request(h, a.admin, "POST", path, encode(input), "X-Ensemble-View", view), 409)
	post(h, a.admin, input, view, "other", 409)
	post(h, a.admin, input, view+"other", profile, 409)
	post(h, a.user, input, view, profile, 409)
	post(h, a.user, input, a.workspace.Scope.Tenant+"/product/sam/member", profile, 403)
	post(a.first, a.admin, input, view, profile, 409)
	bad := input
	bad.Goal = ""
	post(h, a.admin, bad, view, profile, 400)
	bad = input
	bad.Source = append(append([]byte(nil), raw...), ' ')
	post(h, a.admin, bad, view, profile, 400)
	for _, changed := range []string{`{"base":"other"}`, strings.Replace(string(raw), `"brief"`, `"extra":true,"brief"`, 1), strings.Replace(string(raw), `"brief"`, `"brief":"a","brief"`, 1)} {
		bad = input
		bad.Source = []byte(changed)
		bad.SHA256 = core.Digest(bad.Source)
		post(h, a.admin, bad, view, profile, 400)
	}
	if s, m := counts(); s != ns || m != nm {
		t.Fatalf("denied requests persisted sources or missions %d %d", s, m)
	}
	one := post(h, a.admin, input, view, profile, 200)
	if again := post(h, a.admin, input, view, profile, 200); again != one {
		t.Fatal("duplicate launch", again)
	}
	post(handler("replacement"), a.admin, input, view, profile, 409)
	post(handler("replacement"), a.admin, input, view, "replacement", 409)
	bad = input
	bad.Goal = "A different task"
	post(h, a.admin, bad, view, profile, 409)
	if s, m := counts(); s != ns+1 || m != nm+1 {
		t.Fatalf("duplicate records %d %d", s, m)
	}
	w := request(h, a.admin, "GET", "/v1/missions/"+one.ID, "")
	expect(t, w, 200)
	var d core.Detail
	if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	m := d.Mission
	if m.Owner != "alex" || m.Goal != input.Goal || m.Mode != core.Local || m.Publish || m.LocalModel != core.DeviceModel || m.Binding != profile || !m.TeamOnly || !m.Forum || len(m.Follow) > 0 || len(m.Tools) > 0 || !strings.HasPrefix(m.Snapshot, "src_") {
		t.Fatal("unexpected authority", m)
	}
}
