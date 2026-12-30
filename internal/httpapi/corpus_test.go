package httpapi

import (
	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/workset"
	"net/http"
	"strings"
	"testing"
)

func TestImportCorpus(t *testing.T) {
	a := setup(t)
	cfg := &config.Config{Demo: true, Origin: origin, Workspaces: []config.Workspace{a.workspace}}
	profiles := map[core.Scope]string{a.workspace.Scope: core.Digest([]byte("test guest"))}
	h, err := (&Server{Config: cfg, Store: a.store, Evaluators: profiles}).Handler(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	const endpoint = "/v1/workspaces/product/corpora"
	var b strings.Builder
	if err = workset.Example(&b, 5, 8); err != nil {
		t.Fatal(err)
	}
	raw := strings.Replace(b.String(), "[1,0,0]", `["hidden-marker",0,0]`, 1)
	headers := []string{"Content-Type", "application/x-ndjson", "Idempotency-Key", "corpus-first"}
	expect(t, request(a.first, a.admin, "POST", endpoint, raw, headers...), 403)
	for _, who := range []*http.Cookie{a.user, a.reviewer} {
		expect(t, request(h, who, "POST", endpoint, raw, headers...), 403)
	}
	expect(t, request(h, a.admin, "POST", endpoint, raw), 400)
	expect(t, request(h, a.admin, "POST", endpoint, raw+"bad", headers...), 400)
	receipt := request(h, a.admin, "POST", endpoint, raw, headers...)
	r := expect(t, receipt, 200)
	if r.ID == "" || !strings.Contains(receipt.Body.String(), `"cases":40`) {
		t.Fatal("missing manifest")
	}
	if r != expect(t, request(h, a.admin, "POST", endpoint, raw, headers...), 200) {
		t.Fatal("non-idempotent")
	}
	expect(t, request(h, a.admin, "POST", endpoint, b.String(), headers...), 409)
	for _, resp := range []string{receipt.Body.String(), request(h, a.admin, "GET", "/v1/audit", "").Body.String(), request(h, a.user, "GET", "/v1/overview", "").Body.String()} {
		if strings.Contains(resp, "hidden-marker") || strings.Contains(resp, "const occupied") {
			t.Fatal("input disclosure")
		}
	}
}
