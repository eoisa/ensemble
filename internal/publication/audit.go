package publication

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/project"
)

// PublicationAudit is an independent, point-in-time comparison. It cannot
// advance the scheduler, reconcile an unknown effect or create a missing PR.
type PublicationAudit struct {
	Mode         string           `json:"mode"`
	Workspace    core.Scope       `json:"workspace"`
	Mission      string           `json:"mission"`
	Revision     int              `json:"revision"`
	Snapshot     string           `json:"snapshot"`
	Repository   string           `json:"repository"`
	RepositoryID int64            `json:"repositoryId"`
	Private      bool             `json:"private"`
	App          int64            `json:"appId"`
	Installation int64            `json:"installationId"`
	Bot          int64            `json:"botId"`
	Issue        int              `json:"issue"`
	IssueID      int64            `json:"issueId"`
	Base         string           `json:"base"`
	BaseCommit   string           `json:"baseCommit"`
	Branch       string           `json:"branch"`
	Head         string           `json:"head"`
	Commits      int              `json:"commits"`
	Files        int              `json:"files"`
	Checks       map[string]int64 `json:"checks"`
	Pull         string           `json:"pull"`
	Comment      string           `json:"comment"`
	Record       string           `json:"recordSHA256"`
	Confirmation string           `json:"reviewSHA256"`
	CheckedAt    *time.Time       `json:"checkedAt,omitempty"`
	TokenRevoked bool             `json:"tokenRevoked"`
}

func numberedLink(prefix, link string) bool {
	tail, ok := strings.CutPrefix(link, prefix)
	if !ok {
		return false
	}
	n, err := strconv.ParseInt(tail, 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == tail
}

func auditRecord(w *config.Workspace, r core.GitHubRecord) bool {
	g := w.GitHub
	if g == nil || w.Scope != r.Scope || w.Binding() != r.Binding || g.Snapshot != r.Snapshot ||
		!core.ValidID(r.Mission) || !core.ValidID(r.Snapshot) || r.Revision < 1 || r.Record != r.Digest() ||
		len(r.Paths) == 0 || len(r.Paths) > 100 || len(r.Commits) == 0 ||
		r.RepairLimit < 0 || r.RepairLimit > g.RepairLimit || r.RepairLimit > core.MaxCorrections ||
		len(r.Commits) > 1+r.RepairLimit {
		return false
	}
	for i, p := range r.Paths {
		if !project.Path(p) || i > 0 && p <= r.Paths[i-1] {
			return false
		}
	}
	for _, p := range g.Files {
		if !slices.Contains(r.Paths, p) {
			return false
		}
	}
	heads := map[string]bool{}
	sets := map[string]bool{}
	for _, v := range append([]core.GitHubCommit{r.Base}, r.Commits...) {
		if !sha.MatchString(v.Commit) || !receiptDigest.MatchString(v.Files) || heads[v.Commit] || sets[v.Files] {
			return false
		}
		heads[v.Commit] = true
		sets[v.Files] = true
	}
	url := "https://github.com/" + g.Repository
	return numberedLink(url+"/pull/", r.Pull) && numberedLink(fmt.Sprintf("%s/issues/%d#issuecomment-", url, g.Issue), r.Comment)
}

// AuditPublication contacts only the configured destination, and only on
// presentation of the current review digest. Supplied links are compared as
// strings. They are never followed, parsed as origins or used as request paths.
func AuditPublication(ctx context.Context, cfg *config.Config, scope core.Scope, r core.GitHubRecord, confirmation string) (PublicationAudit, error) {
	return auditPublication(ctx, cfg, scope, r, confirmation, nil)
}

func auditPublication(ctx context.Context, cfg *config.Config, scope core.Scope, r core.GitHubRecord, confirmation string, transport http.RoundTripper) (PublicationAudit, error) {
	var zero PublicationAudit
	if cfg == nil || cfg.Demo || !scope.Valid() || ValidateDestinations(cfg) != nil {
		return zero, errors.New("expected a valid connected GitHub deployment")
	}
	w := cfg.Workspace(scope)
	if w == nil || !auditRecord(w, r) {
		return zero, errors.New("expected an intact GitHub delivery record for the configured workspace, repository, issue and source")
	}
	g := *w.GitHub
	binding, err := json.Marshal([]any{"ensemble github-audit v1", scope, g, r})
	if err != nil {
		return zero, err
	}
	plan := PublicationAudit{Mode: "offline", Workspace: scope, Mission: r.Mission, Revision: r.Revision, Snapshot: r.Snapshot,
		Repository: g.Repository, RepositoryID: g.RepoID, Private: g.Private, App: g.App, Installation: g.Installation, Bot: g.BotID,
		Issue: g.Issue, IssueID: g.IssueID, Base: g.Base, BaseCommit: r.Base.Commit, Branch: "ensemble/" + r.Mission,
		Head: r.Commits[len(r.Commits)-1].Commit, Commits: len(r.Commits), Files: len(r.Paths), Checks: g.Checks,
		Pull: r.Pull, Comment: r.Comment, Record: r.Record, Confirmation: hashReview(binding)}
	if confirmation == "" {
		return plan, nil
	}
	if confirmation != plan.Confirmation {
		return zero, errors.New("review the current publication and destination offline before contacting GitHub")
	}
	err = inspectGitHub(ctx, scope, g, plan.BaseCommit, transport, func(c *client) error {
		c.branch = plan.Branch
		return c.auditPublication(r)
	})
	if err != nil {
		return zero, err
	}
	now := time.Now().UTC()
	plan.Mode = "verified"
	plan.CheckedAt = &now
	plan.TokenRevoked = true
	return plan, nil
}

func (c *client) auditPublication(r core.GitHubRecord) error {
	if err := c.preflight(); err != nil {
		return err
	}
	last := r.Commits[len(r.Commits)-1]
	c.checkpoint = missionBranch
	if head, err := c.branchHead(); err != nil || head != last.Commit {
		return invalid
	}
	if err := c.auditCommits(r); err != nil {
		return err
	}

	url := "https://github.com/" + c.cfg.Repository
	c.checkpoint = pullTarget
	pr, err := c.findPR(last.Commit, pullBody(c.cfg.Issue, r.Mission, last.Files, r.RepairLimit))
	if err != nil || url+"/pull/"+strconv.Itoa(pr) != r.Pull {
		return invalid
	}
	c.checkpoint = checkTarget
	done, failed, err := c.checks(last.Commit)
	if err != nil || !done || len(failed) != 0 {
		return invalid
	}
	c.checkpoint = commentTarget
	marker, body := commentBody(r.Mission, pr, last.Commit)
	id, err := c.findComment(marker, body)
	if err != nil || fmt.Sprintf("%s/issues/%d#issuecomment-%d", url, c.cfg.Issue, id) != r.Comment {
		return invalid
	}

	// These resources cannot be read in one remote snapshot. Re-read both
	// Git references and the repository and issue identity before reporting.
	if err := c.preflight(); err != nil {
		return err
	}
	c.checkpoint = missionBranch
	if head, err := c.branchHead(); err != nil || head != last.Commit {
		return invalid
	}
	return nil
}

// Validate every full tree relative to the original source. Corrections can
// undo an earlier edit. They still cannot change any unapproved path.
func (c *client) auditCommits(r core.GitHubRecord) error {
	var original map[string]file
	var parent string
	cache := map[string]string{}
	for i, rec := range append([]core.GitHubCommit{r.Base}, r.Commits...) {
		c.checkpoint = sourceFiles
		if i > 0 {
			c.checkpoint = correctionRound
		}
		var got commit
		if err := c.get("/git/commits/"+rec.Commit, &got); err != nil || got.SHA != rec.Commit {
			return invalid
		}
		if i > 0 && (len(got.Parents) != 1 || got.Parents[0].SHA != parent || strings.TrimSpace(got.Message) != headline(r.Mission, i-1, rec.Files)) {
			return invalid
		}
		files, err := c.tree(got.Tree.SHA)
		if err != nil {
			return err
		}
		if i == 0 {
			original = files
		}
		if len(files) != len(original) {
			return invalid
		}
		for path, old := range original {
			f, ok := files[path]
			if !ok || (f != old && !slices.Contains(c.cfg.Files, path)) {
				return invalid
			}
		}
		snap := project.Snapshot{Name: "audit", Base: r.Base.Commit, Files: map[string]string{}}
		for _, p := range r.Paths {
			f := files[p]
			if f.Type != "blob" || f.Mode != "100644" {
				return invalid
			}
			b, ok := cache[f.SHA]
			if !ok {
				b, err = c.blob(f)
				if err != nil {
					return err
				}
				cache[f.SHA] = b
			}
			snap.Files[p] = b
		}
		if snap.Validate() != nil || snap.Hash() != rec.Files {
			return invalid
		}
		parent = rec.Commit
	}
	return nil
}
