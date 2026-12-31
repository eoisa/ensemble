package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/workset"
)

func TestChoiceHTTPAuthorizesEachOffer(t *testing.T) {
	a := setup(t)
	cfg := &config.Config{Demo: true, Origin: origin, Workspaces: []config.Workspace{a.workspace}}
	profiles := map[core.Scope]string{a.workspace.Scope: core.Digest([]byte("guest"))}
	server := func(binding string) http.Handler {
		h, err := (&Server{Config: cfg, Store: a.store, Evaluators: profiles, DeviceBinding: binding}).Handler(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	device := core.DeviceBinding(core.Digest([]byte("local checker")))
	h := server(device)
	const endpoint = "/v1/workspaces/product/missions"
	in := core.NewMission{Mode: core.Evaluation, Goal: "Inspect these checks."}
	body := func() string {
		b, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	var b bytes.Buffer
	if err := workset.Example(&b, 5, 8); err != nil {
		t.Fatal(err)
	}
	matrix, err := os.ReadFile("../../web/public/invitation-matrix.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{strings.Replace(b.String(), "[1,0,0]", `["private-marker",0,0]`, 1), string(matrix)} {
		set, err := workset.Parse(strings.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		r := expect(t, request(h, a.admin, "POST", "/v1/workspaces/product/corpora", data, "Content-Type", "application/x-ndjson"), 200)
		in.EvaluationOffers = append(in.EvaluationOffers, core.EvaluationOffer{Source: r.ID, Digest: set.Manifest().Digest})
	}
	for _, who := range []*http.Cookie{a.user, a.reviewer} {
		expect(t, request(h, who, "POST", endpoint, body()), 403)
	}
	expect(t, request(server(""), a.admin, "POST", endpoint, body()), 403)
	expect(t, request(h, a.admin, "POST", endpoint, strings.Replace(body(), "{", `{"choiceBinding":"injected",`, 1)), 400)
	saved := in.EvaluationOffers[1]
	in.EvaluationOffers[1].Digest = core.Digest([]byte("incorrect"))
	expect(t, request(h, a.admin, "POST", endpoint, body()), 403)
	in.EvaluationOffers[1] = saved
	in.EvaluationOffers[1].Description = "Check membership and expired invitations."
	headers := []string{"Idempotency-Key", "begin-selection"}
	start := expect(t, request(h, a.admin, "POST", endpoint, body(), headers...), 200)
	if start.ID == "" || expect(t, request(h, a.admin, "POST", endpoint, body(), headers...), 200) != start {
		t.Fatal("unstable launch")
	}
	in.EvaluationOffers[1].Description = "Something else."
	expect(t, request(h, a.admin, "POST", endpoint, body(), headers...), 409)
	w := request(h, a.admin, "GET", "/v1/missions/"+start.ID, "")
	expect(t, w, 200)
	var d struct {
		Mission core.Mission `json:"mission"`
	}
	if json.Unmarshal(w.Body.Bytes(), &d) != nil || !d.Mission.ChoosingEvaluation() || d.Mission.Corpus != nil || d.Mission.EvaluationChoice.Binding != device ||
		d.Mission.EvaluationChoice.Options[1].Description != "Check membership and expired invitations." ||
		d.Mission.EvaluationChoice.Options[1].Profile.Matrix == "" {
		t.Fatal("missing sealed options")
	}
	for _, page := range []string{w.Body.String(), request(h, a.user, "GET", "/v1/overview", "").Body.String(), request(h, a.admin, "GET", "/v1/audit", "").Body.String()} {
		if strings.Contains(page, "private-marker") || strings.Contains(page, "const occupied") || strings.Contains(page, "function mayJoin") {
			t.Fatal("disclosed protected inputs")
		}
	}
}
