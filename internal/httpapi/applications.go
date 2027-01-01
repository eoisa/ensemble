package httpapi

import (
	"net/http"

	"github.com/eoisa/ensemble/internal/core"
)

// Capabilities is the minimal handshake. A workflows-only credential cannot
// read another application's data, the workspace roster or ordinary missions.
type Capabilities struct {
	Version     string `json:"version"`
	Tenant      string `json:"tenant"`
	Space       string `json:"space"`
	User        string `json:"user"`
	Role        string `json:"role"`
	Application string `json:"application,omitempty"`
	Access      string `json:"access"`
	Desktop     bool   `json:"desktop"`
	Demo        bool   `json:"demo"`
	Voice       bool   `json:"voice"`
	Device      bool   `json:"device"`
	Evaluations bool   `json:"evaluations"`
	Connected   bool   `json:"connected"`
	Publishing  bool   `json:"publishing"`
}

func (s *Server) capabilities(w http.ResponseWriter, r *http.Request) {
	v, ok := s.principal(w, r)
	if !ok {
		return
	}
	s.read(w, r, v, s.Store.View, func(t *core.Tx, _ *http.Request) (any, error) {
		cfg := s.Config.Workspace(t.Scope)
		access := v.access
		if access == "" {
			switch {
			case v.terminal != "":
				access = "terminal"
			case v.session != "":
				access = "browser"
			default:
				access = "bearer"
			}
		}
		c := Capabilities{Version: "1.0", Tenant: t.Tenant, Space: t.Space, User: t.Actor.ID, Role: t.Actor.Role, Application: v.application, Access: access, Desktop: s.Config.Desktop, Demo: s.Config.Demo}
		if access != "workflows" {
			c.Voice = s.Voice != nil && (s.Config.Demo || cfg.Voice) && (v.session != "" || v.native != "")
			c.Device = s.Config.Demo && s.DeviceBinding != "" && t.Actor.Admin()
			c.Evaluations = s.Evaluators[t.Scope] != "" && t.Actor.Admin()
			c.Connected = cfg.Routes["lead"].Provider != "" && t.Actor.Admin()
			_, builder := cfg.Routes["builder"]
			c.Publishing = builder && cfg.Sandbox != nil && cfg.GitHub != nil && cfg.GitHub.Snapshot == cfg.Sandbox.Snapshot && cfg.GitHub.TrustedCI && t.Actor.Admin()
		}
		return c, nil
	})
}

func (v viewer) applicationRoute(r *http.Request) bool {
	if v.application == "" || v.access == "full" || r.Pattern == "GET /v1/capabilities" {
		return true
	}
	// Workflow handlers additionally bind every read and write to the
	// application and owner on the grant. These paths never use a body hint.
	switch r.Pattern {
	case "GET /v1/workflows", "GET /v1/workflows/{id}", "POST /v1/workflows", "POST /v1/workflows/{id}/commands":
		return v.access == "workflows"
	}
	return false
}
