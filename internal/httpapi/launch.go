package httpapi

import (
	"net/http"
	"slices"

	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/fixture"
)

// Use one set of deployment checks for previews and submissions. In both
// cases the workspace, destinations, credentials and prices come from the
// authenticated server context.
func (s *Server) missionSettings(t *core.Tx, in core.NewMission) (core.NewMission, error) {
	c := s.Config.Workspace(t.Scope)
	if in.ApplicationModel != nil {
		if !s.Config.Desktop || s.AppModel == nil || c == nil || len(c.Applications) != 1 || !c.Applications[0].Full ||
			!t.Actor.Admin() || in.Mode != core.Connected || in.Publish || len(in.ToolIDs) != 0 {
			return core.NewMission{}, core.ErrDenied
		}
		in.Roles = core.ApplicationRoles(in.Deliverable)
		in.Providers = []string{"application"}
	}
	if in.AccountReadings {
		if in.Mode != core.Evaluation || in.EvaluationOffers == nil || s.Config.Demo || !t.Actor.Admin() || c == nil || c.Evaluator == nil || !c.Evaluator.AccountReadings {
			return core.NewMission{}, core.ErrDenied
		}
		in.ChoiceBinding = c.Binding()
	} else if in.EvaluationOffers != nil {
		if in.Mode != core.Evaluation || !s.Config.Demo || s.DeviceBinding == "" || !t.Actor.Admin() {
			return core.NewMission{}, core.ErrDenied
		}
		in.ChoiceBinding = s.DeviceBinding
	}
	if in.LocalModel != "" {
		if !s.Config.Demo || s.DeviceBinding == "" {
			return core.NewMission{}, core.ErrDenied
		}
		in.Binding = s.DeviceBinding
	}
	if in.Mode == core.Evaluation {
		in.Binding = c.Binding()
		in.EvaluationEngine = c.EvaluationEngine()
		in.Evaluator = s.Evaluators[t.Scope]
		in.MatrixLimits = s.Config.MatrixLimits(t.Scope)
	}
	if in.Mode == core.Connected {
		in.Binding = c.Binding()
		if in.Snapshot == "" {
			in.Snapshot = fixture.Source().ID
		}
		if p := c.Sandbox; p != nil && p.Function != nil && p.Snapshot == in.Snapshot {
			if !p.ValidFunction() || in.Snapshot == fixture.Source().ID {
				return core.NewMission{}, core.ErrDenied
			}
			in.SourceReview = p.Function.Review
			in.RequireHoldout = in.Publish && p.Function.Holdout != nil
			in.RequireEachFile = in.RequireHoldout && p.Function.Holdout.RequireEachFile
			in.DetachedPair = p.Function.PairStatements
		}
		for role, r := range c.Routes {
			if in.RepeatPost != "" && role != "lead" {
				continue
			}
			if role == "builder" && (in.Deliverable == "report" || (in.Snapshot != fixture.Source().ID && (c.Sandbox == nil || c.Sandbox.Snapshot != in.Snapshot))) {
				continue
			}
			in.Roles = append(in.Roles, role)
			if !slices.Contains(in.Providers, r.Provider) {
				in.Providers = append(in.Providers, r.Provider)
			}
		}
		slices.Sort(in.Providers)
		slices.Sort(in.Roles)
		if !slices.Contains(in.Roles, "lead") || in.Budget <= 0 && in.ApplicationModel == nil {
			return core.NewMission{}, core.ErrDenied
		}
		if in.Publish {
			if c.GitHub == nil || in.RepairLimit > c.GitHub.RepairLimit || !c.GitHub.TrustedCI || c.GitHub.Snapshot != in.Snapshot || len(c.GitHub.Files) == 0 {
				return core.NewMission{}, core.ErrDenied
			}
			in.Editable = slices.Clone(c.GitHub.Files)
		}
	}
	tools, err := c.SelectTools(in.ToolIDs)
	if err != nil {
		return core.NewMission{}, err
	}
	in.Tools = tools
	return in, nil
}

func (s *Server) previewLaunch(w http.ResponseWriter, r *http.Request) {
	v, ok := s.principal(w, r)
	if !ok {
		return
	}
	if v.terminal != "" {
		fail(w, core.ErrDenied)
		return
	}
	var in core.NewMission
	if !decode(w, r, &in) {
		return
	}
	s.read(w, r, v, s.Store.View, func(t *core.Tx, _ *http.Request) (any, error) {
		if !t.Actor.Admin() {
			return nil, core.ErrDenied
		}
		draft, err := s.missionSettings(t, in)
		if err != nil {
			return nil, err
		}
		review, err := t.PreviewLaunch(draft)
		if err != nil {
			return nil, err
		}
		// Copy only the publication terms a person needs to verify. In
		// particular never serialize the GitHub App settings or its pins.
		out := struct {
			core.LaunchPreview
			Destination any `json:"destination,omitempty"`
		}{LaunchPreview: review}
		if review.Publish {
			gh := s.Config.Workspace(t.Scope).GitHub
			out.Destination = map[string]any{
				"repository": gh.Repository, "base": gh.Base, "issue": gh.Issue,
				"files": draft.Editable, "repairLimit": draft.RepairLimit,
			}
		}
		return out, nil
	})
}
