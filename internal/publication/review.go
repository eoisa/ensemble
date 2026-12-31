package publication

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/intake"
	"github.com/eoisa/isa-harness/internal/project"
)

// DestinationReview refers to a local selection receipt. It cannot certify
// what's in a service database or what a later branch will contain.
type DestinationReview struct {
	Mode         string     `json:"mode"`
	Workspace    core.Scope `json:"workspace"`
	Snapshot     string     `json:"configuredSnapshot"`
	App          int64      `json:"appId"`
	Installation int64      `json:"installationId"`
	Repository   string     `json:"repository"`
	RepositoryID int64      `json:"repositoryId"`
	Private      bool       `json:"private"`
	Issue        int        `json:"issue"`
	IssueID      int64      `json:"issueId"`
	Base         string     `json:"branch"`
	Commit       string     `json:"commit"`
	Files        int        `json:"files"`
	Selection    string     `json:"selectionSHA256"`
	FilesDigest  string     `json:"filesDigest"`
	Confirmation string     `json:"reviewSHA256"`
	CheckedAt    *time.Time `json:"checkedAt,omitempty"`
	TokenRevoked bool       `json:"tokenRevoked"`
}

var receiptDigest = regexp.MustCompile("^[0-9a-f]{64}$")
var badReceipt = errors.New("expected a created or matched Git selection receipt covering every approved publication path")

func validReview(g config.GitHub, r intake.Receipt) bool {
	if r.Action != "created" && r.Action != "matched" || !sha.MatchString(r.Base) || !receiptDigest.MatchString(r.SHA256) ||
		!receiptDigest.MatchString(r.FilesDigest) || r.Bytes < 1 || r.Bytes > 4<<20 || len(r.Files) == 0 || len(r.Files) > 100 {
		return false
	}
	paths := map[string]bool{}
	total := 0
	for i, f := range r.Files {
		if !project.Path(f.Path) || i > 0 && r.Files[i-1].Path >= f.Path || f.Bytes < 0 || f.Bytes > 128<<10 || !receiptDigest.MatchString(f.SHA256) {
			return false
		}
		paths[f.Path] = true
		total += len(f.Path) + f.Bytes
	}
	for _, p := range g.Files {
		if !paths[p] {
			return false
		}
	}
	return total <= 2<<20
}

func hashReview(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// ReviewDestination is an explicit operator command, never run in a model
// task or as part of validation. Empty confirmation is entirely offline.
func ReviewDestination(ctx context.Context, cfg *config.Config, scope core.Scope, receipt intake.Receipt, confirmation string) (DestinationReview, error) {
	return reviewDestination(ctx, cfg, scope, receipt, confirmation, nil)
}

func reviewDestination(ctx context.Context, cfg *config.Config, scope core.Scope, r intake.Receipt, confirmation string, transport http.RoundTripper) (DestinationReview, error) {
	var zero DestinationReview
	if cfg == nil || cfg.Demo || !scope.Valid() || ValidateDestinations(cfg) != nil {
		return zero, errors.New("expected a valid connected GitHub deployment")
	}
	w := cfg.Workspace(scope)
	if w == nil || w.GitHub == nil || !core.ValidID(w.GitHub.Snapshot) {
		return zero, errors.New("no reviewed GitHub destination for this workspace")
	}
	g := *w.GitHub
	if !validReview(g, r) {
		return zero, badReceipt
	}
	// Include fields absent from the human summary, such as the approved
	// file set, exact check identities and selected key environment name.
	binding, err := json.Marshal([]any{"isa github-check v1", scope, g, r})
	if err != nil {
		return zero, badReceipt
	}
	plan := DestinationReview{Mode: "offline", Workspace: scope, Snapshot: g.Snapshot, App: g.App, Installation: g.Installation, Repository: g.Repository, RepositoryID: g.RepoID, Private: g.Private, Issue: g.Issue, IssueID: g.IssueID, Base: g.Base, Commit: r.Base, Files: len(r.Files), Selection: r.SHA256, FilesDigest: r.FilesDigest, Confirmation: hashReview(binding)}
	if confirmation == "" {
		return plan, nil
	}
	if confirmation != plan.Confirmation {
		return zero, errors.New("GitHub review did not match. Review the current workspace and selection receipt offline first")
	}
	err = inspectGitHub(ctx, scope, g, r.Base, transport, func(c *client) error { return c.compareSelection(r) })
	if err != nil {
		return zero, err
	}
	now := time.Now().UTC()
	plan.Mode = "verified"
	plan.TokenRevoked = true
	plan.CheckedAt = &now
	return plan, nil
}

// The two operator inspections share exactly the same authentication,
// prohibition on writes, fixed diagnostics and cancellation cleanup.
func inspectGitHub(ctx context.Context, scope core.Scope, g config.GitHub, base string, transport http.RoundTripper, inspect func(*client) error) error {
	if ctx.Err() != nil {
		return errors.New("GitHub check cancelled before access")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	// No mission, candidate or effect can be supplied here. Reconciliation
	// permits the installation exchange at read scope and denies all writes.
	c := client{ctx: ctx, cfg: g, prefix: "/repos/" + g.Repository,
		dispatch: core.Dispatch{Scope: scope, Reconcile: true, Snapshot: project.Snapshot{Base: base}},
		http:     http.Client{Timeout: 12 * time.Second, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		authorize: func(ctx context.Context, d core.Dispatch) error {
			if !d.Reconcile || d.Effect.Target != "" || d.Mission.ID != "" || d.Scope != scope || d.Snapshot.Base != base {
				return invalid
			}
			return ctx.Err()
		},
	}
	if err := c.login(); err != nil {
		return errors.New(c.checkpoint.detail() + " No repository request was made. An unconfirmed token may remain active until expiry.")
	}
	err := inspect(&c)
	// Revoke only the validated, freshly issued token. Cancellation during
	// the inspection still permits this one bounded cleanup request.
	revoked := c.revokeReviewGrant()
	if err != nil || !revoked {
		reason := ""
		if err != nil {
			reason = c.checkpoint.detail()
		}
		if !revoked {
			if reason != "" {
				reason += " "
			}
			reason += "Could not confirm revocation of the read token. It may remain active until expiry."
		}
		return errors.New(reason)
	}
	return nil
}

func (c *client) compareSelection(r intake.Receipt) error {
	if err := c.preflight(); err != nil {
		return err
	}
	c.checkpoint = commentList
	if _, err := c.comments(); err != nil {
		return err
	}
	c.checkpoint = sourceFiles
	var base commit
	if err := c.get("/git/commits/"+r.Base, &base); err != nil || base.SHA != r.Base {
		return invalid
	}
	tree, err := c.tree(base.Tree.SHA)
	if err != nil {
		return err
	}
	source := project.Snapshot{Name: "review", Base: r.Base, Files: map[string]string{}}
	for _, f := range r.Files {
		b, err := c.blob(tree[f.Path])
		if err != nil || len(b) != f.Bytes || hashReview([]byte(b)) != f.SHA256 {
			return invalid
		}
		source.Files[f.Path] = b
	}
	if source.Validate() != nil || source.Hash() != r.FilesDigest {
		return invalid
	}
	// Check for a base that moved while we were comparing the blobs.
	c.checkpoint = baseTarget
	ref, err := c.readBranch(c.cfg.Base)
	if err != nil || ref.Object.SHA != r.Base {
		return invalid
	}
	return nil
}

func (c *client) revokeReviewGrant() bool {
	if !c.dispatch.Reconcile || c.dispatch.Effect.Target != "" || c.token == "" || c.expires.IsZero() {
		return false
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.ctx), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, "https://api.github.com/installation/token", nil)
	if err != nil {
		return false
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("User-Agent", "isa-harness")
	req.Header.Set("X-GitHub-Api-Version", "2026-03-10")
	c.token = ""
	res, err := c.http.Do(req)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == http.StatusNoContent
}
