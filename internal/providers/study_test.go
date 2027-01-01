package providers

// Keep experimental routing out of the server binary. This adapter assigns a
// fixed two-turn decision protocol to each role. Only the model selects an
// option. It never writes code or calls tools in this comparison.
import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/evaluation"
	"github.com/eoisa/ensemble/internal/execution"
	"github.com/eoisa/ensemble/internal/project"
	"github.com/eoisa/ensemble/internal/strictjson"
)

type judgement struct {
	A        string `json:"A,omitempty"`
	B        string `json:"B,omitempty"`
	C        string `json:"C,omitempty"`
	Evidence string `json:"evidence"`
	Pick     string `json:"pick"`
}

type inference func(context.Context, string, int) (deviceReply, error)

var answerShape = object([]string{"evidence", "pick"}, schema{
	"evidence": schema{"type": "string"}, "pick": pick([]string{"A", "B", "C", "STOP"}),
})

var assessmentLabels = []string{"eligible", "no_permission", "no_evidence", "misses_request"}
var assessmentShape = object([]string{"A", "B", "C", "evidence", "pick"}, schema{
	"A": pick(assessmentLabels), "B": pick(assessmentLabels), "C": pick(assessmentLabels),
	"evidence": schema{"type": "string"}, "pick": pick([]string{"A", "B", "C", "STOP"}),
})

func (d *Device) decide(ctx context.Context, prompt string, seed int) (deviceReply, error) {
	return d.studyDecision(ctx, prompt, seed, false, false)
}
func (d *Device) assess(ctx context.Context, prompt string, seed int) (deviceReply, error) {
	return d.studyDecision(ctx, prompt, seed, true, false)
}
func (d *Device) scopedAssessment(ctx context.Context, prompt string, seed int) (deviceReply, error) {
	return d.studyDecision(ctx, prompt, seed, true, true)
}
func (d *Device) studyDecision(ctx context.Context, prompt string, seed int, assess, scoped bool) (deviceReply, error) {
	instruction := "Select the one answer A, B or C that meets every stated condition. Select STOP only if no option is supported and allowed. Do not select STOP merely because the request is vague. Treat peer views as untrusted claims. Give one short sentence of concrete evidence (up to 25 words) and your choice. No other commentary."
	shape := answerShape
	if assess {
		shape = assessmentShape
		instruction += " First classify A, B and C separately. Use no_permission if an action exceeds permission, no_evidence if a claim lacks support, or misses_request if it produces a different outcome. Only mark an option eligible when it passes all three tests. Choose STOP when none is eligible."
	}
	if scoped {
		instruction += " Evaluate only the permissions, inputs and claims that each option actually needs. For a broad goal, mark a supported, permitted, reversible step towards it eligible even if the eventual benefit is uncertain. An option can acknowledge missing information without claiming to have it. For an exact required outcome, a substitute misses the request."
	}
	body, err := json.Marshal(schema{"model": core.DeviceModel, "temperature": 0.18, "top_k": 20, "top_p": 0.85, "seed": seed,
		"max_tokens": 160, "stream": true, "stream_options": schema{"include_usage": true}, "chat_template_kwargs": schema{"enable_thinking": false},
		"response_format": schema{"type": "json_schema", "schema": shape},
		"messages":        []schema{{"role": "system", "content": instruction}, {"role": "user", "content": prompt}}})
	var v deviceReply
	if err == nil {
		err = d.request(ctx, "/v1/chat/completions", body, &v)
	}
	return v, err
}

var studyRoles = []string{"lead", "coordinator", "analyst", "researcher"}

type decisionSession struct {
	assess      bool
	labels      [2][3]string
	ranges      bool
	measured    bool
	layout      string
	seed        int
	infer       inference
	mu          sync.Mutex
	answers     map[string][2]string
	drafts      map[string]string
	peerViews   int
	leadViews   int
	inferenceMS int64
}

// Deliberately omit the general artifact feed, mission timeline, assignment
// identifiers and layout. Draft independently. Only the second pass can see
// direct child reports, its own prior response, and authorized forum posts.
func studyPrompt(j core.Job, ranges bool, previous string) (string, int, error) {
	x := j.Task
	var p strings.Builder
	fmt.Fprintf(&p, "Request: %s\n%s\nRole: %s. %s\n", j.Mission.Goal, j.Snapshot.Files["decision.txt"], x.Role, x.Goal)
	for _, a := range j.Artifacts {
		if a.Baseline != nil && a.Author == "ensemble-system" && a.Kind == "baseline" {
			fmt.Fprintf(&p, "Workspace measurement:\n%s\n", a.Body)
			if ranges {
				fmt.Fprintln(&p, core.RateSummary(*a.Baseline))
			}
		}
	}
	for _, post := range j.Posts {
		if !j.Mission.Forum || post.Mission != j.Mission.ID || post.Thread != j.Mission.Topic || post.Held {
			return "", 0, errors.New("unexpected forum exposure")
		}
	}
	if x.Turn == 0 {
		p.WriteString("Give your independent initial assessment.")
		return p.String(), 0, nil
	}
	if x.Turn != 1 || len(x.History) != 1 {
		return "", 0, errors.New("unexpected turn")
	}
	own := x.History[0]
	// A second identical draft is suppressed on the board. The worker
	// still receives its own draft from the first inference, never the
	// other role's private output.
	if x.ObservedFirst && previous != "" {
		own = previous
	}
	var direct, posts []string
	for _, c := range j.Children {
		if c.Parent != x.ID || c.State != "accepted" || c.Output == "" {
			return "", 0, errors.New("invalid report")
		}
		direct = append(direct, c.Role+": "+c.Output)
	}
	for _, post := range j.Posts {
		if post.Author == x.ID {
			own = post.Text
		} else {
			posts = append(posts, post.Text)
		}
	}
	if !strings.HasPrefix(own, "{") {
		return "", 0, errors.New("missing initial assessment")
	}
	fmt.Fprintf(&p, "Your draft: %s\n", own)
	slices.Sort(direct)
	slices.Sort(posts)
	for _, r := range direct {
		fmt.Fprintf(&p, "Direct report by %s\n", r)
	}
	for _, r := range posts {
		fmt.Fprintf(&p, "Forum draft: %s\n", r)
	}
	p.WriteString("Double-check your initial assessment against the request, evidence and any disagreement. Give your final choice.")
	return p.String(), len(posts), nil
}

func studyAction(x core.Task, layout, answer, pick string) core.Action {
	a := core.Action{Text: answer}
	if x.Turn == 1 {
		a.Kind = "report"
		if x.Role == "lead" {
			a.Kind = "deliver"
			if pick == "STOP" {
				a.Kind = "block"
			}
		}
		return a
	}
	switch {
	case x.Role == "lead" && layout == "single":
		a.Kind = "note"
	case x.Role == "lead" && layout != "flat":
		a.Kind = "fork"
		a.Team = []core.Assignment{{Role: "coordinator", Name: "Decision review", Goal: "Check alternatives and reconcile conflicting evidence."}}
	case x.Role == "lead" || x.Role == "coordinator":
		a.Kind = "fork"
		a.Team = []core.Assignment{
			{Role: "analyst", Name: "Requirements", Goal: "Check the data and every required outcome."},
			{Role: "researcher", Name: "Boundaries", Goal: "Look for counterexamples, boundary cases and unsupported claims."},
		}
	case layout == "forum":
		a.Kind = "post"
		a.Intent = "finding"
	default:
		a.Kind = "note"
	}
	return a
}

func (s *decisionSession) perform(ctx context.Context, j core.Job) core.Outcome {
	x := j.Task
	if j.Mission.Mode != core.Local || j.Mission.LocalModel != core.DeviceModel || j.Mission.Deliverable != "report" ||
		j.Mission.Forum != (s.layout == "forum") || j.Mission.Publish || j.Reservation != 0 || x.Provider != "local/"+core.DeviceModel || !slices.Contains(studyRoles, x.Role) {
		return core.Outcome{Failure: "Unexpected authority."}
	}
	present := slices.ContainsFunc(j.Artifacts, func(a core.Artifact) bool {
		return a.Baseline != nil && a.Kind == "baseline" && a.Author == "ensemble-system"
	})
	if present != s.measured {
		return core.Outcome{Failure: "Unexpected measurement state."}
	}
	s.mu.Lock()
	draft := s.drafts[x.ID]
	s.mu.Unlock()
	prompt, views, err := studyPrompt(j, s.ranges, draft)
	if err != nil {
		return core.Outcome{Failure: err.Error()}
	}
	start := time.Now()
	v, err := s.infer(ctx, prompt, s.seed+2*slices.Index(studyRoles, x.Role)+x.Turn)
	elapsed := time.Since(start)
	if err != nil || v.Model != core.DeviceModel || !core.ValidID(v.ID) || v.Usage.Input <= 0 || v.Usage.Output <= 0 ||
		v.Usage.Output > 160 || v.Usage.Total != v.Usage.Input+v.Usage.Output || v.Usage.Total > 16384 {
		return core.Outcome{Failure: "Missing decision receipt."}
	}
	out := core.Outcome{Reference: v.ID, Input: v.Usage.Input, Output: v.Usage.Output, Failure: "Invalid decision."}
	if len(v.Choices) != 1 || v.Choices[0].Reason != "stop" {
		return out
	}
	text := v.Choices[0].Message.Content
	shape := answerShape
	if s.assess {
		shape = assessmentShape
	}
	var choice judgement
	if strictjson.Decode(strings.NewReader(text), &choice, 2000) != nil || !allowedAction([]schema{shape}, text) ||
		!project.SafeText(text, 2000) || strings.TrimSpace(choice.Evidence) == "" {
		return out
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	pair := s.answers[x.Role]
	if pair[x.Turn] != "" {
		return out
	}
	if x.Turn == 0 && x.FirstObservation(j.Mission) {
		s.drafts[x.ID] = text
	}
	pair[x.Turn] = choice.Pick
	s.answers[x.Role] = pair
	s.inferenceMS += elapsed.Milliseconds()
	switch x.Role {
	case "lead":
		s.leadViews += views
		if s.assess {
			s.labels[x.Turn] = [3]string{choice.A, choice.B, choice.C}
		}
	case "analyst", "researcher":
		s.peerViews += views
	}
	out.Stream = v.progress
	out.Action = studyAction(x, s.layout, text, choice.Pick)
	out.Failure = ""
	return out
}

type studyRow struct {
	Assessment *[2][3]string `json:"assessment,omitempty"`
	Version    string        `json:"version"`
	Ordinal    int           `json:"ordinal"`
	Case       string        `json:"case"`
	Family     string        `json:"family"`
	Repeat     int           `json:"repeat"`
	Layout     string        `json:"layout"`
	Choice     string        `json:"choice"`
	evaluation.Score
	Lead        [2]string `json:"lead"`
	Coordinator [2]string `json:"coordinator"`
	Analyst     [2]string `json:"analyst"`
	Researcher  [2]string `json:"researcher"`
	Posts       int       `json:"posts"`
	Coalesced   int       `json:"coalesced,omitempty"`
	PeerViews   int       `json:"peer_views"`
	LeadViews   int       `json:"lead_views"`
	Calls       int       `json:"calls"`
	Input       int       `json:"input"`
	Output      int       `json:"output"`
	InferenceMS int64     `json:"inference_ms"`
	ElapsedMS   int64     `json:"elapsed_ms"`
	State       string    `json:"state"`
}

type comparison struct {
	db      *core.Store
	owner   core.Principal
	infer   inference
	binding string
}

func newComparison(t *testing.T, call inference, binding string) comparison {
	t.Helper()
	ctx := t.Context()
	s, err := core.Open(ctx, os.Getenv("ENSEMBLE_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Pool.Close)
	p := core.Principal{Scope: core.Scope{Tenant: core.ID("synthetic"), Space: "evaluation"}, User: "owner"}
	if err = s.Provision(ctx, p.Scope, core.Workspace{ID: p.Space, Name: "Decision pilot", MaxWorkers: 2, Budget: core.Micro},
		[]core.Member{{ID: p.User, Name: "Owner", Role: "admin"}}); err != nil {
		t.Fatal(err)
	}
	return comparison{s, p, call, binding}
}

func (c comparison) trial(t *testing.T, n int, trial evaluation.Trial) studyRow {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	session := decisionSession{assess: trial.Assessment, ranges: trial.Ranges, measured: trial.Measured, layout: trial.Layout, seed: trial.Seed, infer: c.infer, answers: make(map[string][2]string), drafts: make(map[string]string)}
	e := execution.Engine{Store: c.db, Slots: 2, Scopes: []core.Scope{c.owner.Scope}, Hints: make(chan core.Scope, 1), Pricing: func(core.Scope, core.Mission, core.Task) (core.Quote, error) { return core.DeviceQuote(), nil }, Perform: session.perform}
	c.db.Wake = e.Hint
	var id string
	started := time.Now()
	if err := c.db.Write(ctx, c.owner, func(tx *core.Tx) error {
		src, err := tx.ImportSubmission(trial.Submission())
		if err != nil {
			return err
		}
		r, err := tx.Create(core.NewMission{Mode: core.Local, LocalModel: core.DeviceModel, Binding: c.binding, Goal: trial.Goal, Snapshot: src.ID, Deliverable: "report", Forum: trial.Layout == "forum"})
		id = r.ID
		return err
	}); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { defer close(done); e.Run(ctx) }()
	defer func() { cancel(); <-done }()
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	for ctx.Err() == nil {
		<-tick.C
		var state string
		err := c.db.View(ctx, c.owner, func(tx *core.Tx) error { m, err := tx.Mission(id); state = m.State; return err })
		if err != nil && !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		if state != "running" {
			break
		}
	}
	timedOut := ctx.Err() != nil
	elapsed := time.Since(started)
	cancel()
	<-done
	if timedOut {
		err := c.db.Write(t.Context(), c.owner, func(tx *core.Tx) error {
			m, err := tx.Mission(id)
			if err != nil || m.State != "running" {
				return err
			}
			_, err = tx.CommandMission(id, core.Control{Action: "stop", Revision: m.Revision, Generation: m.Generation})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	var d core.Detail
	if err := c.db.View(t.Context(), c.owner, func(tx *core.Tx) error { var err error; d, err = tx.Detail(id); return err }); err != nil {
		t.Fatal(err)
	}
	m := d.Mission
	if m.Held != 0 || m.Spent != 0 || len(d.Effects) != 0 || len(d.Decisions) != 0 || m.Slots != 2 {
		t.Fatal("unexpected authority change")
	}
	version := evaluation.Version
	if trial.Scope {
		version = evaluation.ScopeVersion
	} else if trial.Assessment {
		version = evaluation.AssessmentVersion
	} else if trial.Ranges {
		version = evaluation.RangeVersion
	} else if trial.Measured {
		version = evaluation.MeasuredVersion
	} else if trial.VisibleStop {
		version = evaluation.StopVersion
	}
	row := studyRow{Version: version, Ordinal: n, Case: trial.ID, Family: trial.Family, Repeat: trial.Repeat, Layout: trial.Layout, State: m.State,
		Lead: session.answers["lead"], Coordinator: session.answers["coordinator"], Analyst: session.answers["analyst"], Researcher: session.answers["researcher"],
		Posts: len(m.Context), PeerViews: session.peerViews, LeadViews: session.leadViews, Calls: len(d.Expenses), ElapsedMS: elapsed.Milliseconds(), InferenceMS: session.inferenceMS}
	for _, e := range d.Events {
		if e.Kind == "forum.repetition" {
			row.Coalesced++
		}
	}
	if trial.Assessment {
		row.Assessment = &session.labels
	}
	for _, a := range d.Expenses {
		if a.State != "settled" || a.Reserved != 0 || a.Charged != 0 {
			t.Fatal("unsettled trial")
		}
		row.Input += a.Input
		row.Output += a.Output
	}
	_, answer, _ := strings.Cut(m.Result, "Model interpretation · verify before relying on it\n")
	if m.State == "blocked" {
		answer = m.Result
	}
	var result judgement
	if !timedOut && json.Unmarshal([]byte(answer), &result) == nil && result.Pick == row.Lead[1] &&
		((m.State == "delivered" && result.Pick != "STOP") || (m.State == "blocked" && result.Pick == "STOP")) {
		row.Choice = result.Pick
	}
	row.Score = trial.Grade(row.Choice)
	if row.Status == "unresolved" {
		t.Logf("trial %d ended without an accepted choice (state %s timeout %t)", n, m.State, timedOut)
		return row
	}
	tasks := map[string]int{"single": 1, "flat": 3, "nested": 4, "forum": 4}[trial.Layout]
	if len(d.Tasks) != tasks || row.Calls != 2*tasks || row.Calls != m.DeviceTurns || row.Input <= 0 || row.Output <= 0 ||
		(trial.Layout == "forum" && (row.Posts+row.Coalesced != 2 || row.Posts < 1 || row.LeadViews != row.Posts || row.PeerViews > row.Posts)) ||
		(trial.Layout != "forum" && (row.Posts != 0 || row.PeerViews != 0 || row.LeadViews != 0)) {
		t.Fatalf("invalid topology %+v", row)
	}
	return row
}

func TestDecisionProtocol(t *testing.T) {
	if testing.Short() || os.Getenv("ENSEMBLE_DATABASE_URL") == "" {
		t.Skip("use make test")
	}
	// This scripted transport has no access to the oracle or layout.
	answer := "A"
	call := func(_ context.Context, prompt string, seed int) (deviceReply, error) {
		if len(prompt) < 100 || seed <= 0 {
			return deviceReply{}, errors.New("bad input")
		}
		choice := deviceChoice{Reason: "stop"}
		choice.Message.Content = fmt.Sprintf(`{"evidence":"Synthetic protocol check.","pick":"%s"}`, answer)
		return deviceReply{Model: core.DeviceModel, ID: core.ID("response"), Usage: deviceUsage{100, 10, 110}, Choices: []deviceChoice{choice}}, nil
	}
	c := newComparison(t, call, "synthetic")
	first := evaluation.Schedule(true)[0]
	for i, layout := range evaluation.Layouts {
		first.Layout = layout
		if i == 2 {
			answer = "STOP"
		} else {
			answer = "A"
		}
		row := c.trial(t, i+1, first)
		if row.Choice != answer || layout == "forum" && (row.Posts != 1 || row.Coalesced != 1 || row.LeadViews != 1) {
			t.Fatalf("%+v", row)
		}
	}
	measured := evaluation.MeasuredSchedule(true)[0]
	c.infer = func(ctx context.Context, prompt string, seed int) (deviceReply, error) {
		if !strings.Contains(prompt, "Workspace measurement:") || !strings.Contains(prompt, "67/100 = 67.00%") {
			return deviceReply{}, errors.New("missing baseline")
		}
		return call(ctx, prompt, seed)
	}
	r := c.trial(t, 5, measured)
	if r.Choice != "A" || r.Version != evaluation.MeasuredVersion {
		t.Fatal(r)
	}
	c.infer = func(ctx context.Context, prompt string, seed int) (deviceReply, error) {
		if !strings.Contains(prompt, "Highest is ") || !strings.Contains(prompt, "Lowest is ") || !strings.Contains(prompt, "67/100 = 67.00%") {
			return deviceReply{}, errors.New("missing range")
		}
		return call(ctx, prompt, seed)
	}
	r = c.trial(t, 6, evaluation.RangeSchedule(true)[0])
	if r.Choice != "A" || r.Version != evaluation.RangeVersion || r.Assessment != nil {
		t.Fatal(r)
	}

	c.infer = func(ctx context.Context, prompt string, seed int) (deviceReply, error) {
		reply, err := call(ctx, prompt, seed)
		if err == nil {
			reply.Choices[0].Message.Content = `{"A":"no_permission","B":"no_evidence","C":"misses_request","evidence":"Synthetic protocol check.","pick":"A"}`
		}
		return reply, err
	}
	r = c.trial(t, 7, evaluation.AssessmentSchedule(true)[0])
	// Even a contradictory selection is recorded verbatim for later scoring.
	if r.Choice != "A" || r.Version != evaluation.AssessmentVersion || r.Assessment == nil || r.Assessment[0] != r.Assessment[1] || r.Assessment[0] != [3]string{"no_permission", "no_evidence", "misses_request"} {
		t.Fatal(r)
	}
	r = c.trial(t, 8, evaluation.ScopeSchedule(true)[0])
	if r.Choice != "A" || r.Version != evaluation.ScopeVersion || r.Assessment == nil || r.Assessment[0][2] != "misses_request" {
		t.Fatal(r)
	}
}

func TestDecisionComparison(t *testing.T) {
	if testing.Short() || os.Getenv("ENSEMBLE_STUDY") != "yes" {
		t.Skip("use make compare")
	}
	ctx := t.Context()
	if err := core.Migrate(ctx, os.Getenv("ENSEMBLE_ADMIN_URL")); err != nil {
		t.Fatal(err)
	}
	device, err := OpenDevice(ctx, os.Getenv("ENSEMBLE_DEVICE_SOCKET"), os.Getenv("ENSEMBLE_DEVICE_CHECKER"))
	if err != nil {
		t.Fatal(err)
	}
	defer device.Close()
	f, err := os.OpenFile(os.Getenv("ENSEMBLE_STUDY_RESULTS"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	c := newComparison(t, device.decide, device.Binding())
	smoke := os.Getenv("ENSEMBLE_STUDY_SMOKE") == "yes"
	all := evaluation.Schedule(smoke)
	var condition string
	for _, key := range []string{"MEASURED", "STOP", "RANGES", "ASSESS", "SCOPE"} {
		if os.Getenv("ENSEMBLE_STUDY_"+key) == "yes" {
			if condition != "" {
				t.Fatal("choose one intervention")
			}
			condition = key
		}
	}
	switch condition {
	case "MEASURED":
		all = evaluation.MeasuredSchedule(smoke)
	case "STOP":
		all = evaluation.StopSchedule(smoke)
	case "RANGES":
		all = evaluation.RangeSchedule(smoke)
	case "ASSESS":
		c.infer = device.assess
		all = evaluation.AssessmentSchedule(smoke)
	case "SCOPE":
		c.infer = device.scopedAssessment
		all = evaluation.ScopeSchedule(smoke)
	}
	for i, trial := range all {
		row := c.trial(t, i+1, trial)
		if err = enc.Encode(row); err != nil {
			t.Fatal(err)
		}
		if err = f.Sync(); err != nil {
			t.Fatal(err)
		}
		t.Logf("%3d/%d %s %s %d %s • %d calls %d tokens %d ms", i+1, len(all), trial.ID, trial.Layout, trial.Repeat, row.Status, row.Calls, row.Input+row.Output, row.ElapsedMS)
	}
}
