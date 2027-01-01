package publication

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/eoisa/ensemble/internal/core"
)

type alteredTarget struct {
	*fake
	path      string
	change    func(obj)
	duplicate string
	visits    int
}

func (a *alteredTarget) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := a.fake.RoundTrip(req)
	if err != nil || req.Method != "GET" || req.URL.Path != "/repos/fiction/sample"+a.path {
		return res, err
	}
	a.visits++
	var reply obj
	if err = json.NewDecoder(res.Body).Decode(&reply); err != nil {
		a.t.Fatal(err)
	}
	res.Body.Close()
	if a.change != nil {
		a.change(reply)
	}
	reply["description"] = "irrelevant remote prose that must stay out of receipts"
	b, err := json.Marshal(reply)
	if err != nil {
		a.t.Fatal(err)
	}
	if a.duplicate != "" {
		b = append([]byte("{"+a.duplicate+","), b[1:]...)
	}
	res.Body = io.NopCloser(bytes.NewReader(b))
	return res, nil
}

// These reads take place after the grant exchange but before any repository
// mutation. Every case must also leave read-only reconciliation unresolved.
func TestIncompleteTargetMetadata(t *testing.T) {
	p, f, d := fixtureBroker(t)
	d.Effect.Target = "1-branch"
	omit := func(key string) func(obj) { return func(m obj) { delete(m, key) } }
	set := func(key string, value any) func(obj) { return func(m obj) { m[key] = value } }
	const issue = "/issues/7"
	const base = "/git/ref/heads/main"
	for _, scenario := range []struct {
		name, path string
		step       checkpoint
		change     func(obj)
		duplicate  string
	}{
		{"archive missing", "", repositoryTarget, omit("archived"), ""},
		{"disabled missing", "", repositoryTarget, omit("disabled"), ""},
		{"disabled null", "", repositoryTarget, set("disabled", nil), ""},
		{"archived", "", repositoryTarget, set("archived", true), ""},
		{"disabled", "", repositoryTarget, set("disabled", true), ""},
		{"ambiguous archive", "", repositoryTarget, nil, `"Archived":true`},
		{"issue number", issue, issueTarget, set("number", 3), ""},
		{"issue repository", issue, issueTarget, set("repository_url", "https://api.github.com/repos/another/repo"), ""},
		{"locked missing", issue, issueTarget, omit("locked"), ""},
		{"locked null", issue, issueTarget, set("locked", nil), ""},
		{"locked", issue, issueTarget, set("locked", true), ""},
		{"is pull request", issue, issueTarget, set("pull_request", obj{}), ""},
		{"ambiguous lock", issue, issueTarget, nil, `"locked":true`},
		{"base ref absent", base, baseTarget, omit("ref"), ""},
		{"different ref same commit", base, baseTarget, set("ref", "refs/heads/another"), ""},
		{"different type same id", base, baseTarget, set("object", obj{"type": "tree", "sha": baseID}), ""},
		{"ambiguous base", base, baseTarget, nil, `"Ref":"refs/heads/another"`},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			changed := &alteredTarget{fake: f, path: scenario.path, change: scenario.change, duplicate: scenario.duplicate}
			p.Transport = changed
			for _, retry := range []bool{false, true} {
				d.Reconcile = retry
				r := p.Publish(t.Context(), d)
				if f.posts != 0 || r.Unknown != retry || r.Failed == retry || r.Reference != "" || r.Head != "" ||
					!strings.HasSuffix(r.Detail, scenario.step.detail()) || strings.Contains(r.Detail, "remote prose") || r.Pending {
					t.Fatal("incorrect destination check", retry, r)
				}
				if retry && !strings.Contains(r.Detail, "will not be repeated") {
					t.Fatal("lost unknown write warning")
				}
			}
			if changed.visits != 2 {
				t.Fatal("did not inspect both replies")
			}
		})
	}
}

func TestBranchReadAfterWriteVerifiesReference(t *testing.T) {
	p, f, d := fixtureBroker(t)
	d.Effect.Target = "1-branch"
	// The branch is initially absent. Change the confirmation only after
	// the server accepted the write.
	c := &alteredTarget{fake: f, path: "/git/ref/heads/ensemble/" + f.mission, change: func(m obj) {
		if f.branch {
			m["ref"] = "refs/heads/wrong"
		}
	}}
	p.Transport = c
	r := p.Publish(t.Context(), d)
	if !r.Unknown || r.Failed || !f.branch || f.posts != 3 || !strings.HasSuffix(r.Detail, missionBranch.detail()) {
		t.Fatal("accepted wrong mission branch", r)
	}
	d.Reconcile = true
	r = p.Publish(t.Context(), d)
	if !r.Unknown || f.posts != 3 {
		t.Fatal("wrote during read-back", r)
	}
	p.Transport = f
	r = p.Publish(t.Context(), d)
	if r.Unknown || r.Failed || r.Head != afterID || f.posts != 3 {
		t.Fatal("correct read-back did not settle", r)
	}
}

func TestFixedPublicationDiagnostics(t *testing.T) {
	seen := map[string]bool{}
	for s := appGrant; s <= dispatchAuthority; s++ {
		v := s.detail()
		if seen[v] || len(v) < 20 || len(v) > 230 || strings.ContainsAny(v, "\r\n") || v == checkpoint(255).detail() {
			t.Fatal("missing or repeated message", s)
		}
		seen[v] = true
	}
	p, f, d := fixtureBroker(t)
	d.Effect = core.Effect{Target: "1-branch"}
	f.editGrant = func(g obj) { g["token"] = "" }
	if r := p.Publish(t.Context(), d); r.Detail != appGrant.detail() || !r.Failed || f.posts != 0 {
		t.Fatal(r)
	}
	f.editGrant = nil
	p.Authorize = nil
	if r := p.Publish(t.Context(), d); r.Detail != dispatchAuthority.detail() || !r.Failed || f.posts != 0 {
		t.Fatal(r)
	}
}
