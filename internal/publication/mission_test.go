package publication

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/execution"
	"github.com/eoisa/ensemble/internal/project"
	"github.com/eoisa/ensemble/internal/providers"
	"github.com/eoisa/ensemble/internal/testkit"
)

// Deterministic peers for an end-to-end connector exercise. Only the two
// model transports and the remote repository are substituted. The engine,
// ledger, worker messages, protected WASI checks and broker all run normally.
type modelPeers struct {
	report                 bool
	paired                 bool
	portfolio              bool
	local                  *localPeer
	joint, repair          bool
	prior                  []string
	inspect                func([]byte, turn)
	t                      *testing.T
	turns                  map[string]int
	requests, open, claude int
	selected               string
}
type turn struct {
	Permissions                    core.Grant
	FileCount                      int
	Files, Editable                []string
	IntegrationChoices             []core.Action
	FailedCI                       map[string]string
	PriorPatch                     string
	Correction                     int
	Prerequisites                  []core.Prerequisite
	Role, Assignment, MissionTopic string
	History                        []string
	Forum                          []core.Post
	Children                       []core.Task
	Evidence                       []core.Artifact
}

func (s *modelPeers) RoundTrip(req *http.Request) (*http.Response, error) {
	s.requests++
	var in struct {
		System, Instructions string
		Input                string
		Model                string
		Messages             []struct{ Content string }
		Store                *bool
	}
	rawInput, err := io.ReadAll(req.Body)
	if err != nil {
		s.t.Fatal(err)
	}
	if err := json.Unmarshal(rawInput, &in); err != nil {
		s.t.Fatal(err)
	}
	var prompt string
	switch req.URL.Host {
	case "api.openai.com":
		s.open++
		if in.Store == nil || *in.Store || req.Header.Get("Authorization") != "Bearer "+os.Getenv("ENSEMBLE_PILOT_OPENAI") || req.Header.Get("x-api-key") != "" {
			s.t.Fatal("OpenAI isolation")
		}
		prompt = in.Input
	case "api.anthropic.com":
		s.claude++
		if len(in.Messages) != 1 || req.Header.Get("x-api-key") != os.Getenv("ENSEMBLE_PILOT_ANTHROPIC") || req.Header.Get("Authorization") != "" {
			s.t.Fatal("Anthropic isolation")
		}
		prompt = in.Messages[0].Content
	default:
		s.t.Fatal("unexpected service", req.URL.Host)
	}
	var inTurn turn
	if err := json.Unmarshal([]byte(prompt), &inTurn); err != nil {
		s.t.Fatal(err)
	}
	if (inTurn.Role == "builder" || inTurn.Role == "reviewer") != (in.Input == "") {
		s.t.Fatal("incorrect routing", inTurn.Role)
	}
	if strings.Contains(prompt, "RAW-LOG-CONTENT") {
		s.t.Fatal("CI output reached model")
	}
	s.inspect(rawInput, inTurn)
	s.turns[inTurn.Role]++
	if s.local == nil && !s.report && inTurn.Role == "reviewer" && s.turns["reviewer"] == 1 {
		return &http.Response{StatusCode: 429, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("{}"))}, nil
	}
	var b []byte
	inTokens, outTokens := 1000, 100
	if s.local == nil {
		b, _ = json.Marshal(s.decide(inTurn))
	} else {
		if s.local.secondary != nil {
			other := inTurn.Role == "builder" || inTurn.Role == "reviewer"
			if other != (req.URL.Host == "api.anthropic.com") {
				s.t.Fatal("wrong role on mixed model envelope")
			}
		}
		b, inTokens, outTokens = s.local.infer(req.Context(), s.t, in.System+in.Instructions, prompt, inTurn.Role)
		var proposal core.Action
		if json.Unmarshal(b, &proposal) == nil && proposal.Kind == "deliver" {
			s.selected = proposal.Artifact
		}
	}
	reply := obj{"model": in.Model, "id": fmt.Sprintf("response_%d", s.requests), "usage": obj{"input_tokens": inTokens, "output_tokens": outTokens}}
	if in.Input == "" {
		reply["stop_reason"] = "end_turn"
		reply["content"] = []obj{{"type": "text", "text": string(b)}}
	} else {
		reply["status"] = "completed"
		reply["output"] = []obj{{"type": "message", "content": []obj{{"type": "output_text", "text": string(b)}}}}
	}
	raw, _ := json.Marshal(reply)
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(raw)))}, nil
}

func (s *modelPeers) decide(v turn) core.Action {
	if s.report {
		return s.investigate(v)
	}
	if s.repair && v.Correction > 0 {
		return s.correct(v)
	}
	if s.paired {
		return s.combineStatements(v)
	}
	if s.joint {
		return s.coordinate(v)
	}
	n := s.turns[v.Role]
	var failed, passed string
	for _, a := range v.Evidence {
		if a.Kind != "verdict" {
			continue
		}
		if a.Passed && strings.Contains(a.Body, "Candidate 3/3") {
			passed = a.Verifies
		}
		if !a.Passed && strings.Contains(a.Body, "Candidate 2/3") {
			failed = a.Verifies
		}
	}
	const file = "welcome.json"
	switch v.Role {
	case "lead":
		switch n {
		case 1:
			return core.Action{Kind: "fork", Assumption: &core.Assumption{Premise: "An invitation may lose the destination during login.", Alternative: "The original invitation may have expired.", Check: "Compare the return destination and consent checks for active and expired invitations."}, After: map[string][]string{"Check policy": {"Challenge"}}, Text: "I’ll assume invitation continuity is the goal and preserve access and consent.", Team: []core.Assignment{
				{Role: "analyst", Name: "Check policy", Goal: "Measure the current destination setting."},
				{Role: "reviewer", Name: "Challenge", Goal: "Check membership and consent constraints independently."},
			}}
		case 2:
			if len(v.Forum) != 1 || len(v.Children) != 2 || v.Forum[0].Attempt == "" {
				s.t.Fatal("missing forum or research evidence")
			}
			return core.Action{Kind: "fork", Text: "Implement and test the reversible policy update.", Team: []core.Assignment{{Role: "coordinator", Name: "Repair", Goal: "Integrate a verified fix."}}}
		case 3:
			if failed == "" || passed == "" || passed == failed {
				s.t.Fatal("missing independent evidence")
			}
			s.selected = passed
			return core.Action{Kind: "deliver", Artifact: passed, Text: "Destination, membership and consent passed. Live activation remains unmeasured."}
		}
	case "analyst":
		if len(v.Prerequisites) != 1 || v.Prerequisites[0].Name != "Challenge" || v.Prerequisites[0].Evidence == "" || s.turns["reviewer"] != 2 {
			s.t.Fatal("analyst did not wait for independent review and its evidence")
		}
		switch n {
		case 1:
			return core.Action{Kind: "read", Path: file}
		case 2:
			if len(v.History) != 1 || !strings.Contains(v.History[0], `"restoreInvitation": false`) {
				s.t.Fatal("incomplete read")
			}
			return core.Action{Kind: "post", Thread: v.MissionTopic, Intent: "finding", Text: "Invitation restoration is disabled in this policy."}
		case 3:
			return core.Action{Kind: "report", Text: "The destination is lost when restoration is disabled."}
		}
	case "reviewer":
		if len(v.Forum)+len(v.Children)+len(v.Evidence)+len(v.Prerequisites) != 0 {
			s.t.Fatal("independent reviewer primed by peer results")
		}
		return core.Action{Kind: "report", Text: "Restoration must preserve membership and consent."}
	case "coordinator":
		if n == 3 && failed != "" && passed != "" {
			return core.Action{Kind: "report", Text: "Independent checks rejected the first edit and passed the corrected version."}
		}
		if n == 2 && (failed == "" || passed != "") {
			s.t.Fatal("repair without a failed check")
		}
		if n <= 2 {
			return core.Action{Kind: "fork", Team: []core.Assignment{{Role: "builder", Name: fmt.Sprintf("Candidate %d", n), Goal: "Restore the invitation without changing membership or consent."}}}
		}
	case "builder":
		if n == 1 || n == 3 {
			return core.Action{Kind: "read", Path: file}
		}
		if len(v.History) == 0 || !strings.Contains(v.History[0], `"checkMembership": true`) {
			s.t.Fatal("builder has no original source")
		}
		edit := project.Edit{Path: file, Before: `"restoreInvitation": false`, After: `"restoreInvitation": true`}
		if n == 2 {
			edit.Before += ",\n  \"checkMembership\": true"
			edit.After += ",\n  \"checkMembership\": false"
		} else if failed == "" {
			s.t.Fatal("failed evidence missing during repair")
		}
		return core.Action{Kind: "patch", Text: "Candidate for independent evaluation", Edits: []project.Edit{edit}}
	}
	s.t.Fatal("unexpected model turn", v.Role, n)
	return core.Action{}
}

func TestConnectedMission(t *testing.T) { runConnectedMission(t, "standard") }

func runConnectedMission(t *testing.T, scenario string) {
	t.Helper()
	ownerChecks := strings.HasPrefix(scenario, "owner-")
	paired := scenario == "same-file" || scenario == "same-file-model"
	portfolio := ownerChecks || scenario == "portfolio" || scenario == "portfolio-model" || scenario == "joint-model" || paired
	joint, repair := ownerChecks || scenario == "joint" || scenario == "portfolio" || scenario == "same-file" || scenario == "joint-model", scenario == "repair"
	if testing.Short() || os.Getenv("ENSEMBLE_DATABASE_URL") == "" {
		t.Skip("use make test")
	}
	t.Setenv("ENSEMBLE_PILOT_OPENAI", core.ID("fake"))
	t.Setenv("ENSEMBLE_PILOT_ANTHROPIC", core.ID("fake"))
	broker, remote, _ := fixtureBroker(t)
	w := &broker.Config.Workspaces[0]
	w.Tenant = core.ID("pilot")
	route := config.Route{AccountID: core.ID("pilot"), KeyDigest: core.Digest([]byte(os.Getenv("ENSEMBLE_PILOT_OPENAI"))), Provider: "openai", Model: "demo-open", Secret: "ENSEMBLE_PILOT_OPENAI", InputRate: 2_000_000, OutputRate: 10_000_000, MaxInput: 32000, MaxOutput: 4096, Tokens: 1_000_000, Requests: 100, Concurrency: 8}
	other := route
	other.AccountID = core.ID("pilot")
	other.KeyDigest = core.Digest([]byte(os.Getenv("ENSEMBLE_PILOT_ANTHROPIC")))
	other.Provider, other.Model, other.Secret = "anthropic", "demo-claude", "ENSEMBLE_PILOT_ANTHROPIC"
	w.Routes = map[string]config.Route{"lead": route, "coordinator": route, "analyst": route, "builder": other, "reviewer": other}
	if repair {
		w.GitHub.RepairLimit = 2
		w.GitHub.RepairHints = map[string]string{"test": "Preserve language and time zone"}
	}
	var src project.Snapshot
	var approved config.Sandbox
	var evidence *pilotEvidence
	var files []string
	if portfolio {
		src, approved, evidence = stagePortfolio(t, scenario == "portfolio-model", paired)
		if ownerChecks {
			approved.Function.Holdout = stageOwnerChecks(t, scenario)
		}
		files = src.Paths()
		remote.baseCommit = src.Base
	} else {
		path := filepath.Join(t.TempDir(), "checker.wasm")
		checker, sourceFile := "checker", "snapshot.json"
		files = []string{"welcome.json"}
		if joint {
			checker, sourceFile, files = "teamcheck", "team-onboarding.json", []string{"entry.json", "resume.json"}
		}
		build := exec.Command("go", "build", "-o", path, "../../examples/"+checker)
		build.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm", "CGO_ENABLED=0")
		if b, err := build.CombinedOutput(); err != nil {
			t.Fatalf("build checker %v %s", err, b)
		}
		mod, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile("../../examples/" + sourceFile)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, &src); err != nil {
			t.Fatal(err)
		}
		src.Base = baseID
		approved = config.Sandbox{Module: path, Digest: core.Digest(mod)}
	}
	s, err := core.Open(t.Context(), os.Getenv("ENSEMBLE_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Pool.Close()
	p := core.Principal{Scope: w.Scope, User: "owner"}
	var audience testkit.Audience
	var verifyHTTP func(core.Detail)
	var split *splitStores
	if ownerChecks && os.Getenv("ENSEMBLE_HOSTED_SPLIT") == "yes" {
		split = &splitStores{}
	}
	if scenario == "hosted" || scenario == "inference" || portfolio {
		s, remote.mission, verifyHTTP = hostedLaunch(t, s, broker.Config, src, approved, files, scenario == "hosted", split, remote, evidence)
		if ownerChecks {
			// Inspect ordinary JSON plus decoded Git blob content.
			markers := testkit.Audience{Aggregate: ownerMarker, Output: approved.Function.Holdout.SHA256}
			remote.inspect = func(r *http.Request) { markers.InspectGitHub(t, r) }
		}
		if scenario == "owner-changed" {
			if err := os.WriteFile(approved.Function.Holdout.File, []byte("{}"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	} else {
		if err = s.Provision(t.Context(), p.Scope, core.Workspace{ID: w.Space, Name: "Pilot", Budget: 5_000_000, MaxWorkers: 32}, testkit.AudienceMembers(p)); err != nil {
			t.Fatal(err)
		}
		audience = testkit.NewAudience(t, s, p)
		remote.inspect = func(r *http.Request) { audience.InspectGitHub(t, r) }
		if err = s.Write(t.Context(), p, func(tx *core.Tx) error {
			source, err := tx.Import(src)
			if err != nil {
				return err
			}
			w.GitHub.Snapshot = source.ID
			w.GitHub.Files = files
			approved.Snapshot = source.ID
			w.Sandbox = &approved
			if err := providers.Validate(broker.Config); err != nil {
				return err
			}
			if err := Validate(broker.Config); err != nil {
				return err
			}
			r, err := tx.Create(core.NewMission{Goal: "Make onboarding better.", Mode: core.Connected, Roles: []string{"lead", "builder", "analyst", "coordinator", "reviewer"}, RepairLimit: w.GitHub.RepairLimit, Snapshot: source.ID, Binding: w.Binding(), Providers: []string{"anthropic", "openai"}, Editable: files, Forum: true, Follow: []string{audience.Topic}, Publish: true, Budget: core.Micro})
			remote.mission = r.ID
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	remote.file = files[0]
	if joint && !paired {
		remote.secondFile = files[1]
		remote.secondBefore = src.Files[files[1]]
		remote.secondAfter = updatedFixture(remote.secondFile, remote.secondBefore)
	}
	remote.before = src.Files[remote.file]
	remote.after = updatedFixture(remote.file, remote.before)
	if repair {
		remote.ci = &remoteCI{drop: true, expected: []string{
			strings.Replace(remote.after, "true,", `true, "keepLocale": true,`, 1),
			strings.Replace(remote.after, "true,", `true, "keepLocale": true, "keepTimeZone": true,`, 1),
		}}
	}
	remote.dropped = true
	tasks, releases := s, s
	if split != nil {
		tasks, releases = split.tasks, split.publisher
	}
	broker.Authorize = func(ctx context.Context, d core.Dispatch) error {
		remote.gates++
		return releases.AuthorizeRelease(ctx, d)
	}
	peers := &modelPeers{paired: paired, portfolio: portfolio, joint: joint, repair: repair, t: t, turns: map[string]int{}}
	processes := os.Getenv("ENSEMBLE_TEST_CHILD_BINARY") != ""
	if processes && (split == nil || !ownerChecks) {
		t.Fatal("expected an isolated owner test")
	}
	// At the transport boundary, independently read what was approved.
	// Even a rate-limited request must already have an immutable manifest.
	peers.inspect = func(raw []byte, turn turn) {
		if ownerChecks {
			checkOwnerBoundary(t, raw, approved)
		}
		if portfolio {
			for _, bad := range []string{"examples/intake/profile.js", approved.Function.SHA256, "verifier.json", `\"cases\"`, `\"expect\"`, `\\"cases\\"`, `\\"expect\\"`} {
				if strings.Contains(string(raw), bad) {
					t.Fatal("private suite or excluded area in a model request")
				}
			}
		}
		if audience.Output != "" {
			audience.Check(t, raw, true)
		}
		if err := s.View(t.Context(), p, func(tx *core.Tx) error {
			view, err := tx.Detail(remote.mission)
			if err != nil {
				return err
			}
			matches := 0
			for _, charge := range view.Expenses {
				if charge.State != "held" {
					continue
				}
				record, err := tx.Inputs(charge.Attempt)
				if err != nil {
					return err
				}
				seal := record.Request
				if processes && (seal == nil || seal.Digest != core.Digest(raw)) {
					continue
				}
				if seal == nil || seal.Digest != core.Digest(raw) || seal.Bytes != len(raw) || len(seal.Forum) != len(turn.Forum) {
					return fmt.Errorf("unmatched transport receipt for role %s", turn.Role)
				}
				if joint && portfolio && !paired && turn.Role == "builder" {
					path := record.Target
					if path == "" || turn.Permissions.Target != path || !slices.Contains(files, path) || turn.FileCount != 1 || !slices.Equal(turn.Files, []string{path}) || (turn.Permissions.Edit && !slices.Equal(turn.Editable, []string{path})) {
						return fmt.Errorf("unscoped builder request, target %q file list %v editable %v", path, turn.Files, turn.Editable)
					}
					for _, read := range record.Reads {
						if read.Kind == "read" && read.Path != path {
							return fmt.Errorf("unassigned read for %q", path)
						}
					}
				}
				for i, p := range turn.Forum {
					if seal.Forum[i].ID != p.ID || seal.Forum[i].Bytes != len(p.Text) {
						return fmt.Errorf("unmatched post for role %s", turn.Role)
					}
				}
				matches++
			}
			if matches != 1 {
				return fmt.Errorf("request crossed boundary with %d matching reservations", matches)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	g := providers.Gateway{Config: broker.Config, Transport: peers}
	engine := execution.Engine{Store: tasks, Pricing: g.Price, Dispatch: g.Dispatch}
	publisher := execution.Engine{Store: releases, Publish: broker.Publish}
	if split == nil {
		engine.Publish = broker.Publish
	}
	deadline := time.Now().Add(45 * time.Second)
	if scenario == "inference" || scenario == "portfolio-model" || scenario == "joint-model" || scenario == "same-file-model" || (ownerChecks && os.Getenv("ENSEMBLE_HOSTED_INFERENCE") == "yes") {
		peers.local = newLocalPeer(t)
		peers.local.portfolio = portfolio
		peers.local.joint = joint
		deadline = time.Now().Add(4 * time.Minute)
	}
	var d core.Detail
	if processes {
		d = runPilotProcesses(t, broker.Config, s, p, peers, remote)
		if lostModelReplies() {
			if d.Mission.State != "paused" || len(d.Effects) != 0 || remote.calls != 0 || peers.requests != 3 {
				t.Fatal("expected exactly two interrupted calls after a single paid lead")
			}
			verifyHTTP(d)
			return
		}
	} else {
		for time.Now().Before(deadline) {
			err = engine.Step(t.Context(), p.Scope)
			if split != nil && errors.Is(err, core.ErrIdle) {
				err = publisher.Step(t.Context(), p.Scope)
			}
			if err != nil && !errors.Is(err, core.ErrIdle) {
				t.Fatal(err)
			}
			idle := errors.Is(err, core.ErrIdle)
			if err = s.View(t.Context(), p, func(tx *core.Tx) error {
				var err error
				d, err = tx.Detail(remote.mission)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if d.Mission.State != "running" && d.Mission.State != "publishing" {
				break
			}
			if idle {
				time.Sleep(100 * time.Millisecond)
			}
		}
	}
	retryCount := 1
	if joint {
		retryCount = 0
	}
	assignments, writes, head := 8, 5, afterID
	privileges := []string{"contents", "pull_requests", "", "issues", ""}
	if repair {
		assignments, writes, head = 13, 7, roundID(2)
		privileges = []string{"contents", "pull_requests", "", "contents", "", "", "", "contents", "", "", "issues", ""}
	}
	expectedCharge := int64(3000 * (peers.requests - retryCount))
	if peers.local != nil {
		assignments = d.Counts.Total
		if local := peers.local; local.secondary != nil {
			if !joint || local.secondSteps == 0 || local.secondSteps != peers.claude ||
				local.steps-local.secondSteps != peers.open || local.input <= local.secondInput ||
				local.output <= local.secondOutput || local.secondInput <= 0 || local.secondOutput <= 0 {
				t.Fatal("expected both local models on their assigned envelopes")
			}
			t.Logf("4B Responses calls=%d input=%d output=%d · 8B Messages calls=%d input=%d output=%d",
				peers.open, local.input-local.secondInput, local.output-local.secondOutput,
				peers.claude, local.secondInput, local.secondOutput)
		}
		peers.local.checkResult(t, &peers.selected, d)
		expectedCharge = int64(peers.local.input*2 + peers.local.output*10)
		if d.Mission.State != "delivered" {
			t.Logf("Local trial stopped with %d attempts. Last decision: %s", peers.requests, d.Mission.Result)
			for _, x := range d.Tasks {
				t.Logf("Task %s (%s): %s after %d turns", x.Role, x.Name, x.State, x.Turn)
			}
		}
	}
	if peers.local == nil && !peers.paired && !peers.joint && !peers.repair {
		a := d.WorkingAssumption
		if a == nil || a.ID != d.Mission.AssumptionID || a.Assumption == nil || a.Assumption.Alternative != "The original invitation may have expired." || a.Attempt == "" || a.Task == "" {
			t.Fatal("missing connected lead assumption")
		}
	}
	if ownerChecks {
		if d.Mission.Candidate != peers.selected || peers.selected == "" || !d.Mission.RequireHoldout || d.Mission.RequireEachFile != approved.Function.Holdout.RequireEachFile || d.Mission.Held != 0 ||
			d.Mission.Spent != expectedCharge || len(d.Effects) != 4 || d.Counts.Accepted != d.Counts.Total {
			t.Fatal("owner check lost selected candidate or ledger")
		}
		checkOwnerCandidate(t, d)
		h := d.Effects[0].Holdout
		if scenario != "owner-passed" {
			wantState, wantEffect := "partial", "failed"
			if processes && scenario == "owner-changed" {
				// The separate publisher validates its mount before acquiring
				// any lease. These effects have never been dispatched.
				wantState, wantEffect = "publishing", "pending"
			}
			if d.Mission.State != wantState || d.Effects[0].State != wantEffect || remote.calls != 0 || remote.gates != 0 ||
				len(remote.permissions) > 0 || remote.posts != 0 || remote.created != "" || remote.comment != "" ||
				(scenario == "owner-rejected" && (h == nil || h.Passed)) || (scenario == "owner-changed" && h != nil) {
				t.Fatal("negative owner gate reached GitHub or lacked a receipt", d.Mission.State, remote.calls)
			}
			verifyHTTP(d)
			if peers.local != nil {
				if peers.open == 0 || peers.claude == 0 || peers.turns["builder"] < 2 || peers.turns["lead"] < 2 {
					t.Fatal("missing local model turns")
				}
				t.Logf("Local model · %d requests (%d via Responses envelope and %d via Messages envelope), %d input and %d output tokens, %d accepted assignments", peers.requests, peers.open, peers.claude, peers.local.input, peers.local.output, assignments)
			}
			t.Logf("%s · independent verifier passed · zero GitHub requests, tokens and writes", scenario)
			return
		}
		if h == nil || !h.Passed || h.At.IsZero() || h.Checked == "" {
			t.Fatal("missing extra approval")
		}
		t.Logf("%s · extra owner checks passed before publication", scenario)
	}
	if d.Mission.State != "delivered" || d.Mission.Candidate != peers.selected || peers.selected == "" ||
		d.Mission.Held != 0 || d.Mission.Spent != expectedCharge || d.Counts.Total != assignments || d.Counts.Accepted != assignments || len(d.Effects) != 4 {
		t.Fatalf("incomplete mission %+v %+v turns %v", d.Mission, d.Counts, peers.turns)
	}
	observed := remote.posts
	if repair {
		observed += remote.ci.writes
	}
	// The direct harness counts every authorization at dispatch. The
	// subprocess harness observes owner approval at each HTTPS request.
	if (!processes && remote.calls != remote.gates) || (processes && (remote.gates != 0 || remote.calls == 0)) || observed != writes || len(remote.permissions) != len(privileges) || remote.created == "" || remote.comment == "" {
		t.Fatalf("broker calls=%d gates=%d posts=%d permissions=%v", remote.calls, remote.gates, remote.posts, remote.permissions)
	}
	for i, privilege := range privileges {
		perm := remote.permissions[i]
		if len(perm) != 4 {
			t.Fatal("missing token constraints", perm)
		}
		for scope, access := range perm {
			if (scope == privilege) != (access == "write") || (access != "write" && access != "read") {
				t.Fatal("invalid permission", i, perm)
			}
		}
	}
	for _, e := range d.Effects {
		if e.State != "confirmed" || e.Artifact != peers.selected || e.Head != head {
			t.Fatal(e)
		}
	}
	var retry, unknown int
	for _, e := range d.Events {
		if e.Kind == "attempt.retry" {
			retry++
		}
		if e.Kind == "effect.unknown" {
			unknown++
		}
	}
	if audience.Output != "" {
		raw, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		audience.Check(t, raw, true)
		t.Logf("Excluded reviewed aggregate and restricted markers from the mission, %d model requests and %d repository requests", peers.requests, remote.calls)
	}
	if portfolio && (d.Mission.DetachedPair != paired || d.Mission.SourceReview != approved.Function.Review || d.Mission.Checks != nil ||
		d.Mission.Snapshot == "" || d.Mission.Snapshot != w.GitHub.Snapshot) {
		t.Fatal("source handoff changed")
	}
	if joint || paired {
		if portfolio && !paired {
			if !d.Mission.AssignFiles || !d.Mission.FileTeam() {
				t.Fatal("missing file assignment policy")
			}
			if peers.local != nil && (d.WorkingAssumption == nil || d.WorkingAssumption.Assumption == nil || d.WorkingAssumption.ID != d.Mission.AssumptionID) {
				t.Fatal("missing approved file assumption")
			}
			assigned := map[string]bool{}
			for _, task := range d.Tasks {
				if task.Role == "builder" {
					if !slices.Contains(files, task.Grant.Target) {
						t.Fatal("builder without approved target")
					}
					assigned[task.Grant.Target] = true
				} else if task.Grant.Target != "" {
					t.Fatal("non-builder targeted")
				}
			}
			if len(assigned) != 2 {
				t.Fatal("missing file coverage")
			}
		}
		verifyCombined(t, s, p, src, d)
	}
	if verifyHTTP != nil {
		verifyHTTP(d)
	}
	if peers.local != nil {
		if unknown != 1 || peers.open == 0 || peers.claude == 0 || peers.turns["builder"] == 0 || peers.turns["lead"] < 2 || assignments < 3 {
			t.Fatal("missing local turns or effect audit")
		}
		t.Logf("Local model · %d requests (%d via Responses envelope and %d via Messages envelope), %d input and %d output tokens, %d accepted assignments, %d simulated writes and %d authorization checks", peers.requests, peers.open, peers.claude, peers.local.input, peers.local.output, assignments, observed, remote.gates)
		return
	}
	if repair {
		if retry != 1 || unknown != 2 || peers.open != 13 || peers.claude != 11 {
			t.Fatal("missing corrective turns", retry, unknown, peers)
		}
		verifyCorrected(t, s, p, remote, peers, d)
		var record core.GitHubRecord
		if err := s.View(t.Context(), p, func(tx *core.Tx) error {
			m, err := tx.Mission(d.Mission.ID)
			if err != nil {
				return err
			}
			record, err = tx.GitHubRecord(m)
			return err
		}); err != nil || len(record.Commits) != 3 {
			t.Fatal("correction record", err)
		}
		verifyLiveRecord(t, broker.Config, remote, record)
		if err := s.View(t.Context(), core.Principal{Scope: p.Scope, User: "observer"}, func(tx *core.Tx) error {
			_, err := tx.GitHubRecord(d.Mission)
			return err
		}); err != core.ErrDenied {
			t.Fatal("non-admin export", err)
		}
		return
	}
	if joint {
		expectedUnknown := 1
		if processes && os.Getenv("ENSEMBLE_TEST_CRASH_ISSUE") == "yes" {
			// A killed publisher cannot record an unknown response. Its
			// outstanding dispatch is the recovery record.
			expectedUnknown = 0
		}
		if retry != 0 || unknown != expectedUnknown || peers.open != 7 || peers.claude != 4 {
			t.Fatal("missing turns", retry, unknown, peers)
		}
		return
	}
	if retry != 1 || unknown != 1 || peers.open != 9 || peers.claude != 6 {
		t.Fatal("recovery evidence", retry, unknown, peers)
	}
	t.Logf("Scripted model/GitHub responses · %d model requests, 1 rate limit, %d accepted assignments, 2 WASI verdicts, %d repository writes, 1 lost acknowledgement recovered read-only, %d live authority checks", peers.requests, d.Counts.Accepted, remote.posts, remote.gates)
}
