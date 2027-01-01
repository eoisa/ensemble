package httpapi

import (
	"crypto/subtle"
	"net/http"
	"strings"
	"time"

	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/terminal"
	"golang.org/x/oauth2"
)

func (a *identities) account(p core.Principal) (viewer, bool) {
	workspace := a.config.Workspace(p.Scope)
	if workspace != nil {
		for _, v := range workspace.Accounts {
			if v.ID == p.User && !v.Disabled && v.Role != "service" {
				return viewer{p: p, role: v.Role, binding: a.binding(v)}, true
			}
		}
	}
	return viewer{}, false
}

// Terminal credentials have a fixed route allowlist. New actions are closed
// unless explicitly added, even if the linked browser has administrator rights.
func (v viewer) terminalRoute(r *http.Request) bool {
	switch r.Pattern {
	case "POST /v1/workspaces/{space}/thread-readers", "POST /v1/workspaces/{space}/thread-inspections", "POST /v1/workspaces/{space}/inspection-log", "POST /v1/workspaces/{space}/inspection-record":
		return v.role == "admin"
	case "GET /v1/missions/{id}/{collection}":
		switch r.PathValue("collection") {
		case "account-usage", "github-record", "pilot-record":
			return v.role == "admin"
		case "forum-traffic":
			return v.role == "admin" || v.role == "security"
		case "forecast", "pace", "activity", "executors", "recall", "intervals", "mismatches", "tasks", "expenses", "messages", "artifacts", "patch":
			return true
		}
		return false
	case "GET /v1/incidents", "GET /v1/reviews", "GET /v1/incidents/{id}/source",
		"GET /v1/incidents/{id}/missions", "GET /v1/incidents/{id}/impact",
		"GET /v1/incidents/{id}/impact/{mission}/{revision}":
		// The transaction rechecks the live account and each thread
		// grant. Control rights do not confer oversight or mutation.
		return v.role == "admin" || v.role == "security"
	case "GET /v1/capabilities", "GET /v1/outcomes", "GET /v1/attention", "GET /v1/overview", "GET /v1/events", "GET /v1/audit", "GET /v1/missions/{id}",
		"GET /v1/missions/{id}/artifacts/{artifact}",
		"GET /v1/attempts/{id}/inputs", "POST /v1/workspaces/{space}/history", "POST /v1/workspaces/{space}/delivery", "POST /v1/workspaces/{space}/forum", "POST /v1/workspaces/{space}/claim":
		return true
	case "GET /v1/workspace-outcomes", "POST /v1/workspaces/{space}/model-response":
		return v.role == "admin"
	case "POST /v1/missions/{id}/questions", "POST /v1/missions/{id}/commands",
		"POST /v1/workspaces/{space}/missions", "POST /v1/workspaces/{space}/threads", "POST /v1/threads/{id}/posts":
		return v.control
	}
	return false
}
func (v viewer) terminalCommand(in any) bool {
	if !v.control {
		return false
	}
	switch cmd := in.(type) {
	case core.Control:
		return cmd.Action == "pause" || cmd.Action == "stop" || cmd.Action == "resume" || cmd.Action == "steer" || cmd.Action == "clarify"
	case core.NewMission:
		return (cmd.Mode == "" || cmd.Mode == core.Local) && cmd.LocalModel == "" && len(cmd.ToolIDs) == 0 && cmd.Measurement == nil && !cmd.Publish && cmd.ReviewSlots == 0 && !cmd.ReviewLarge
	case core.Question, core.NewThread:
		return true
	case core.NewPost:
		return !cmd.AllowAgents && cmd.Route == ""
	}
	return false
}

func (a *identities) approveTerminal(w http.ResponseWriter, r *http.Request) {
	v, ok := a.credential(r)
	if !ok || v.session == "" {
		fail(w, core.ErrSignIn)
		return
	}
	var input terminal.Approval
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if !decode(w, r, &input) {
		return
	}
	if input.Application != "" && !a.config.Workspace(v.p.Scope).Allows(input.Application, input.Access) || !input.Valid() || input.Principal != v.p || input.Match != input.Request.Match(a.config.Origin) {
		fail(w, core.ErrDenied)
		return
	}
	code := oauth2.GenerateVerifier()
	err := a.store.Write(r.Context(), v.p, func(t *core.Tx) error {
		return t.ApproveClient(v.session, v.binding, input.Digest(a.config.Origin), core.Digest([]byte(code)), input.Control, input.Application, input.Access)
	})
	if err != nil {
		fail(w, err)
		return
	}
	send(w, 200, terminal.Ticket{Code: code})
}
func (a *identities) exchangeTerminal(w http.ResponseWriter, r *http.Request) {
	// Only the waiting native client may exchange. No cookies, origin, browser
	// navigation or bearer fallback. Only a digest of each secret reaches SQL.
	code, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || len(r.Header.Values("Authorization")) != 1 || !terminal.Secret(code) || r.Header.Get("Cookie") != "" || r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") != "" {
		fail(w, core.ErrSignIn)
		return
	}
	var in terminal.Exchange
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if !decode(w, r, &in) {
		return
	}
	if in.Application != "" && !a.config.Workspace(in.Scope).Allows(in.Application, in.Access) || !in.Valid() || !terminal.Secret(in.Verifier) || subtle.ConstantTimeCompare([]byte(oauth2.S256ChallengeFromVerifier(in.Verifier)), []byte(in.Challenge)) != 1 {
		fail(w, core.ErrSignIn)
		return
	}
	v, ok := a.account(in.Principal)
	if !ok {
		fail(w, core.ErrSignIn)
		return
	}
	var expires time.Time
	token := in.Token()
	proof, request := core.Digest([]byte(code)), in.Digest(a.config.Origin)
	// Reject guesses before acquiring a workspace write lock.
	err := a.store.View(r.Context(), v.p, func(t *core.Tx) error { return t.PendingTerminal(request, proof) })
	if err == nil {
		err = a.store.Write(r.Context(), v.p, func(t *core.Tx) error {
			var e error
			expires, e = t.ExchangeTerminal(v.binding, request, proof, core.Digest([]byte(token)), in.Control)
			return e
		})
	}
	if err != nil {
		fail(w, core.ErrSignIn)
		return
	}
	send(w, 200, terminal.Session{Access: token, Expires: expires})
}
func (a *identities) closeTerminal(w http.ResponseWriter, r *http.Request) {
	v, ok := a.credential(r)
	if !ok || v.terminal == "" && v.native == "" {
		fail(w, core.ErrSignIn)
		return
	}
	if !decode(w, r, &struct{}{}) {
		return
	}
	if err := a.store.Write(r.Context(), v.p, func(t *core.Tx) error {
		if v.native != "" {
			return t.CloseTerminal(v.native)
		}
		return t.CloseTerminal(v.terminal)
	}); err != nil {
		fail(w, err)
		return
	}
	send(w, 200, map[string]bool{"ok": true})
}
