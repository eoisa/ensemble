package publication

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/project"
)

var (
	baseID         = strings.Repeat("a", 40)
	afterID        = strings.Repeat("b", 40)
	baseTree       = strings.Repeat("c", 40)
	newTree        = strings.Repeat("d", 40)
	original       = strings.Repeat("e", 40)
	updated        = strings.Repeat("f", 40)
	secondOriginal = strings.Repeat("7", 40)
	secondUpdated  = strings.Repeat("8", 40)
)

type fake struct {
	baseCommit                            string
	inspect                               func(*http.Request)
	ci                                    *remoteCI
	mission, file, before, after          string
	secondFile, secondBefore, secondAfter string
	permissions                           []map[string]string
	movedBase                             bool
	t                                     *testing.T
	branch                                bool
	created                               string
	comment                               string
	failed                                bool
	stale                                 bool
	wrongApp                              bool
	dropped                               bool
	duplicate                             bool
	invalidTarget                         bool
	posts                                 int
	calls                                 int
	gates                                 int
	editGrant                             func(obj)
}
type obj = map[string]any

func fakeRef(name, sha string) obj {
	return obj{"ref": "refs/heads/" + name, "object": obj{"type": "commit", "sha": sha}}
}

func (r *fake) RoundTrip(req *http.Request) (*http.Response, error) {
	parentID := baseID
	if r.baseCommit != "" {
		parentID = r.baseCommit
	}
	r.calls++
	if r.inspect != nil {
		r.inspect(req)
	}
	if req.URL.Host != "api.github.com" || req.Header.Get("Authorization") == "" {
		r.t.Fatal("wrong origin or no authorization")
	}
	path := strings.TrimPrefix(req.URL.Path, "/repos/fiction/sample")
	respond := func(body any, code int) (*http.Response, error) {
		b, _ := json.Marshal(body)
		return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(b)))}, nil
	}
	if path == "/app/installations/12/access_tokens" {
		var v struct {
			Repositories []int64           `json:"repository_ids"`
			Permissions  map[string]string `json:"permissions"`
		}
		if json.NewDecoder(req.Body).Decode(&v) != nil || len(v.Repositories) != 1 || v.Repositories[0] != 5 {
			r.t.Fatal("token scope")
		}
		r.permissions = append(r.permissions, v.Permissions)
		grant := obj{
			"token": "issuer-test-token", "expires_at": time.Now().UTC().Add(time.Hour),
			"permissions": v.Permissions, "repository_selection": "selected",
			"repositories": []obj{{"id": 5, "full_name": "fiction/sample", "private": true}},
		}
		if r.editGrant != nil {
			r.editGrant(grant)
		}
		return respond(grant, 201)
	}
	if req.Header.Get("Authorization") != "Bearer issuer-test-token" {
		r.t.Fatal("token crossed audiences")
	}
	if r.ci != nil {
		if obj, err, ok := r.ci.respond(r, req, path); ok {
			if err != nil {
				return nil, err
			}
			return respond(obj, 200)
		}
	}
	if req.Method == "POST" {
		var data map[string]any
		if json.NewDecoder(req.Body).Decode(&data) != nil {
			r.t.Fatal("invalid body")
		}
		r.posts++
		switch path {
		case "/git/trees":
			b, _ := json.Marshal(data["tree"])
			var entries []map[string]string
			want := map[string]string{r.file: r.after}
			if r.secondFile != "" {
				want[r.secondFile] = r.secondAfter
			}
			if json.Unmarshal(b, &entries) != nil || len(entries) != len(want) {
				r.t.Fatal("incorrect file count")
			}
			for _, entry := range entries {
				name := entry["path"]
				if content, ok := want[name]; !ok || entry["content"] != content {
					r.t.Fatal("incorrect candidate", name)
				}
				delete(want, name)
			}
			if data["base_tree"] != baseTree {
				r.t.Fatal("wrong tree")
			}
			return respond(object{newTree}, 201)
		case "/git/commits":
			return respond(object{afterID}, 201)
		case "/git/refs":
			if r.branch || data["sha"] != afterID || data["ref"] != "refs/heads/ensemble/"+r.mission {
				r.t.Fatal("invalid branch write")
			}
			r.branch = true
			return respond(obj{}, 201)
		case "/pulls":
			if r.created != "" {
				r.t.Fatal("duplicate pull request")
			}
			r.created = data["body"].(string)
			return respond(pull{Number: 9}, 201)
		case "/issues/7/comments":
			if r.comment != "" {
				r.t.Fatal("duplicate comment")
			}
			r.comment = data["body"].(string)
			if r.dropped {
				return nil, errors.New("connection lost after commit")
			}
			return respond(comment{ID: 33}, 201)
		}
		r.t.Fatal("unexpected write", path)
	}
	switch path {
	case "":
		return respond(obj{"id": 5, "full_name": "fiction/sample", "private": !r.invalidTarget, "archived": false, "disabled": false}, 200)
	case "/issues/7":
		return respond(obj{"id": 71, "number": 7, "repository_url": "https://api.github.com/repos/fiction/sample", "state": "open", "locked": false}, 200)
	case "/git/ref/heads/main":
		return respond(fakeRef("main", parentID), 200)
	case "/git/ref/heads/ensemble/" + r.mission:
		if !r.branch {
			return respond(obj{}, 404)
		}
		if r.stale {
			return respond(fakeRef("ensemble/"+r.mission, updated), 200)
		}
		return respond(fakeRef("ensemble/"+r.mission, afterID), 200)
	case "/git/commits/" + parentID:
		return respond(commit{SHA: parentID, Tree: object{baseTree}}, 200)
	case "/git/commits/" + afterID:
		return respond(commit{SHA: afterID, Tree: object{newTree}, Message: "Verified workspace change " + r.mission, Parents: []object{{parentID}}}, 200)
	case "/git/trees/" + baseTree, "/git/trees/" + newTree:
		sum, id := original, baseTree
		if strings.HasSuffix(path, newTree) {
			sum = updated
			id = newTree
		}
		tree := []file{{Path: r.file, Mode: "100644", Type: "blob", SHA: sum}}
		if r.secondFile != "" {
			other := secondOriginal
			if id == newTree {
				other = secondUpdated
			}
			tree = append(tree, file{Path: r.secondFile, Mode: "100644", Type: "blob", SHA: other})
		}
		return respond(obj{"sha": id, "tree": tree, "truncated": false}, 200)
	case "/git/blobs/" + secondOriginal, "/git/blobs/" + secondUpdated:
		if r.secondFile == "" {
			r.t.Fatal("unexpected second blob")
		}
		content, sum := r.secondBefore, secondOriginal
		if strings.HasSuffix(path, secondUpdated) {
			content = r.secondAfter
			sum = secondUpdated
		}
		return respond(obj{"sha": sum, "encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte(content))}, 200)
	case "/git/blobs/" + original, "/git/blobs/" + updated:
		content, sum := r.before, original
		if strings.HasSuffix(path, updated) {
			content = r.after
			sum = updated
		}
		return respond(obj{"sha": sum, "encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte(content))}, 200)
	case "/pulls":
		if r.created == "" {
			return respond([]pull{}, 200)
		}
		base := parentID
		if r.movedBase {
			base = updated
		}
		return respond([]pull{{User: actor{42}, State: "open", Number: 9, Body: r.created, Head: tip{"ensemble/" + r.mission, afterID, actor{5}}, Base: tip{"main", base, actor{5}}}}, 200)
	case "/commits/" + afterID + "/check-runs":
		app := 53
		if r.wrongApp {
			app = 54
		}
		conclusion := "success"
		if r.failed {
			conclusion = "failure"
		}
		return respond(obj{"total_count": 1, "check_runs": []obj{{"id": 91, "name": "test", "head_sha": afterID, "status": "completed", "conclusion": conclusion, "app": actor{int64(app)}}}}, 200)
	case "/issues/7/comments":
		if r.comment == "" {
			return respond([]comment{}, 200)
		}
		c := comment{33, r.comment, actor{42}}
		if r.duplicate {
			return respond([]comment{c, c}, 200)
		}
		return respond([]comment{c}, 200)
	}
	r.t.Fatal("unexpected read", path)
	return nil, invalid
}
func fixtureBroker(t *testing.T) (*Publisher, *fake, core.Dispatch) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ENSEMBLE_APP_TEST", string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})))
	scope := core.Scope{Tenant: "test", Space: "space"}
	s := project.Snapshot{ID: "snapshot1", Name: "Demo", Base: baseID, Files: map[string]string{"app.js": "old"}}
	g := config.GitHub{BotID: 42, Installation: 12, App: 17, Key: "ENSEMBLE_APP_TEST", Repository: "fiction/sample", RepoID: 5, Issue: 7, IssueID: 71, Base: "main", Files: []string{"app.js"}, Checks: map[string]int64{"test": 53}, Snapshot: s.ID, TrustedCI: true, Private: true}
	w := config.Workspace{Scope: scope, GitHub: &g, Sandbox: &config.Sandbox{Snapshot: s.ID}}
	cfg := &config.Config{Workspaces: []config.Workspace{w}}
	if err = Validate(cfg); err != nil {
		t.Fatal(err)
	}
	f := &fake{t: t, mission: "mission_a", file: "app.js", before: "old", after: "new"}
	p := &Publisher{Config: cfg, Transport: f, Authorize: func(context.Context, core.Dispatch) error { f.gates++; return nil }}
	edits := []project.Edit{{Path: "app.js", Before: "old", After: "new"}}
	after, _, err := s.Apply(edits)
	if err != nil {
		t.Fatal(err)
	}
	d := core.Dispatch{Scope: scope, Mission: core.Mission{ID: "mission_a", Mode: core.Connected, Binding: w.Binding(), Publish: true}, Candidate: core.Artifact{ID: "patch", Edits: edits, Base: s.Hash(), Hash: after.Hash()}, Verdict: core.Artifact{ID: "verifier", Verifies: "patch", Passed: true, Hash: after.Hash()}, Snapshot: s}
	return p, f, d
}
func TestPublicationAndLostResponse(t *testing.T) {
	p, f, d := fixtureBroker(t)
	for _, target := range []string{"1-branch", "2-pull-request", "3-checks", "4-issue"} {
		d.Effect = core.Effect{Target: target}
		f.dropped = target == "4-issue"
		r := p.Publish(t.Context(), d)
		if f.dropped {
			if !r.Unknown {
				t.Fatal("lost response was not held")
			}
			writes := f.posts
			d.Reconcile = true
			r = p.Publish(t.Context(), d)
			if f.posts != writes {
				t.Fatal("reconciliation wrote to the repository")
			}
		}
		if r.Reference == "" || r.Unknown || r.Failed || r.Pending || r.Head != afterID {
			t.Fatal(target, r)
		}
		d.Steps = append(d.Steps, core.Effect{Target: target, State: "confirmed", Reference: r.Reference, Head: r.Head})
	}
	if f.gates != f.calls || f.posts != 5 {
		t.Fatal(f.gates, f.calls, f.posts)
	}
	for _, flag := range []*bool{&f.wrongApp, &f.failed, &f.duplicate, &f.invalidTarget, &f.stale, &f.movedBase} {
		*flag = true
		r := p.Publish(t.Context(), d)
		if r.Reference != "" || !r.Unknown {
			t.Fatal("bad read-back allowed", r)
		}
		*flag = false
	}
}
func TestRevokedBetweenWrites(t *testing.T) {
	p, f, d := fixtureBroker(t)
	d.Effect.Target = "1-branch"
	p.Authorize = func(context.Context, core.Dispatch) error {
		if f.posts >= 1 {
			return core.ErrStale
		}
		return nil
	}
	r := p.Publish(t.Context(), d)
	if !r.Unknown || f.posts != 1 || f.branch {
		t.Fatal("continued after revocation", r, f.posts)
	}
}
