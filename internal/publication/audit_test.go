package publication

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"strings"
	"testing"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
)

func sampleGitHubRecord(d core.Dispatch) core.GitHubRecord {
	r := core.GitHubRecord{
		Scope: d.Scope, Mission: d.Mission.ID, Revision: 1, Snapshot: d.Snapshot.ID, Binding: d.Mission.Binding, Paths: d.Snapshot.Paths(),
		Base:        core.GitHubCommit{Commit: baseID, Files: d.Snapshot.Hash()},
		RepairLimit: d.Mission.RepairLimit,
		Pull:        "https://github.com/fiction/sample/pull/9",
		Comment:     "https://github.com/fiction/sample/issues/7#issuecomment-33",
	}
	if d.Previous != nil {
		r.Commits = append(r.Commits, core.GitHubCommit{Commit: afterID, Files: d.Previous.Hash})
	}
	r.Commits = append(r.Commits, core.GitHubCommit{Commit: roundID(len(r.Commits)), Files: d.Candidate.Hash})
	r.Record = r.Digest()
	return r
}

func TestAuditBindsRecord(t *testing.T) {
	p, f, d := fixtureBroker(t)
	r := sampleGitHubRecord(d)
	run := func(r core.GitHubRecord, pin string) (PublicationAudit, error) {
		return auditPublication(t.Context(), p.Config, d.Scope, r, pin, f)
	}
	original, err := run(r, "")
	if err != nil || original.Mode != "offline" || original.Record != r.Record || original.Head != afterID || original.BaseCommit != baseID || original.RepositoryID != 5 || original.IssueID != 71 || original.Branch != "ensemble/"+r.Mission || !receiptDigest.MatchString(original.Confirmation) {
		t.Fatal(original, err)
	}
	for _, change := range []func(*core.GitHubRecord){
		func(r *core.GitHubRecord) { r.Scope.Space = "else" },
		func(r *core.GitHubRecord) { r.Binding += "x" },
		func(r *core.GitHubRecord) { r.Mission = "../x" },
		func(r *core.GitHubRecord) { r.Revision = 0 },
		func(r *core.GitHubRecord) { r.Snapshot = "other" },
		func(r *core.GitHubRecord) { r.Paths = []string{"other.js"} },
		func(r *core.GitHubRecord) { r.Paths = append(r.Paths, "../x") },
		func(r *core.GitHubRecord) { r.Paths = append(r.Paths, "app.js") },
		func(r *core.GitHubRecord) { r.Paths = append(r.Paths, "a.js") },
		func(r *core.GitHubRecord) { r.Commits = nil },
		func(r *core.GitHubRecord) { r.Commits[0].Commit = baseID },
		func(r *core.GitHubRecord) { r.Commits[0].Files = r.Base.Files },
		func(r *core.GitHubRecord) { r.Base.Commit = "main" },
		func(r *core.GitHubRecord) { r.Commits[0].Files = "wrong" },
		func(r *core.GitHubRecord) { r.RepairLimit = 1 },
		func(r *core.GitHubRecord) { r.Pull += "?tail" },
		func(r *core.GitHubRecord) { r.Pull = strings.Replace(r.Pull, "sample", "else", 1) },
		func(r *core.GitHubRecord) { r.Comment = strings.Replace(r.Comment, "issues/7", "issues/9", 1) },
		func(r *core.GitHubRecord) { r.Comment += ":123" },
		func(r *core.GitHubRecord) { r.Comment = strings.Replace(r.Comment, "-33", "-033", 1) },
	} {
		fresh := sampleGitHubRecord(d)
		change(&fresh)
		fresh.Record = fresh.Digest()
		if _, err := run(fresh, ""); err == nil {
			t.Fatal("invalid record accepted", fresh)
		}
	}
	r.Revision++
	if _, err := run(r, ""); err == nil {
		t.Fatal("changed record accepted")
	}
	r.Record = r.Digest()
	if _, err := run(r, original.Confirmation); err == nil {
		t.Fatal("stale pin")
	}
	p.Config.Workspaces[0].GitHub.Checks["test"]++
	if _, err := run(sampleGitHubRecord(d), original.Confirmation); err == nil {
		t.Fatal("changed policy")
	}
	if f.calls != 0 {
		t.Fatal("contact before approval")
	}
}

type auditTransport struct {
	*checkTransport
	scenario  string
	headReads int
}

func (a *auditTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := a.checkTransport.RoundTrip(req)
	if err != nil {
		return res, err
	}
	p := strings.TrimPrefix(req.URL.Path, "/repos/fiction/sample")
	replace := func(before, after string) {
		b, e := io.ReadAll(res.Body)
		res.Body.Close()
		if e != nil || !strings.Contains(string(b), before) {
			a.t.Fatal("bad fixture", p)
		}
		res.Body = io.NopCloser(strings.NewReader(strings.Replace(string(b), before, after, 1)))
	}
	switch p {
	case "/git/ref/heads/ensemble/" + a.mission:
		a.headReads++
		if a.scenario == "late push" && a.headReads == 2 {
			replace(afterID, baseID)
		}
	case "/pulls":
		switch a.scenario {
		case "closed":
			replace(`"open"`, `"closed"`)
		case "fork":
			replace(`"id":5`, `"id":6`)
		case "wrong author":
			replace(`"id":42`, `"id":52`)
		}
	case "/issues/7/comments":
		if a.scenario == "wrong commenter" {
			replace(`"id":42`, `"id":52`)
		}
	case "/git/trees/" + newTree:
		switch a.scenario {
		case "tree":
			replace(`"truncated":false`, `"truncated":true`)
		case "mode":
			replace("100644", "100755")
		}
	}
	return res, nil
}

func TestAuditPublication(t *testing.T) {
	for _, test := range []string{"match", "moved", "late push", "deleted", "closed", "fork", "wrong author", "wrong commenter", "invalid target", "changed source", "changed output", "extra edit", "tree", "mode", "check app", "failed", "base", "pull", "pr number", "comment", "comment id", "duplicate", "cancel", "grant", "revoke"} {
		t.Run(test, func(t *testing.T) {
			p, f, d := fixtureBroker(t)
			r := sampleGitHubRecord(d)
			f.branch = true
			f.created = pullBody(7, r.Mission, d.Candidate.Hash, 0)
			_, f.comment = commentBody(r.Mission, 9, afterID)
			transport := &auditTransport{checkTransport: &checkTransport{fake: f}, scenario: test}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			wantRevoke := 1
			switch test {
			case "moved":
				transport.movedOnSecondRead = true
			case "deleted":
				f.branch = false
			case "invalid target":
				f.invalidTarget = true
			case "changed source":
				f.before = "private source"
			case "changed output":
				f.after = "private result"
			case "extra edit":
				f.secondFile = "lib/x.js"
			case "check app":
				f.wrongApp = true
			case "failed":
				f.failed = true
			case "base":
				f.movedBase = true
			case "pull":
				f.created += " extra"
			case "pr number":
				r.Pull += "0"
			case "comment":
				f.comment += " extra"
			case "comment id":
				r.Comment += "0"
			case "duplicate":
				f.duplicate = true
			case "cancel":
				transport.cancel = cancel
			case "grant":
				f.editGrant = func(g obj) { g["permissions"] = obj{"issues": "write"} }
				wantRevoke = 0
			case "revoke":
				transport.rejectRevoke = true
			}
			r.Record = r.Digest()
			preview, err := auditPublication(ctx, p.Config, d.Scope, r, "", transport)
			if err != nil || preview.Mode != "offline" || preview.CheckedAt != nil || preview.TokenRevoked || f.calls != 0 {
				t.Fatal("preview", err)
			}
			out, err := auditPublication(ctx, p.Config, d.Scope, r, preview.Confirmation, transport)
			if test == "match" {
				if err != nil || out.Mode != "verified" || out.CheckedAt == nil || !out.TokenRevoked || out.Confirmation != preview.Confirmation || out.Pull != r.Pull || out.Comment != r.Comment || transport.branchReads != 2 || transport.headReads != 2 {
					t.Fatal("audit", out, err)
				}
			} else if err == nil || out.Mode != "" {
				t.Fatal("unconfirmed publication", out, err)
			}
			if f.posts != 0 || len(f.permissions) != 1 || !maps.Equal(f.permissions[0], map[string]string{"issues": "read", "checks": "read", "pull_requests": "read", "contents": "read"}) || transport.revoked != wantRevoke || test == "grant" && f.calls != 1 {
				t.Fatal("grant or cleanup", f.calls, f.permissions, transport.revoked)
			}
			raw, _ := json.Marshal(out)
			for _, secret := range []string{"issuer-test-token", "private source", "private result", "app.js", "ENSEMBLE_APP_TEST"} {
				if strings.Contains(fmt.Sprint(string(raw), err), secret) {
					t.Fatal("raw detail escaped")
				}
			}
		})
	}
}

func TestAuditCorrection(t *testing.T) {
	p, f, d := repairBroker(t)
	f.ci.round = 1
	f.ci.messages = []string{headline(f.mission, 1, d.Candidate.Hash)}
	_, f.comment = commentBody(f.mission, 9, roundID(1))
	writes := f.posts
	for _, scenario := range []string{"match", "parent", "message", "extra", "content", "wrong-head", "truncated", "app", "duplicate", "waiting", "renumbered", "stale", "moved", "deleted", "prior-content"} {
		t.Run(scenario, func(t *testing.T) {
			f.ci.scenario = scenario
			transport := &checkTransport{fake: f}
			r := sampleGitHubRecord(d)
			if scenario == "prior-content" {
				r.Commits[0].Files = strings.Repeat("3", 64)
				r.Record = r.Digest()
			}
			preview, err := auditPublication(t.Context(), p.Config, d.Scope, r, "", transport)
			if err != nil || preview.Commits != 2 || preview.Head != roundID(1) {
				t.Fatal("preview", err)
			}
			out, err := auditPublication(t.Context(), p.Config, d.Scope, r, preview.Confirmation, transport)
			if (err == nil) != (scenario == "match") || (out.Mode == "verified") != (scenario == "match") || f.posts != writes || transport.revoked != 1 {
				t.Fatal("chain", out, err)
			}
		})
	}
}

func verifyLiveRecord(t *testing.T, cfg *config.Config, remote *fake, r core.GitHubRecord) PublicationAudit {
	t.Helper()
	calls, writes := remote.calls, remote.posts
	transport := &checkTransport{fake: remote}
	preview, err := auditPublication(t.Context(), cfg, r.Scope, r, "", transport)
	if err != nil || preview.Mode != "offline" || calls != remote.calls {
		t.Fatal("record review", err)
	}
	out, err := auditPublication(t.Context(), cfg, r.Scope, r, preview.Confirmation, transport)
	if err != nil || out.Mode != "verified" || out.Head != r.Commits[len(r.Commits)-1].Commit || out.CheckedAt == nil || !out.TokenRevoked || transport.revoked != 1 || writes != remote.posts || calls >= remote.calls {
		t.Fatal("live GitHub comparison", out.Mode, err)
	}
	t.Logf("Compared %d commits and %d selected files against simulated GitHub, rechecked pull, checks and comment, revoked read-only token", out.Commits, out.Files)
	return out
}
