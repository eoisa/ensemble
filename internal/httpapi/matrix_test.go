package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/workset"
)

func TestMatrixPermissions(t *testing.T) {
	a := setup(t)
	cfg := &config.Config{Demo: true, Origin: origin, Workspaces: []config.Workspace{a.workspace}}
	profile := map[core.Scope]string{a.workspace.Scope: core.Digest([]byte("matrix guest"))}
	h, err := (&Server{Config: cfg, Store: a.store, Evaluators: profile}).Handler(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile("../../web/public/invitation-matrix.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	set, err := workset.Parse(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	const endpoint = "/v1/workspaces/product/corpora"
	const path = "/v1/workspaces/product/missions"
	headers := []string{"Content-Type", "application/x-ndjson", "Idempotency-Key", "matrix-example"}
	invalid := strings.Replace(string(b), `"jobSeconds":30`, `"jobSeconds":181`, 1)
	expect(t, request(h, a.admin, "POST", endpoint, invalid, headers...), 403)
	response := request(h, a.admin, "POST", endpoint, string(b), headers...)
	src := expect(t, response, 200).ID
	if src == "" || !strings.Contains(response.Body.String(), set.Manifest().Digest) {
		t.Fatal("missing source identity")
	}
	newRun := func(ack string) string {
		data, err := json.Marshal(core.NewMission{Goal: "Evaluate every invitation", Mode: core.Evaluation, Snapshot: src, MatrixID: ack})
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	for i, id := range []string{"", set.Manifest().Matrix, set.Manifest().Program, strings.Repeat("a", 64)} {
		expect(t, request(h, a.admin, "POST", path, newRun(id), "Idempotency-Key", fmt.Sprintf("matrix-change-%d", i)), 400)
	}
	data := newRun(set.Manifest().Digest)
	for _, who := range []*http.Cookie{a.user, a.reviewer} {
		expect(t, request(h, who, "POST", path, data), 403)
	}
	expect(t, request(h, a.admin, "POST", path, strings.TrimSuffix(data, "}")+`,"matrixLimits":{"cases":1536}}`), 400)
	id := expect(t, request(h, a.admin, "POST", path, data, "Idempotency-Key", "matrix-launch"), 200).ID
	if id == "" {
		t.Fatal("missing mission")
	}
	for _, msg := range []string{response.Body.String(), request(h, a.user, "GET", "/v1/overview", "").Body.String(), request(h, a.admin, "GET", "/v1/missions/"+id, "").Body.String(), request(h, a.admin, "GET", "/v1/audit", "").Body.String()} {
		if strings.Contains(msg, `"axes"`) || strings.Contains(msg, `"anyOf"`) || strings.Contains(msg, "status ===") {
			t.Fatal("matrix program exposed")
		}
	}
}

func TestSeparatePolicyEngine(t *testing.T) {
	a := setup(t)
	guest := core.Digest([]byte("policy checker"))
	build := func(p *config.Evaluator) http.Handler {
		t.Helper()
		workspace := a.workspace
		workspace.Evaluator = p
		cfg := &config.Config{Demo: true, Origin: origin, Workspaces: []config.Workspace{workspace}}
		h, err := (&Server{Config: cfg, Store: a.store, Evaluators: map[core.Scope]string{a.workspace.Scope: guest}}).Handler(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	script := build(nil)
	policy := build(&config.Evaluator{Engine: workset.PolicyEngine, Digest: guest, Matrix: &workset.MatrixLimits{Cases: 4096, JobSeconds: 60, WorkerSeconds: 960}})
	for _, c := range []*http.Cookie{a.admin, a.user, a.reviewer} {
		view := request(policy, c, "GET", "/v1/overview", "")
		expect(t, view, 200)
		if strings.Contains(view.Body.String(), `"evaluationEngine":"cel-v1"`) != (c == a.admin) {
			t.Fatal("engine selection outside administrator view")
		}
	}
	cel, err := os.ReadFile("../../web/public/private-policy.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	js, err := os.ReadFile("../../web/public/invitation-matrix.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	register := func(h http.Handler, c *http.Cookie, file []byte, code int) string {
		t.Helper()
		return expect(t, request(h, c, "POST", "/v1/workspaces/product/corpora", string(file), "Content-Type", "application/x-ndjson", "Idempotency-Key", core.ID("import")), code).ID
	}
	register(script, a.admin, cel, 403)
	register(policy, a.admin, js, 403)
	register(policy, a.reviewer, cel, 403)
	register(policy, a.user, cel, 403)
	id := register(policy, a.admin, cel, 200)
	src, err := workset.Parse(bytes.NewReader(cel))
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(core.NewMission{Goal: "Review private reads", Mode: core.Evaluation, Snapshot: id, MatrixID: src.Manifest().Digest})
	if err != nil {
		t.Fatal(err)
	}
	const endpoint = "/v1/workspaces/product/missions"
	expect(t, request(script, a.admin, "POST", endpoint, string(body), "Idempotency-Key", "wrong-engine"), 403)
	expect(t, request(policy, a.admin, "POST", endpoint, strings.TrimSuffix(string(body), "}")+`,"evaluationEngine":"cel-v1"}`, "Idempotency-Key", "self-chosen"), 400)
	res := expect(t, request(policy, a.admin, "POST", endpoint, string(body), "Idempotency-Key", "approved-engine"), 200)
	if !core.ValidID(res.ID) {
		t.Fatal("missing mission")
	}
	for _, route := range []string{"/v1/missions/" + res.ID, "/v1/overview", "/v1/audit"} {
		v := request(policy, a.admin, "GET", route, "")
		expect(t, v, 200)
		if strings.Contains(v.Body.String(), "grantEnd") || strings.Contains(v.Body.String(), "anyOf") {
			t.Fatalf("protected policy in %s", route)
		}
	}
}
