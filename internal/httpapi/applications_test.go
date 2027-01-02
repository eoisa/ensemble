package httpapi

import (
	"encoding/json"
	"testing"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/terminal"
)

func TestNativeApplication(t *testing.T) {
	a := setup(t)
	a.workspace.Applications = []config.Application{{ID: "owlfred", Full: true}, {ID: "reader"}}
	h, err := (&Server{Config: &config.Config{Demo: true, Origin: origin, Workspaces: []config.Workspace{a.workspace}}, Store: a.store}).Handler(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	a.first = h
	for _, access := range []string{"workflows", "full"} {
		p := link(a, false)
		p.Application = "owlfred"
		p.Access = access
		if parsed, ok := terminal.ParseFragment(p.Fragment()); !ok || parsed != p.Request {
			t.Fatal("fragment did not round-trip")
		}
		code := approve(t, a, p.Request)
		wrong := p
		wrong.Application = "reader"
		expect(t, exchange(h, wrong, code), 401)
		w := exchange(h, p, code)
		expect(t, w, 200)
		var session terminal.Session
		if json.Unmarshal(w.Body.Bytes(), &session) != nil {
			t.Fatal("invalid session")
		}
		expect(t, exchange(h, p, code), 401)
		token := "Bearer " + session.Access
		expect(t, request(h, nil, "GET", "/v1/capabilities", "", "Authorization", token), 200)
		status := 403
		if access == "full" {
			status = 200
		}
		expect(t, request(h, nil, "GET", "/v1/overview", "", "Authorization", token), status)
		expect(t, request(h, nil, "GET", "/v1/workflows", "", "Authorization", token), 200)
		expect(t, request(h, a.admin, "GET", "/v1/workflows", "", "Authorization", token), 401)
		expect(t, request(h, nil, "POST", "/auth/terminal/logout", "{}", "Authorization", token), 200)
		expect(t, request(h, nil, "GET", "/v1/workflows", "", "Authorization", token), 401)
	}
	p := link(a, false)
	p.Application = "reader"
	p.Access = "full"
	expect(t, request(h, a.admin, "POST", "/auth/terminal/approve", termJSON(terminal.Approval{Request: p.Request, Match: p.Match(origin)})), 403)
	p.Application = "unregistered"
	p.Access = "workflows"
	expect(t, request(h, a.admin, "POST", "/auth/terminal/approve", termJSON(terminal.Approval{Request: p.Request, Match: p.Match(origin)})), 403)
}
