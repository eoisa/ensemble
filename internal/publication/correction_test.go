package publication

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/project"
)

type remoteCI struct {
	scenario  string
	round     int
	expected  []string
	submitted []string
	messages  []string
	writes    int
	drop      bool
}

func roundID(n int) string {
	if n == 0 {
		return afterID
	}
	return fmt.Sprintf("%040x", 100+n)
}

func (c *remoteCI) respond(f *fake, req *http.Request, path string) (any, error, bool) {
	n := c.round
	head := roundID(n)
	mode := c.scenario
	switch path {
	case "/graphql":
		if req.Method != "POST" || !f.branch || f.created == "" || f.comment != "" || n >= len(c.expected) {
			f.t.Fatal("incorrect correction step")
		}
		if f.permissions[len(f.permissions)-1]["contents"] != "write" {
			f.t.Fatal("missing contents grant")
		}
		var body commitMutation
		dec := json.NewDecoder(req.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&body); err != nil {
			f.t.Fatal("mutation structure", err)
		}
		v := body.Variables.Input
		if body.Query != correctQuery || v.Expected != head || v.Branch.ID != "ref-node" || !strings.HasPrefix(v.Message.Headline, fmt.Sprintf("Verified workspace correction %s %d ", f.mission, n+1)) || v.ClientID == "" || slices.Contains(c.submitted, v.ClientID) {
			f.t.Fatal("wrong parent, destination or request")
		}
		want := map[string]string{f.file: c.expected[n]}
		if f.secondFile != "" && n == 0 {
			want[f.secondFile] = f.secondBefore
		}
		for _, item := range v.Changes.Additions {
			content, ok := want[item.Path]
			if !ok || item.Contents != base64.StdEncoding.EncodeToString([]byte(content)) {
				f.t.Fatal("unverified replacement", item.Path)
			}
			delete(want, item.Path)
		}
		if len(want) != 0 {
			f.t.Fatal("incomplete replacement")
		}
		c.writes++
		c.submitted = append(c.submitted, v.ClientID)
		if mode == "competing-write" {
			return obj{"errors": []obj{{"message": "stale revision"}}}, nil, true
		}
		c.messages = append(c.messages, v.Message.Headline)
		c.round++
		if c.drop && n == 0 {
			return nil, errors.New("connection closed after commit"), true
		}
		if mode == "bad-response" {
			v.ClientID = "mismatched-id"
		}
		return obj{"data": obj{"createCommitOnBranch": obj{"clientMutationId": v.ClientID, "commit": obj{"oid": roundID(c.round)}}}}, nil, true
	case "/git/ref/heads/ensemble/" + f.mission:
		if !f.branch {
			return nil, nil, false
		}
		name := "refs/heads/ensemble/" + f.mission
		if mode == "ref" {
			name += "2"
		}
		if mode == "moved" {
			head = baseID
		}
		if mode == "after" && n > 0 {
			head = afterID
		}
		return obj{"ref": name, "node_id": "ref-node", "object": obj{"type": "commit", "sha": head}}, nil, true
	case "/pulls":
		if req.Method != "GET" || f.created == "" {
			return nil, nil, false
		}
		num := 9
		if mode == "renumbered" {
			num = 11
		}
		if mode == "deleted" {
			return []pull{}, nil, true
		}
		return []pull{{Number: num, User: actor{42}, State: "open", Body: f.created, Head: tip{"ensemble/" + f.mission, head, actor{5}}, Base: tip{"main", baseID, actor{5}}}}, nil, true
	case "/commits/" + head + "/check-runs":
		if req.URL.Query().Get("filter") != "latest" {
			f.t.Fatal("check query")
		}
		app, run, status, result := 53, 101+n, "completed", "failure"
		if n == len(c.expected) {
			result = "success"
		}
		switch mode {
		case "new-run":
			run++
		case "app":
			app++
		case "wrong-head":
			head = baseID
		case "invalid-id":
			run = 0
		case "changed":
			result = "success"
		case "skipped", "cancelled", "stale", "neutral", "timed_out", "action_required":
			result = mode
		case "waiting":
			status, result = "in_progress", ""
		case "invalid-status":
			status = "ready"
		}
		rows := []obj{{"name": "test", "app": actor{int64(app)}, "id": run, "status": status, "conclusion": result, "head_sha": head, "output": obj{"summary": "RAW-LOG-CONTENT"}}}
		if mode == "duplicate" {
			rows = append(rows, rows[0])
		}
		total := len(rows)
		if mode == "truncated" {
			total++
		}
		return obj{"total_count": total, "check_runs": rows}, nil, true
	}
	for i := 1; i <= n; i++ {
		id, tree, blob := roundID(i), fmt.Sprintf("%040x", 200+i), fmt.Sprintf("%040x", 300+i)
		switch path {
		case "/git/commits/" + id:
			parent := roundID(i - 1)
			if mode == "parent" {
				parent = baseID
			}
			message := c.messages[i-1]
			if mode == "message" {
				message += "X"
			}
			return commit{SHA: id, Tree: object{tree}, Parents: []object{{parent}}, Message: message}, nil, true
		case "/git/trees/" + tree:
			entries := []file{{f.file, "blob", blob, "100644"}}
			if f.secondFile != "" {
				entries = append(entries, file{f.secondFile, "blob", secondOriginal, "100644"})
			}
			if mode == "extra" {
				entries = append(entries, file{"extra.js", "blob", blob, "100644"})
			}
			return obj{"sha": tree, "tree": entries, "truncated": false}, nil, true
		case "/git/blobs/" + blob:
			body := c.expected[i-1]
			if mode == "content" {
				body += "!"
			}
			return obj{"sha": blob, "encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte(body))}, nil, true
		}
	}
	return nil, nil, false
}

func repairBroker(t *testing.T) (*Publisher, *fake, core.Dispatch) {
	t.Helper()
	p, f, d := fixtureBroker(t)
	w := &p.Config.Workspaces[0]
	w.Routes = map[string]config.Route{"lead": {}, "builder": {}, "reviewer": {}}
	w.GitHub.RepairLimit = 2
	w.GitHub.RepairHints = map[string]string{"test": "Keep the original locale"}
	w.GitHub.Files = append(w.GitHub.Files, "other.js")
	f.secondFile, f.secondBefore, f.secondAfter = "other.js", "original", "previous"
	d.Snapshot.Files[f.secondFile] = f.secondBefore
	d.Candidate.Edits = append(d.Candidate.Edits, project.Edit{Path: f.secondFile, Before: f.secondBefore, After: f.secondAfter})
	snap, _, err := d.Snapshot.Apply(d.Candidate.Edits)
	if err != nil {
		t.Fatal(err)
	}
	d.Candidate.Base = d.Snapshot.Hash()
	d.Candidate.Hash = snap.Hash()
	d.Verdict.Hash = snap.Hash()
	if err = Validate(p.Config); err != nil {
		t.Fatal(err)
	}
	d.Mission.RepairLimit = 1
	d.Mission.Binding = w.Binding()
	d.Mission.Revision = 1
	f.ci = &remoteCI{expected: []string{"corrected"}}
	for _, target := range []string{"1-branch", "2-pull-request", "3-checks"} {
		d.Effect = core.Effect{ID: "effect_" + target, Target: target, Mission: d.Mission.ID, Artifact: d.Candidate.ID, Verdict: d.Verdict.ID, Revision: 1}
		r := p.Publish(t.Context(), d)
		if r.Head != afterID || r.Failed != (target == "3-checks") || r.Unknown || r.Pending {
			t.Fatal(target, r)
		}
		e := d.Effect
		e.Head, e.Reference, e.State = r.Head, r.Reference, "confirmed"
		if r.Failed {
			e.State = "failed"
			e.FailedChecks = r.FailedChecks
		}
		d.Steps = append(d.Steps, e)
	}
	if f.posts != 4 || f.comment != "" || len(d.Steps[2].FailedChecks) != 1 {
		t.Fatal("prior failure unconfirmed")
	}
	d.Mission.Repairs = []core.Correction{{Branch: d.Steps[0], Pull: d.Steps[1], Check: d.Steps[2]}}
	prev := d.Candidate
	d.Previous = &prev
	d.Candidate.ID = "new-patch"
	d.Candidate.Edits = []project.Edit{{Path: f.file, Before: f.before, After: f.ci.expected[0]}}
	after, _, err := d.Snapshot.Apply(d.Candidate.Edits)
	if err != nil {
		t.Fatal(err)
	}
	d.Candidate.Hash = after.Hash()
	d.Verdict.Verifies, d.Verdict.Hash, d.Verdict.ID = d.Candidate.ID, d.Candidate.Hash, "new-proof"
	d.Steps = nil
	d.Effect = core.Effect{ID: "effect_1-branch", Target: "1-branch", Mission: d.Mission.ID, Round: 1, Revision: 1, Artifact: d.Candidate.ID, Verdict: d.Verdict.ID}
	return p, f, d
}

func TestCorrectBranchSafety(t *testing.T) {
	p, f, d := repairBroker(t)
	for _, reason := range []string{"ref", "moved", "renumbered", "deleted", "new-run", "app", "wrong-head", "invalid-id", "changed", "skipped", "cancelled", "stale", "neutral", "timed_out", "action_required", "waiting", "invalid-status", "duplicate", "truncated", "reconcile", "old-base", "old-hash", "old-step", "old-check", "old-id", "identical", "operator", "mission", "incarnation", "revoke"} {
		t.Run(reason, func(t *testing.T) {
			f.ci.scenario = reason
			cp := d
			cp.Mission.Repairs = slices.Clone(d.Mission.Repairs)
			prev := *d.Previous
			cp.Previous = &prev
			switch reason {
			case "old-step":
				cp.Mission.Repairs[0].Pull.Head = baseID
			case "old-check":
				cp.Mission.Repairs[0].Check.FailedChecks = []core.CheckFailure{{App: 51, Run: 101, Name: "test"}}
			case "old-base":
				prev.Base = "missing"
			case "old-hash":
				prev.Hash = "unverified"
			case "old-id":
				prev.ID = "unverified"
			case "identical":
				cp.Candidate.Hash = prev.Hash
				cp.Verdict.Hash = prev.Hash
			case "operator":
				cp.Mission.RepairLimit = 3
			case "mission":
				cp.Mission.RepairLimit = 0
			case "incarnation":
				cp.Effect.Round = 2
			case "reconcile":
				cp.Reconcile = true
			case "revoke":
				orig := p.Authorize
				defer func() { p.Authorize = orig }()
				start := f.calls
				p.Authorize = func(ctx context.Context, d core.Dispatch) error {
					if f.calls-start >= 10 {
						return core.ErrStale
					}
					return orig(ctx, d)
				}
			}
			result := p.Publish(t.Context(), cp)
			if (!result.Failed && !result.Unknown) || f.ci.writes != 0 || f.posts != 4 || f.comment != "" {
				t.Fatal("unsafe correction", reason, result)
			}
		})
	}
}

func TestCorrectBranchReadback(t *testing.T) {
	p, f, d := repairBroker(t)
	for _, mode := range []string{"competing-write", "bad-response", "parent", "after", "message", "content", "extra", "lost", "normal"} {
		t.Run(mode, func(t *testing.T) {
			f.ci = &remoteCI{scenario: mode, drop: mode == "lost", expected: []string{"corrected"}}
			r := p.Publish(t.Context(), d)
			if f.ci.writes != 1 || f.posts != 4 || f.comment != "" || r.Unknown != (mode != "normal") {
				t.Fatalf("mutation %s %+v", mode, r)
			}
			read := d
			read.Reconcile = true
			r = p.Publish(t.Context(), read)
			confirmed := mode == "normal" || mode == "lost" || mode == "bad-response"
			if r.Unknown == confirmed || confirmed && r.Head != roundID(1) || f.ci.writes != 1 || f.posts != 4 || f.comment != "" {
				t.Fatalf("read-back %s %+v", mode, r)
			}
			for _, role := range f.permissions[len(f.permissions)-1] {
				if role != "read" {
					t.Fatal("write token during readback")
				}
			}
		})
	}
}

func TestRepairPolicy(t *testing.T) {
	p, _, _ := repairBroker(t)
	w := &p.Config.Workspaces[0]
	prior := w.Binding()
	delete(w.Routes, "reviewer")
	if Validate(p.Config) == nil {
		t.Fatal("no independent reviewer")
	}
	w.GitHub.RepairLimit = 1
	if Validate(p.Config) != nil || prior == w.Binding() {
		t.Fatal("single correction should be possible")
	}
	for _, row := range []map[string]string{{"test": ""}, {"test": "two\nlines"}, {"other": "missing"}, {"test": strings.Repeat("x", 241)}} {
		w.GitHub.RepairHints = row
		if Validate(p.Config) == nil {
			t.Fatal("invalid hints", row)
		}
	}
}

func TestConnectedCIRepair(t *testing.T) { runConnectedMission(t, "repair") }

// The protected checker verifies the three original requirements. The CI
// peer adds two distinct locale constraints, one per correction.
func (s *modelPeers) correct(v turn) core.Action {
	if v.Correction > 2 || v.FailedCI["test"] != "Preserve language and time zone" || len(v.FailedCI) != 1 {
		s.t.Fatal("missing operator hint", v)
	}
	if v.Role == "reviewer" {
		if v.PriorPatch != "" || len(v.Forum)+len(v.Evidence)+len(v.Children) != 0 || v.Correction != 2 {
			s.t.Fatal("diagnosis was primed by history")
		}
		return core.Action{Kind: "report", Text: "In addition to the display language, preserve the invited workspace time zone."}
	}
	if v.PriorPatch == "" || v.PriorPatch != s.selected {
		s.t.Fatal("wrong prior candidate", v.Role, v.PriorPatch, s.selected)
	}
	switch v.Role {
	case "lead":
		if len(s.prior) < v.Correction {
			if v.Correction == 2 && (s.turns["reviewer"] != 3 || !slices.ContainsFunc(v.Children, func(x core.Task) bool { return x.Role == "reviewer" && strings.Contains(x.Output, "time zone") })) {
				s.t.Fatal("lead lost independent diagnosis", v.Children)
			}
			s.prior = append(s.prior, v.PriorPatch)
			return core.Action{Kind: "fork", Text: "Restore the remaining preference from the same source.", Team: []core.Assignment{{Role: "builder", Name: "Preserve user preferences", Goal: "Preserve the invitation, membership, consent and original preferences."}}}
		}
		for _, e := range v.Evidence {
			if e.Kind == "verdict" && e.Passed && !slices.Contains(s.prior, e.Verifies) {
				s.selected = e.Verifies
				return core.Action{Kind: "deliver", Artifact: e.Verifies, Text: "Protected checks still pass on the revised candidate. Await CI."}
			}
		}
	case "builder":
		if len(v.History) == 0 {
			return core.Action{Kind: "read", Path: "welcome.json"}
		}
		if !strings.Contains(v.History[0], `"restoreInvitation": false`) {
			s.t.Fatal("builder missing original source")
		}
		after := `"restoreInvitation": true, "keepLocale": true`
		if v.Correction == 2 {
			after += `, "keepTimeZone": true`
		}
		return core.Action{Kind: "patch", Text: "Keep original preferences during invitation return.", Edits: []project.Edit{{Path: "welcome.json", Before: `"restoreInvitation": false`, After: after}}}
	}
	s.t.Fatal("unexpected repair assignment", v.Role)
	return core.Action{}
}
func verifyCorrected(t *testing.T, s *core.Store, p core.Principal, f *fake, peers *modelPeers, d core.Detail) {
	t.Helper()
	if f.ci.writes != 2 || f.posts != 5 || len(d.Mission.Repairs) != 2 || len(peers.prior) != 2 || d.Mission.Repairing || !strings.Contains(f.comment, roundID(2)) || strings.Contains(f.comment, afterID) || !strings.Contains(f.comment, "#9") || !strings.Contains(f.created, "2 independently verified") {
		t.Fatal("wrong terminal publication", f.comment, f.created)
	}
	for i, c := range d.Mission.Repairs {
		if c.Pull.Reference != "https://github.com/fiction/sample/pull/9" || c.Check.Head != roundID(i) || c.Check.State != "failed" || c.Check.FailedChecks[0].Run != int64(101+i) || c.Branch.Artifact != peers.prior[i] || c.Branch.ID != d.Effects[0].ID || c.Pull.ID != d.Effects[1].ID || c.Check.ID != d.Effects[2].ID {
			t.Fatal("unclear failure lineage", i, c)
		}
	}
	if err := s.View(t.Context(), p, func(tx *core.Tx) error {
		selected, err := tx.SelectedPatch(d.Mission.ID)
		if err != nil {
			return err
		}
		if selected.Candidate != d.Mission.Candidate || !strings.Contains(selected.Diff, "keepTimeZone") {
			t.Fatal("export was not the last release")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	t.Logf("Scripted model/GitHub responses · %d model requests, %d accepted assignments, 4 WASI verdicts, 2 corrections to 1 PR, 1 issue comment, 2 lost acknowledgements recovered read-only, %d live authority checks", peers.requests, d.Counts.Accepted, f.gates)
}

func TestWaitForCompleteCheckSet(t *testing.T) {
	p, f, d := repairBroker(t)
	w := &p.Config.Workspaces[0]
	d.Effect = d.Mission.Repairs[0].Check
	d.Effect.State = "dispatching"
	prior := d.Mission.Repairs[0]
	d.Mission.Repairs = nil
	d.Steps = []core.Effect{prior.Branch, prior.Pull}
	d.Candidate = *d.Previous
	d.Previous = nil
	d.Verdict = core.Artifact{ID: prior.Branch.Verdict, Verifies: d.Candidate.ID, Hash: d.Candidate.Hash, Passed: true}
	w.GitHub.Checks["second"] = 11
	d.Mission.Binding = w.Binding()
	r := p.Publish(t.Context(), d)
	if !r.Pending || len(r.FailedChecks) > 0 || f.ci.writes != 0 || f.posts != 4 {
		t.Fatal("acted on incomplete check set", r)
	}
	delete(w.GitHub.Checks, "second")
	d.Mission.Binding = w.Binding()
	for _, mode := range []string{"waiting", "skipped", "cancelled", "stale", "neutral", "invalid-status", "duplicate", "truncated", "app", "wrong-head", "invalid-id", "timed_out", "action_required", "changed", "valid"} {
		f.ci.scenario = mode
		r = p.Publish(t.Context(), d)
		if (len(r.FailedChecks) > 0) != (mode == "valid") || (mode == "waiting") != r.Pending || r.Failed != (mode != "changed" && mode != "waiting") || r.Unknown || f.ci.writes != 0 || f.posts != 4 {
			t.Fatal("incorrect repair signal", mode, r)
		}
	}
}
