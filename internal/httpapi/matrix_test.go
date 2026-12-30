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
