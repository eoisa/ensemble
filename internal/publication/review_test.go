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

	"github.com/eoisa/isa-harness/internal/intake"
	"github.com/eoisa/isa-harness/internal/project"
)

type checkTransport struct {
	*fake
	revoked, branchReads int
	cancel               func()
	rejectRevoke         bool
	movedOnSecondRead    bool
	redirect             bool
}

func (r *checkTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r.t.Helper()
	if req.URL.Scheme != "https" || req.URL.Host != "api.github.com" || req.Header.Get("X-GitHub-Api-Version") != "2026-03-10" || r.revoked != 0 {
		r.t.Fatal("unsafe request")
	}
	if req.Method == http.MethodDelete {
		if req.URL.String() != "https://api.github.com/installation/token" || req.Header.Get("Authorization") != "Bearer issuer-test-token" || req.Context().Err() != nil || req.Body != nil {
			r.t.Fatal("invalid cleanup")
		}
		r.revoked++
		code := 204
		if r.rejectRevoke {
			code = 403
		}
		return &http.Response{StatusCode: code, Header: make(http.Header), Body: http.NoBody}, nil
	}
	if req.Method != http.MethodGet && (req.Method != http.MethodPost || req.URL.Path != "/app/installations/12/access_tokens") {
		r.t.Fatal("unexpected mutation")
	}
	if req.Method == http.MethodGet && req.Body != nil {
		r.t.Fatal("unexpected payload")
	}
	res, err := r.fake.RoundTrip(req)
	if req.URL.Path == "/repos/fiction/sample/git/ref/heads/main" {
		r.branchReads++
		if r.movedOnSecondRead && r.branchReads == 2 {
			res.Body.Close()
			b, _ := json.Marshal(fakeRef("main", afterID))
			res.Body = io.NopCloser(strings.NewReader(string(b)))
		}
	}
	if req.URL.Path == "/repos/fiction/sample" {
		if r.cancel != nil {
			r.cancel()
		}
		if r.redirect {
			res.StatusCode = 302
			res.Header.Set("Location", "https://example.invalid/hidden-detail")
		}
	}
	return res, err
}

func localReceipt(s map[string]string) intake.Receipt {
	source := project.Snapshot{Files: s}
	r := intake.Receipt{Base: baseID, FilesDigest: source.Hash(), Action: "created", Bytes: 780, SHA256: strings.Repeat("3", 64)}
	for _, p := range source.Paths() {
		r.Files = append(r.Files, intake.File{Path: p, Bytes: len(s[p]), SHA256: hashReview([]byte(s[p]))})
	}
	return r
}

func TestReviewDestination(t *testing.T) {
	for _, test := range []string{"match", "wrong size", "wrong hash", "wrong aggregate", "moved", "bad grant", "revocation refused", "redirect", "cancel", "source changed"} {
		t.Run(test, func(t *testing.T) {
			p, f, d := fixtureBroker(t)
			f.secondFile = "lib/x.js"
			f.secondBefore = "private remote detail"
			transport := &checkTransport{fake: f}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			r := localReceipt(map[string]string{f.file: f.before, f.secondFile: f.secondBefore})
			wantRevoke := 1
			switch test {
			case "wrong size":
				r.Files[1].Bytes++
			case "wrong hash":
				r.Files[1].SHA256 = r.SHA256
			case "wrong aggregate":
				r.FilesDigest = r.SHA256
			case "moved":
				transport.movedOnSecondRead = true
			case "bad grant":
				f.editGrant = func(grant obj) { grant["permissions"] = obj{"issues": "write"} }
				wantRevoke = 0
			case "revocation refused":
				transport.rejectRevoke = true
			case "redirect":
				transport.redirect = true
			case "cancel":
				transport.cancel = cancel
			case "source changed":
				f.before = "new"
			}
			preview, err := reviewDestination(ctx, p.Config, d.Scope, r, "", transport)
			if err != nil || preview.Mode != "offline" || preview.CheckedAt != nil || preview.TokenRevoked || len(preview.Confirmation) != 64 || f.calls != 0 || transport.revoked != 0 {
				t.Fatal("preview was not offline", err)
			}
			out, err := reviewDestination(ctx, p.Config, d.Scope, r, preview.Confirmation, transport)
			if test == "match" {
				if err != nil || out.Mode != "verified" || out.CheckedAt == nil || !out.TokenRevoked || out.Files != 2 || out.Commit != baseID || out.RepositoryID != 5 || out.IssueID != 71 || out.Confirmation != preview.Confirmation || transport.branchReads != 2 {
					t.Fatal("expected a complete result", out, err)
				}
			} else if err == nil || out.Mode != "" || test == "revocation refused" && !strings.Contains(err.Error(), "revocation") {
				t.Fatal("failed to hold", out, err)
			}
			if f.posts != 0 || len(f.permissions) != 1 || !maps.Equal(f.permissions[0], map[string]string{"issues": "read", "checks": "read", "pull_requests": "read", "contents": "read"}) || transport.revoked != wantRevoke {
				t.Fatal("incorrect scope or lifecycle", f.posts, f.permissions, transport.revoked)
			}
			if test == "bad grant" && f.calls != 1 {
				t.Fatal("used unapproved token")
			}
			raw, _ := json.Marshal(out)
			for _, secret := range []string{"issuer-test-token", "private remote detail", "hidden-detail", "lib/x.js", "ISA_APP_TEST"} {
				if strings.Contains(fmt.Sprint(string(raw), err), secret) {
					t.Fatal("raw detail escaped")
				}
			}
		})
	}
}

func TestReviewDestinationBindsInputs(t *testing.T) {
	p, f, d := fixtureBroker(t)
	r := localReceipt(d.Snapshot.Files)
	run := func(r intake.Receipt, pin string) (DestinationReview, error) {
		return reviewDestination(t.Context(), p.Config, d.Scope, r, pin, f)
	}
	original, err := run(r, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*intake.Receipt){
		func(r *intake.Receipt) { r.Action = "preview" },
		func(r *intake.Receipt) { r.Base = "HEAD" },
		func(r *intake.Receipt) { r.Files = append(r.Files, r.Files[0]) },
		func(r *intake.Receipt) { r.Files[0].Path = "other.js" },
		func(r *intake.Receipt) { r.Files[0].SHA256 = "" },
		func(r *intake.Receipt) { r.Files[0].Bytes = 1 << 20 },
	} {
		fresh := localReceipt(d.Snapshot.Files)
		change(&fresh)
		if _, err := run(fresh, ""); err == nil {
			t.Fatal("bad receipt accepted")
		}
	}
	r.Action = "matched"
	if _, err = run(r, original.Confirmation); err == nil {
		t.Fatal("stale receipt")
	}
	r.Action = "created"
	p.Config.Workspaces[0].GitHub.Checks["test"]++
	if _, err = run(r, original.Confirmation); err == nil {
		t.Fatal("stale destination")
	}
	if f.calls != 0 {
		t.Fatal("made contact before exact review")
	}
}
