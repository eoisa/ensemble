// Package httpapi provides the same commands and projections to the console,
// the CLI and service accounts. No endpoint accepts a workspace claim as proof.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/eoisa/ensemble/internal/appmodel"
	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/fixture"
	"github.com/eoisa/ensemble/internal/project"
	"github.com/eoisa/ensemble/internal/servicelog"
	"github.com/eoisa/ensemble/internal/strictjson"
	"github.com/eoisa/ensemble/internal/voice"
	"github.com/eoisa/ensemble/internal/workset"
)

type Server struct {
	AppModel      *appmodel.Broker
	Evaluators    map[core.Scope]string
	DeviceBinding string
	Store         *core.Store
	Config        *config.Config
	Console       http.Handler
	Voice         *voice.Relay
	auth          *identities
	forum         *forumAdmission
}
type endpoint func(*core.Tx, *http.Request) (any, error)

func send(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

var errForumBusy = errors.New("forum busy")

func fail(w http.ResponseWriter, err error) {
	code := 500
	msg := "service error"
	switch {
	case errors.Is(err, core.ErrConfiguration):
		code = 503
		msg = "Workspace policy changed. Reload when the service restarts."
	case errors.Is(err, core.ErrSignIn):
		code = 401
		msg = "Sign in to continue"
	case errors.Is(err, core.ErrStepUp):
		send(w, 403, map[string]string{"code": "reauthenticate", "error": "Confirm your identity and resubmit this decision"})
		return
	case errors.Is(err, core.ErrInvalid):
		code = 400
		msg = err.Error()
	case errors.Is(err, core.ErrDenied):
		code = 403
		msg = "Permission denied"
	case errors.Is(err, core.ErrMissing):
		code = 404
		msg = "Not found"
	case errors.Is(err, core.ErrTaskDispatched):
		send(w, http.StatusConflict, map[string]string{"code": "task_dispatched", "error": "This action was already dispatched. Check the destination before starting a new task."})
		return
	case errors.Is(err, core.ErrConflict), errors.Is(err, core.ErrStale):
		code = 409
		msg = "State changed. Refresh and retry."
	case errors.Is(err, core.ErrWorkflowBusy):
		w.Header().Set("Retry-After", "1")
		send(w, http.StatusTooManyRequests, map[string]string{"code": "workflow_busy", "error": "All workers are busy. Try again shortly."})
		return
	case errors.Is(err, errForumBusy):
		w.Header().Set("Retry-After", "1")
		send(w, http.StatusTooManyRequests, map[string]string{"code": "forum_busy", "error": "Forum is busy. Try again in a moment."})
		return
	case errors.Is(err, core.ErrLimit):
		code = 429
		msg = "Limit reached"
	case errors.Is(err, context.Canceled):
		return
	default:
		slog.Error("request failed", "cause", servicelog.Cause(err))
	}
	send(w, code, map[string]string{"error": msg})
}
func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0]) != "application/json" {
		fail(w, core.ErrInvalid)
		return false
	}
	if err := strictjson.Decode(r.Body, dst, 4<<20); err != nil {
		fail(w, core.ErrInvalid)
		return false
	}
	return true
}
func (s *Server) Handler(ctx context.Context) (http.Handler, error) {
	if err := s.Config.Validate(); err != nil {
		return nil, err
	}
	var err error
	s.auth, err = newAuth(ctx, s.Config, s.Store)
	if err != nil {
		return nil, err
	}
	s.forum = newForumAdmission(int(s.Store.Pool.Config().MaxConns))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := s.Store.Pool.Ping(r.Context()); err != nil {
			send(w, 503, map[string]bool{"ok": false})
			return
		}
		send(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		if err := s.Store.Ready(ctx); err != nil {
			send(w, 503, map[string]bool{"ok": false})
			return
		}
		send(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("GET /auth/options", s.auth.options)
	mux.HandleFunc("POST /auth/login", s.auth.signin)
	mux.HandleFunc("GET /auth/session", s.auth.session)
	mux.HandleFunc("POST /auth/confirm", s.auth.confirm)
	mux.HandleFunc("GET /auth/callback", s.auth.callback)
	mux.HandleFunc("POST /auth/logout", s.auth.logout)
	mux.HandleFunc("POST /auth/terminal/approve", s.auth.approveTerminal)
	mux.HandleFunc("POST /auth/terminal/exchange", s.auth.exchangeTerminal)
	mux.HandleFunc("POST /auth/terminal/logout", s.auth.closeTerminal)
	mux.HandleFunc("GET /v1/workflows", s.workflow)
	mux.HandleFunc("GET /v1/workflows/{id}", s.workflow)
	mux.HandleFunc("POST /v1/workflows", s.workflow)
	mux.HandleFunc("POST /v1/workflows/{id}/commands", s.workflow)
	mux.HandleFunc("GET /v1/capabilities", s.capabilities)
	mux.HandleFunc("GET /v1/terminals", s.query(false, func(t *core.Tx, _ *http.Request) (any, error) { return t.Terminals(), nil }))
	mux.HandleFunc("POST /v1/terminals/{id}/revoke", command(s, false, func(t *core.Tx, id string, _ struct{}) (core.Receipt, error) { return t.RevokeTerminal(id) }))
	mux.HandleFunc("GET /v1/events", s.stream)
	mux.HandleFunc("POST /v1/voice", s.offer)
	mux.HandleFunc("POST /v1/voice/end", s.offer)
	mux.HandleFunc("GET /v1/overview", s.query(false, func(t *core.Tx, r *http.Request) (any, error) {
		c := s.Config.Workspace(t.Scope)
		routes := map[string]string{}
		for role, v := range c.Routes {
			routes[role] = v.Provider + "/" + v.Model
		}
		var verifiable []string
		var pairedSource string
		var destination any
		if _, ok := c.Routes["builder"]; ok && t.Actor.Admin() {
			verifiable = []string{fixture.Source().ID}
			if c.Sandbox != nil {
				verifiable = append(verifiable, c.Sandbox.Snapshot)
				if f := c.Sandbox.Function; f != nil && f.PairStatements {
					pairedSource = c.Sandbox.Snapshot
				}
				if gh := c.GitHub; gh != nil && gh.Snapshot == c.Sandbox.Snapshot && gh.TrustedCI {
					destination = map[string]any{"snapshot": gh.Snapshot, "repository": gh.Repository, "base": gh.Base, "issue": gh.Issue, "repairLimit": gh.RepairLimit}
				}
			}
		}
		var tools []core.ToolGrant
		var engine string
		if t.Actor.Admin() {
			tools = c.ToolCatalog()
			if s.Evaluators[t.Scope] != "" {
				engine = c.EvaluationEngine()
			}
		}
		var deviceBinding string
		var matrixLimits *workset.MatrixLimits
		if s.Config.Demo && t.Actor.Admin() {
			deviceBinding = s.DeviceBinding
		}
		delivery := deviceBinding != "" && engine == "" && s.Evaluators[t.Scope] != "" && core.DeviceBinding(s.Evaluators[t.Scope]) == deviceBinding
		if delivery {
			limits := s.Config.MatrixLimits(t.Scope)
			matrixLimits = &limits
		}
		inbox, _ := t.Cases("open", "")
		reviews, _ := t.ReviewAccess("")
		return map[string]any{
			"openIncidents": inbox.Open, "closedIncidents": inbox.Closed, "incidentNext": inbox.Next,
			"now": t.Now, "activeReviews": reviews.Active, "reviewNext": reviews.Next,
			"evaluator":            s.Evaluators[t.Scope] != "" && t.Actor.Admin(),
			"evaluationEngine":     engine,
			"deliveryChecks":       delivery,
			"deliveryMatrixLimits": matrixLimits,
			"accountReadings":      !s.Config.Demo && t.Actor.Admin() && s.Evaluators[t.Scope] != "" && c.Evaluator != nil && c.Evaluator.AccountReadings,
			"demo":                 s.Config.Demo, "device": deviceBinding != "", "deviceBinding": deviceBinding,
			"tenant": t.Tenant, "workspace": t.Workspace, "actor": t.Actor, "members": t.Members(),
			"tools": tools, "attention": t.NeedsAttention(), "missions": t.Missions(), "sources": t.Sources(), "cursor": t.Head(), "routes": routes,
			"voice":      s.Voice != nil && (s.Config.Demo || c.Voice) && t.Actor.Role != "service",
			"publishing": destination != nil, "destination": destination, "verifiable": verifiable, "pairedSource": pairedSource,
			"providerNotices": t.ProviderNotices(), "incidents": inbox.Items, "boardHead": t.BoardHead(), "reviews": reviews.Items,
		}, nil
	}))
	mux.HandleFunc("GET /v1/tools", s.query(false, func(t *core.Tx, r *http.Request) (any, error) {
		if !t.Actor.Admin() {
			return nil, core.ErrDenied
		}
		return s.Config.Workspace(t.Scope).ToolCatalog(), nil
	}))
	mux.HandleFunc("GET /v1/fleet", s.query(false, func(t *core.Tx, r *http.Request) (any, error) {
		return t.Fleet(r.URL.Query().Get("after"))
	}))
	mux.HandleFunc("GET /v1/outcomes", s.query(false, func(t *core.Tx, r *http.Request) (any, error) {
		if r.URL.RawQuery != "" {
			return nil, core.ErrInvalid
		}
		return t.ChangeOutcomes()
	}))
	mux.HandleFunc("GET /v1/workspace-outcomes", s.query(false, func(t *core.Tx, r *http.Request) (any, error) {
		if !t.Actor.Admin() {
			return nil, core.ErrDenied
		}
		q, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil {
			return nil, core.ErrInvalid
		}
		for key, values := range q {
			if (key != "window" && key != "until") || len(values) != 1 || values[0] == "" {
				return nil, core.ErrInvalid
			}
		}
		return t.WorkspaceOutcomes(q.Get("window"), q.Get("until"))
	}))
	mux.HandleFunc("GET /v1/attention", s.query(false, func(t *core.Tx, r *http.Request) (any, error) {
		q := r.URL.Query()
		return t.Attention(q.Get("kind"), q.Get("after"))
	}))
	mux.HandleFunc("GET /v1/missions/{id}", s.query(false, func(t *core.Tx, r *http.Request) (any, error) { return t.Detail(r.PathValue("id")) }))
	mux.HandleFunc("GET /v1/missions/{id}/{collection}", s.query(false, func(t *core.Tx, r *http.Request) (any, error) {
		m, err := t.Mission(r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		q := r.URL.Query()
		after := q.Get("after")
		if after != "" && !core.ValidID(after) {
			return nil, core.ErrInvalid
		}
		switch r.PathValue("collection") {
		case "forecast":
			return t.Forecast(m)
		case "pilot-record":
			if r.URL.RawQuery != "" {
				return nil, core.ErrInvalid
			}
			return t.PilotRecord(m)
		case "github-record":
			if r.URL.RawQuery != "" {
				return nil, core.ErrInvalid
			}
			return t.GitHubRecord(m)
		case "pace":
			if r.URL.RawQuery == "pools=1" {
				return t.PoolPace(m)
			}
			if r.URL.RawQuery != "" {
				return nil, core.ErrInvalid
			}
			return t.MatrixPace(m)
		case "account-usage":
			if r.URL.RawQuery != "" {
				return nil, core.ErrInvalid
			}
			return t.AccountUsage(m)
		case "forum-traffic":
			if len(q) != 0 {
				return nil, core.ErrInvalid
			}
			return t.ForumTraffic(m)
		case "analysis":
			records, err := t.ToolAudits(m)
			return map[string]any{"mission": m.ID, "revision": m.Revision, "items": records}, err
		case "recall":
			var generation int64
			if q.Has("generation") {
				generation, err = strconv.ParseInt(q.Get("generation"), 10, 32)
				if err != nil || generation < 1 || len(q["generation"]) != 1 || strconv.FormatInt(generation, 10) != q.Get("generation") {
					return nil, core.ErrInvalid
				}
			}
			if len(q["after"]) > 1 || q.Has("after") && after == "" {
				return nil, core.ErrInvalid
			}
			for k := range q {
				if k != "generation" && k != "after" && k != "export" {
					return nil, core.ErrInvalid
				}
			}
			if q.Has("export") {
				if len(q["export"]) != 1 || q.Get("export") != "returns" || generation < 1 {
					return nil, core.ErrInvalid
				}
				return t.ReturnPage(m.ID, int(generation), after)
			}
			return t.Recall(m.ID, int(generation), after)
		case "executors":
			return t.Executors(m, after)
		case "mismatches":
			return t.Mismatches(m, after)
		case "activity", "intervals":
			planned := q.Has("window")
			if planned && (len(q["window"]) != 1 || q.Get("window") != "planned") {
				return nil, core.ErrInvalid
			}
			if q.Has("trace") {
				if r.PathValue("collection") != "activity" || len(q["trace"]) != 1 || q.Get("trace") != "seconds" || q.Has("after") {
					return nil, core.ErrInvalid
				}
				return t.ActivityTimeline(m, planned)
			}
			if r.PathValue("collection") == "activity" {
				if planned {
					return t.PlannedActivity(m)
				}
				return t.Activity(m)
			}
			if planned {
				return t.PlannedIntervals(m, after)
			}
			return t.Intervals(m, after)
		case "patch":
			if r.URL.RawQuery == "stamp=verdict" {
				return t.ReviewPatch(m.ID)
			}
			return t.SelectedPatch(m.ID)
		case "tasks":
			return t.Tasks(m, after, q.Get("state"))
		case "expenses":
			return t.Expenses(m, after)
		case "messages":
			return t.Conversation(m, after)
		case "artifacts":
			return t.Evidence(m, after)
		default:
			return nil, core.ErrMissing
		}
	}))
	mux.HandleFunc("GET /v1/missions/{id}/artifacts/{artifact}", s.query(false, func(t *core.Tx, r *http.Request) (any, error) {
		m, err := t.Mission(r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		return t.ArtifactFor(m, r.PathValue("artifact"))
	}))
	mux.HandleFunc("GET /v1/attempts/{id}/inputs", s.query(false, func(t *core.Tx, r *http.Request) (any, error) { return t.Inputs(r.PathValue("id")) }))
	mux.HandleFunc("GET /v1/audit", s.query(false, func(t *core.Tx, r *http.Request) (any, error) {
		if !t.Actor.Security() {
			return nil, core.ErrDenied
		}
		q := r.URL.Query()
		if q.Get("latest") == "true" {
			if q.Has("after") || q.Has("mission") {
				return nil, core.ErrInvalid
			}
			return t.AuditPreview(t.LatestEvents(500)), nil
		}
		var after int64
		if q.Has("after") {
			var err error
			after, err = strconv.ParseInt(q.Get("after"), 10, 64)
			if err != nil || after < 0 {
				return nil, core.ErrInvalid
			}
		}
		return t.AuditPreview(t.Events(q.Get("mission"), after, 500)), nil
	}))
	mux.HandleFunc("POST /v1/workspaces/{space}/history", s.historyPage)
	mux.HandleFunc("POST /v1/workspaces/{space}/delivery", s.deliveryTrace)
	mux.HandleFunc("POST /v1/workspaces/{space}/model-response", s.modelResponse)
	mux.HandleFunc("POST /v1/workspaces/{space}/forum", s.forumPage)
	mux.HandleFunc("POST /v1/workspaces/{space}/thread-readers", s.threadReaders)
	mux.HandleFunc("POST /v1/workspaces/{space}/thread-inspections", s.threadInspections)
	mux.HandleFunc("POST /v1/workspaces/{space}/inspection-log", s.inspectionLog)
	mux.HandleFunc("POST /v1/workspaces/{space}/inspection-record", s.inspectionRecord)
	mux.HandleFunc("POST /v1/workspaces/{space}/claim", s.claimPage)
	mux.HandleFunc("POST /v1/posts/{id}/answer", command(s, true, func(t *core.Tx, id string, in core.Disposition) (core.Receipt, error) {
		return t.AnswerChallenge(id, in)
	}))
	mux.HandleFunc("GET /v1/workspaces/{space}/threads", s.boardQuery(func(t *core.Tx, r *http.Request) (any, error) {
		purpose, err := url.PathUnescape(r.Header.Get("X-Inspection-Purpose"))
		if err != nil {
			return nil, core.ErrInvalid
		}
		return t.Board(r.URL.Query().Get("q"), purpose)
	}))
	mux.HandleFunc("POST /v1/workspaces/{space}/provider-review", command(s, true, func(t *core.Tx, _ string, in core.ProviderReview) (core.Receipt, error) { return t.ReviewProvider(in) }))
	mux.HandleFunc("POST /v1/workspaces/{space}/freeze", command(s, false, func(t *core.Tx, _ string, in core.SafetyChange) (core.Receipt, error) {
		if in.Action != "freeze" {
			return core.Receipt{}, core.ErrInvalid
		}
		return t.Safety(in)
	}))
	mux.HandleFunc("GET /v1/workspaces/{space}/retirement", s.query(false, func(t *core.Tx, _ *http.Request) (any, error) { return t.Retirement() }))
	mux.HandleFunc("POST /v1/workspaces/{space}/retirement", command(s, true, func(t *core.Tx, _ string, in core.RetirementChange) (core.Receipt, error) {
		return t.ChangeRetirement(in)
	}))
	mux.HandleFunc("POST /v1/workspaces/{space}/reopen", command(s, true, func(t *core.Tx, _ string, in core.SafetyChange) (core.Receipt, error) {
		if in.Action != "reopen" {
			return core.Receipt{}, core.ErrInvalid
		}
		return t.Safety(in)
	}))
	mux.HandleFunc("POST /v1/members/{id}/access", command(s, true, func(t *core.Tx, id string, in core.SafetyChange) (core.Receipt, error) {
		return t.ChangeAccess(id, in)
	}))
	corpora := s.corpusImporter()
	mux.HandleFunc("POST /v1/workspaces/{space}/corpora", corpora)
	mux.HandleFunc("POST /v1/missions/{id}/delivery-checks", corpora)
	mux.HandleFunc("POST /v1/workspaces/{space}/local-solves", command(s, true, s.startLocalSolve))
	mux.HandleFunc("POST /v1/workspaces/{space}/snapshots", command(s, true, func(t *core.Tx, _ string, in project.Submission) (core.Receipt, error) {
		if in.Checks != nil && !s.Config.Demo {
			return core.Receipt{}, core.ErrDenied
		}
		return t.ImportSubmission(in)
	}))
	mux.HandleFunc("POST /v1/workspaces/{space}/mission-preview", s.previewLaunch)
	mux.HandleFunc("POST /v1/workspaces/{space}/missions", command(s, false, func(t *core.Tx, _ string, in core.NewMission) (core.Receipt, error) {
		in, err := s.missionSettings(t, in)
		if err != nil {
			return core.Receipt{}, err
		}
		return t.Create(in)
	}))
	mux.HandleFunc("POST /v1/missions/{id}/questions", command(s, false, func(t *core.Tx, id string, in core.Question) (core.Receipt, error) { return t.Ask(id, in) }))
	mux.HandleFunc("POST /v1/missions/{id}/application/claim", s.applicationTurn(false))
	mux.HandleFunc("POST /v1/missions/{id}/application/result", s.applicationTurn(true))
	mux.HandleFunc("POST /v1/missions/{id}/commands", command(s, false, func(t *core.Tx, id string, in core.Control) (core.Receipt, error) { return t.CommandMission(id, in) }))
	mux.HandleFunc("POST /v1/decisions/{id}/responses", command(s, true, func(t *core.Tx, id string, in core.Response) (core.Receipt, error) { return t.Respond(id, in) }))
	mux.HandleFunc("POST /v1/workspaces/{space}/threads", command(s, false, func(t *core.Tx, _ string, in core.NewThread) (core.Receipt, error) { return t.CreateThread(in) }))
	mux.HandleFunc("POST /v1/posts/{id}/releases", command(s, true, func(t *core.Tx, id string, in core.NewRelease) (core.Receipt, error) { return t.ProposeRelease(id, in) }))
	mux.HandleFunc("POST /v1/releases/{id}/responses", command(s, true, func(t *core.Tx, id string, in core.Response) (core.Receipt, error) { return t.DecideRelease(id, in) }))
	mux.HandleFunc("POST /v1/threads/{id}/posts", command(s, false, func(t *core.Tx, id string, in core.NewPost) (core.Receipt, error) { return t.Post(id, in) }))
	type remove struct {
		User     string `json:"user"`
		Revision int    `json:"revision"`
	}
	mux.HandleFunc("POST /v1/threads/{id}/agents", command(s, true, func(t *core.Tx, id string, in core.AgentParticipation) (core.Receipt, error) {
		return t.SetParticipation(id, in)
	}))
	mux.HandleFunc("POST /v1/threads/{id}/remove", command(s, false, func(t *core.Tx, id string, in remove) (core.Receipt, error) {
		return t.Restrict(id, in.User, in.Revision)
	}))
	type review struct {
		Reviewer string `json:"reviewer"`
		Case     string `json:"case"`
	}
	mux.HandleFunc("POST /v1/threads/{id}/reviews", command(s, true, func(t *core.Tx, id string, in review) (core.Receipt, error) {
		return t.GrantReview(id, in.Reviewer, in.Case)
	}))
	type note struct {
		Reason string `json:"reason"`
	}
	mux.HandleFunc("POST /v1/reviews/{id}/revoke", command(s, true, func(t *core.Tx, id string, in note) (core.Receipt, error) { return t.RevokeReview(id, in.Reason) }))
	mux.HandleFunc("POST /v1/posts/{id}/promote", command(s, true, func(t *core.Tx, id string, in note) (core.Receipt, error) { return t.Promote(id, in.Reason) }))
	mux.HandleFunc("POST /v1/posts/{id}/report", command(s, false, func(t *core.Tx, id string, in struct {
		Category string `json:"category"`
	}) (core.Receipt, error) {
		return t.Report(id, in.Category)
	}))
	mux.HandleFunc("POST /v1/posts/{id}/hold", command(s, false, func(t *core.Tx, id string, in note) (core.Receipt, error) { return t.Hold(id, in.Reason) }))
	mux.HandleFunc("GET /v1/incidents", s.query(false, func(t *core.Tx, r *http.Request) (any, error) {
		q := r.URL.Query()
		return t.Cases(q.Get("state"), q.Get("after"))
	}))
	mux.HandleFunc("GET /v1/forum-review", s.query(false, func(t *core.Tx, _ *http.Request) (any, error) { return t.ForumReview() }))
	mux.HandleFunc("POST /v1/forum-review", command(s, true, func(t *core.Tx, _ string, in core.ForumSampleAction) (core.Receipt, error) {
		return t.ReviewForumSample(in)
	}))
	mux.HandleFunc("GET /v1/reviews", s.query(false, func(t *core.Tx, r *http.Request) (any, error) {
		return t.ReviewAccess(r.URL.Query().Get("after"))
	}))
	mux.HandleFunc("GET /v1/incidents/{id}/missions", s.query(true, func(t *core.Tx, r *http.Request) (any, error) {
		return t.IncidentMissions(r.PathValue("id"), r.URL.Query().Get("after"))
	}))
	mux.HandleFunc("GET /v1/incidents/{id}/source", s.query(true, func(t *core.Tx, r *http.Request) (any, error) { return t.InspectIncident(r.PathValue("id")) }))
	mux.HandleFunc("GET /v1/incidents/{id}/impact", s.query(true, func(t *core.Tx, r *http.Request) (any, error) {
		return t.InspectImpact(r.PathValue("id"), r.URL.Query().Get("after"))
	}))
	mux.HandleFunc("GET /v1/incidents/{id}/impact/{mission}/{revision}", s.query(true, func(t *core.Tx, r *http.Request) (any, error) {
		revision, err := strconv.Atoi(r.PathValue("revision"))
		if err != nil || strconv.Itoa(revision) != r.PathValue("revision") {
			return nil, core.ErrInvalid
		}
		return t.ImpactDeliveries(r.PathValue("id"), r.PathValue("mission"), revision, r.URL.Query().Get("after"))
	}))
	mux.HandleFunc("POST /v1/incidents/{id}/resolve", command(s, true, func(t *core.Tx, id string, in note) (core.Receipt, error) { return t.Resolve(id, in.Reason) }))
	mux.HandleFunc("GET /v1/missions/{id}/expense-review", s.query(false, func(t *core.Tx, r *http.Request) (any, error) { return t.ExpenseReview(r.PathValue("id")) }))
	mux.HandleFunc("POST /v1/missions/{id}/expense-review", command(s, true, func(t *core.Tx, id string, in core.ExpenseAcceptance) (core.Receipt, error) {
		return t.ReconcileExpenses(id, in)
	}))
	mux.HandleFunc("POST /v1/expenses/{id}/reconcile", command(s, true, func(t *core.Tx, id string, in note) (core.Receipt, error) { return t.ReconcileExpense(id, in.Reason) }))
	mux.HandleFunc("POST /v1/effects/{id}/reconcile", command(s, true, func(t *core.Tx, id string, _ struct{}) (core.Receipt, error) { return t.RetryReadback(id) }))
	if s.Console != nil {
		mux.Handle("GET /", s.Console)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; form-action 'self'; base-uri 'none'; object-src 'none'; font-src 'self' data:; img-src 'self' data:")
		w.Header().Set("Permissions-Policy", "camera=(),geolocation=(),microphone=(self)")
		if !s.auth.boundary(w, r) {
			fail(w, core.ErrDenied)
			return
		}
		// The console pins a draft to the account that displayed it. A
		// cookie may have changed in another tab since that render. This
		// header can only narrow a request, never authenticate or route it.
		if views := r.Header.Values("X-Ensemble-View"); len(views) > 0 {
			v, ok := s.auth.credential(r)
			if !ok {
				fail(w, core.ErrSignIn)
				return
			}
			expected := strings.Join([]string{v.p.Tenant, v.p.Space, v.p.User, v.role}, "/")
			if len(views) != 1 || views[0] != expected {
				if err := s.Store.View(r.Context(), v.p, func(t *core.Tx) error { return v.check(t, false) }); err != nil {
					fail(w, err)
					return
				}
				send(w, http.StatusConflict, map[string]string{"code": "view_changed", "error": "The active account changed. No action was taken."})
				return
			}
		}
		mux.ServeHTTP(w, r)
	}), nil
}
func (s *Server) principal(w http.ResponseWriter, r *http.Request) (viewer, bool) {
	v, ok := s.auth.credential(r)
	if !ok {
		send(w, 401, map[string]string{"error": "Sign in to continue"})
		return viewer{}, false
	}
	if !v.applicationRoute(r) || v.terminal != "" && !v.terminalRoute(r) {
		fail(w, core.ErrDenied)
		return viewer{}, false
	}
	if id := r.PathValue("space"); id != "" && id != v.p.Space {
		fail(w, core.ErrMissing)
		return viewer{}, false
	}
	return v, true
}
func (s *Server) query(audited bool, fn endpoint) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, ok := s.principal(w, r)
		if !ok {
			return
		}
		s.read(w, r, v, s.reader(audited), fn)
	}
}

// Read search text before opening a transaction or acquiring a workspace
// lock. Search terms and the inspection purpose stay out of request URLs.
func (s *Server) forumPage(w http.ResponseWriter, r *http.Request) {
	v, ok := s.principal(w, r)
	if !ok {
		return
	}
	var in core.ForumQuery
	if !decode(w, r, &in) {
		return
	}
	s.forumRead(w, r, v, v.role == "admin" || v.role == "security", func(t *core.Tx, _ *http.Request) (any, error) {
		return t.Forum(in)
	})
}

// A provider response is addressed by digest only. Keep lookups out
// of proxy URLs and idempotency records, like a publication lookup.
func (s *Server) modelResponse(w http.ResponseWriter, r *http.Request) {
	v, ok := s.principal(w, r)
	if !ok {
		return
	}
	var in core.ResponseQuery
	if !decode(w, r, &in) {
		return
	}
	s.read(w, r, v, s.Store.View, func(t *core.Tx, r *http.Request) (any, error) {
		if r.URL.RawQuery != "" {
			return nil, core.ErrInvalid
		}
		return t.ResponseTrace(in)
	})
}

// Resolve links in a read transaction. No redirect, provider call,
// idempotency record, or external reference in the access-log URL.
func (s *Server) deliveryTrace(w http.ResponseWriter, r *http.Request) {
	v, ok := s.principal(w, r)
	if !ok {
		return
	}
	var in core.DeliveryQuery
	if !decode(w, r, &in) {
		return
	}
	s.read(w, r, v, s.Store.View, func(t *core.Tx, _ *http.Request) (any, error) { return t.Delivery(in) })
}

// Keep mission queries out of proxy URLs and out of the team record.
func (s *Server) historyPage(w http.ResponseWriter, r *http.Request) {
	v, ok := s.principal(w, r)
	if !ok {
		return
	}
	var in core.HistoryQuery
	if !decode(w, r, &in) {
		return
	}
	s.read(w, r, v, s.Store.View, func(t *core.Tx, _ *http.Request) (any, error) { return t.History(in) })
}

func (s *Server) threadReaders(w http.ResponseWriter, r *http.Request) {
	v, ok := s.principal(w, r)
	if !ok {
		return
	}
	var in core.ReaderQuery
	if !decode(w, r, &in) {
		return
	}
	s.forumRead(w, r, v, v.role == "admin", func(t *core.Tx, _ *http.Request) (any, error) {
		return t.ThreadReaders(in)
	})
}

func (s *Server) inspectionRecord(w http.ResponseWriter, r *http.Request) {
	v, ok := s.principal(w, r)
	if !ok {
		return
	}
	var in core.InspectionRecordQuery
	if !decode(w, r, &in) {
		return
	}
	s.forumRead(w, r, v, v.role == "admin", func(t *core.Tx, r *http.Request) (any, error) {
		if r.URL.RawQuery != "" {
			return nil, core.ErrInvalid
		}
		return t.InspectionRecord(in)
	})
}

func (s *Server) inspectionLog(w http.ResponseWriter, r *http.Request) {
	v, ok := s.principal(w, r)
	if !ok {
		return
	}
	var in core.InspectionLogQuery
	if !decode(w, r, &in) {
		return
	}
	s.forumRead(w, r, v, v.role == "admin", func(t *core.Tx, r *http.Request) (any, error) {
		if r.URL.RawQuery != "" {
			return nil, core.ErrInvalid
		}
		return t.InspectionLog(in)
	})
}

func (s *Server) threadInspections(w http.ResponseWriter, r *http.Request) {
	v, ok := s.principal(w, r)
	if !ok {
		return
	}
	var in core.InspectionQuery
	if !decode(w, r, &in) {
		return
	}
	s.forumRead(w, r, v, v.role == "admin", func(t *core.Tx, _ *http.Request) (any, error) {
		return t.ThreadInspections(in)
	})
}

func (s *Server) claimPage(w http.ResponseWriter, r *http.Request) {
	v, ok := s.principal(w, r)
	if !ok {
		return
	}
	var in core.ClaimQuery
	if !decode(w, r, &in) {
		return
	}
	s.forumRead(w, r, v, v.role == "admin" || v.role == "security", func(t *core.Tx, _ *http.Request) (any, error) { return t.Claim(in) })
}

func (s *Server) reader(audited bool) transaction {
	if audited {
		return s.Store.Write
	}
	return s.Store.View
}

func (s *Server) read(w http.ResponseWriter, r *http.Request, v viewer, run transaction, fn endpoint) {
	var data any
	err := run(r.Context(), v.p, func(t *core.Tx) error {
		if err := v.check(t, false); err != nil {
			return err
		}
		var err error
		data, err = fn(t, r)
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	send(w, 200, data)
}
func (s *Server) commandError(w http.ResponseWriter, r *http.Request, v viewer, write transaction, err error) {
	if errors.Is(err, core.ErrDenied) {
		_ = write(r.Context(), v.p, func(t *core.Tx) error {
			if err := v.check(t, false); err != nil {
				return err
			}
			t.Denial(r.Pattern)
			return nil
		})
	}
	fail(w, err)
}
func intervention(in any) bool {
	switch c := in.(type) {
	case core.Control:
		return c.Action == "pause" || c.Action == "stop"
	case core.SafetyChange:
		return c.Action == "freeze" || c.Action == "suspend"
	}
	return false
}

func command[T any](s *Server, stepUp bool, fn func(*core.Tx, string, T) (core.Receipt, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		viewer, ok := s.principal(w, r)
		if !ok {
			return
		}
		var in T
		if !decode(w, r, &in) {
			return
		}
		if viewer.terminal != "" && !viewer.terminalCommand(in) {
			fail(w, core.ErrDenied)
			return
		}
		// The combined local command requires both pins even on a
		// receipt replay. They can reject stale approval but grant no access.
		solve, combined := any(in).(localSolve)
		if combined && len(r.Header.Values("X-Ensemble-View")) != 1 {
			fail(w, core.ErrConflict)
			return
		}
		if values := r.Header.Values("X-Ensemble-Device"); combined || len(values) > 0 {
			if err := s.Store.View(r.Context(), viewer.p, func(t *core.Tx) error {
				if err := viewer.check(t, false); err != nil {
					return err
				}
				if !t.Actor.Admin() {
					return core.ErrDenied
				}
				if len(values) != 1 || !s.Config.Demo || s.DeviceBinding == "" || values[0] != s.DeviceBinding || (combined && solve.Binding != s.DeviceBinding) {
					return core.ErrConflict
				}
				return nil
			}); err != nil {
				fail(w, err)
				return
			}
		}
		write := s.Store.Write
		switch any(in).(type) {
		case core.NewThread, core.NewPost:
			write = s.forumTransaction(viewer, write)
		}
		if q, ok := any(&in).(*core.Question); ok && q.NeedsSnapshot() {
			err := s.Store.View(r.Context(), viewer.p, func(t *core.Tx) error {
				if err := viewer.check(t, false); err != nil {
					return err
				}
				return t.PrepareQuestion(r.Header.Get("Idempotency-Key"), r.PathValue("id"), q)
			})
			if err != nil {
				s.commandError(w, r, viewer, write, err)
				return
			}
		}
		needsFresh := stepUp
		if m, ok := any(in).(core.NewMission); ok && (m.Mode == core.Connected || m.Mode == core.Evaluation || m.Measurement != nil || len(m.ToolIDs) > 0 || m.ReviewSlots != 0 || m.ReviewLarge) {
			needsFresh = true
		}
		auditWrite := write
		if intervention(in) {
			// A route, draft or unverified session hint cannot request
			// priority. Check the credential now and in the transaction.
			if err := s.Store.View(r.Context(), viewer.p, func(t *core.Tx) error { return viewer.check(t, needsFresh) }); err != nil {
				fail(w, err)
				return
			}
			write = s.Store.Intervene
		}
		var result core.Receipt
		err := write(r.Context(), viewer.p, func(t *core.Tx) error {
			if err := viewer.check(t, needsFresh); err != nil {
				return err
			}
			if c, ok := any(in).(core.Control); ok && c.Action != "pause" && c.Action != "stop" {
				m, err := t.Mission(r.PathValue("id"))
				if err != nil {
					return err
				}
				if viewer.terminal != "" && (m.Mode != core.Local || m.LocalModel != "") {
					return core.ErrDenied
				}
				if m.Mode == core.Connected || m.Mode == core.Evaluation {
					if err := viewer.check(t, true); err != nil {
						return err
					}
				}
			}
			var err error
			result, err = t.Command(r.Header.Get("Idempotency-Key"), r.URL.Path, in, func() (core.Receipt, error) { return fn(t, r.PathValue("id"), in) })
			return err
		})
		if err != nil {
			s.commandError(w, r, viewer, auditWrite, err)
			return
		}
		send(w, 200, result)
	}
}

// The stream is an invalidation hint. Data must be fetched through current
// permissions. An old cursor can never authorize a cached response.
func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	v, ok := s.principal(w, r)
	if !ok {
		return
	}
	after := r.Header.Get("Last-Event-ID")
	if after == "" {
		after = r.URL.Query().Get("after")
	}
	cursor, _ := strconv.ParseInt(after, 10, 64)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	f, ok := w.(http.Flusher)
	if !ok {
		return
	}
	tick := time.NewTicker(900 * time.Millisecond)
	defer tick.Stop()
	for i := 0; i < 120; i++ {
		var head int64
		err := s.Store.View(r.Context(), v.p, func(t *core.Tx) error {
			if err := v.check(t, false); err != nil {
				return err
			}
			head = t.Head()
			return nil
		})
		if err != nil {
			return
		}
		if head > cursor {
			fmt.Fprintf(w, "id: %d\nevent: change\ndata: %d\n\n", head, head)
			cursor = head
		} else if i%15 == 0 {
			fmt.Fprint(w, ": live\n\n")
		}
		f.Flush()
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
		}
	}
}
