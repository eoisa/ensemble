package httpapi

import (
	"net/http"

	"github.com/eoisa/ensemble/internal/appmodel"
	"github.com/eoisa/ensemble/internal/core"
)

// Capabilities is the minimal handshake. A workflows-only credential cannot
// read another application's data, the workspace roster or ordinary missions.
type Capabilities struct {
	Version           string `json:"version"`
	Tenant            string `json:"tenant"`
	Space             string `json:"space"`
	User              string `json:"user"`
	Role              string `json:"role"`
	Application       string `json:"application,omitempty"`
	Access            string `json:"access"`
	Desktop           bool   `json:"desktop"`
	ApplicationModels bool   `json:"applicationModels,omitempty"`
	Tasks             bool   `json:"tasks,omitempty"`
	Demo              bool   `json:"demo"`
	Voice             bool   `json:"voice"`
	Device            bool   `json:"device"`
	Evaluations       bool   `json:"evaluations"`
	Connected         bool   `json:"connected"`
	Publishing        bool   `json:"publishing"`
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
		c.Tasks = v.application != "" && (access == "full" || access == "workflows") && !t.Workspace.SinglePilot && t.Actor.Role != "service"
		if access != "workflows" {
			c.ApplicationModels = s.Config.Desktop && s.AppModel != nil && v.application != "" && access == "full" && t.Actor.Admin()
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

// Model turns are transient, single-use deliveries. Do not persist the
// response in command receipts or allow browser / hosted credentials.
func (s *Server) applicationTurn(complete bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, ok := s.principal(w, r)
		if !ok {
			return
		}
		if !s.Config.Desktop || s.AppModel == nil || v.application == "" || v.access != "full" {
			fail(w, core.ErrDenied)
			return
		}
		var claim appmodel.ClaimApplicationTurn
		var result appmodel.ApplicationResult
		if complete {
			if !decode(w, r, &result) {
				return
			}
			claim.Grant = result.Grant
		} else if !decode(w, r, &claim) {
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		s.read(w, r, v, s.Store.View, func(t *core.Tx, _ *http.Request) (any, error) {
			m, err := t.ApplicationMission(r.PathValue("id"), claim.Grant)
			if err != nil {
				return nil, err
			}
			if complete {
				return map[string]bool{"ok": true}, s.AppModel.Complete(t.Scope, m, result)
			}
			return s.AppModel.Claim(t.Scope, m, claim), nil
		})
	}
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
