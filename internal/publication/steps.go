package publication

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/eoisa/ensemble/internal/core"
)

type actor struct {
	ID int64 `json:"id"`
}
type tip struct {
	Ref  string `json:"ref"`
	SHA  string `json:"sha"`
	Repo actor  `json:"repo"`
}
type pull struct {
	Number int    `json:"number"`
	User   actor  `json:"user"`
	Head   tip    `json:"head"`
	Base   tip    `json:"base"`
	State  string `json:"state"`
	Body   string `json:"body"`
}

func (c *client) findPR(head, body string) (int, error) {
	owner, _, _ := strings.Cut(c.cfg.Repository, "/")
	var pulls []pull
	if err := c.get("/pulls?state=all&per_page=100&head="+url.QueryEscape(owner+":"+c.branch)+"&base="+url.QueryEscape(c.cfg.Base), &pulls); err != nil {
		return 0, err
	}
	if pulls == nil {
		return 0, invalid
	}
	if len(pulls) == 0 {
		return 0, missing
	}
	p := pulls[0]
	if len(pulls) != 1 || p.State != "open" || p.Head.SHA != head || p.Head.Ref != c.branch || p.Base.Ref != c.cfg.Base || p.Base.SHA != c.dispatch.Snapshot.Base || p.Head.Repo.ID != c.cfg.RepoID || p.Base.Repo.ID != c.cfg.RepoID || p.User.ID != c.cfg.BotID || p.Body != body || p.Number <= 0 {
		return 0, invalid
	}
	return p.Number, nil
}
func pullBody(issue int, mission, digest string, repairLimit int) string {
	body := fmt.Sprintf("Verified change for issue #%d.\n\nCandidate digest: %s\n\nProtected checks passed. Please review before merging. No deployment requested.\n\n<!-- ensemble:%s -->", issue, digest, mission)
	if repairLimit > 0 {
		body = fmt.Sprintf("Verified change for issue #%d. This branch may receive up to %d independently verified follow-up commits after required CI failures. Review checks on the latest head before merging. No deployment requested.\n\n<!-- ensemble:%s -->", issue, repairLimit, mission)
	}
	return body
}

func (c *client) ensurePR(head string, create bool) (int, error) {
	body := pullBody(c.cfg.Issue, c.dispatch.Mission.ID, c.dispatch.Candidate.Hash, c.dispatch.Mission.RepairLimit)
	n, err := c.findPR(head, body)
	if err != missing || !create || c.dispatch.Reconcile || c.dispatch.Effect.Round > 0 {
		return n, err
	}
	var made pull
	if err = c.post("/pulls", map[string]any{"title": fmt.Sprintf("Verified change for #%d", c.cfg.Issue), "base": c.cfg.Base, "head": c.branch, "body": body, "maintainer_can_modify": false}, &made); err != nil {
		return 0, err
	}
	n, err = c.findPR(head, body)
	if err != nil || n != made.Number {
		return 0, ambiguous
	}
	return n, nil
}
func (c *client) checks(head string) (bool, []core.CheckFailure, error) {
	var res struct {
		Total *int `json:"total_count"`
		Runs  []struct {
			ID         int64  `json:"id"`
			Name       string `json:"name"`
			Head       string `json:"head_sha"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
			App        actor  `json:"app"`
		} `json:"check_runs"`
	}
	if err := c.get("/commits/"+head+"/check-runs?per_page=100&filter=latest", &res); err != nil {
		return false, nil, err
	}
	if res.Total == nil || res.Runs == nil || *res.Total != len(res.Runs) || len(res.Runs) > 100 || len(c.cfg.Checks) == 0 {
		return false, nil, invalid
	}
	var failed []core.CheckFailure
	waiting := false
	names := map[string]bool{}
	ids := map[int64]bool{}
	for _, v := range res.Runs {
		if v.ID <= 0 || ids[v.ID] || strings.TrimSpace(v.Name) == "" || v.Head != head {
			return false, nil, invalid
		}
		ids[v.ID] = true
		id, required := c.cfg.Checks[v.Name]
		if !required {
			continue
		}
		if v.App.ID != id || names[v.Name] {
			return false, nil, invalid
		}
		names[v.Name] = true
		switch v.Status {
		case "completed":
			switch v.Conclusion {
			case "failure":
				failed = append(failed, core.CheckFailure{Name: v.Name, App: v.App.ID, Run: v.ID})
			case "success":
			default:
				return false, nil, invalid
			}
		case "queued", "in_progress", "pending", "waiting", "requested":
			if v.Conclusion != "" {
				return false, nil, invalid
			}
			waiting = true
		default:
			return false, nil, invalid
		}
	}
	if waiting || len(names) != len(c.cfg.Checks) {
		return false, nil, nil
	}
	if len(failed) > 0 && !core.ValidFailures(failed) {
		return false, nil, invalid
	}
	slices.SortFunc(failed, func(a, b core.CheckFailure) int { return cmp.Compare(a.Name, b.Name) })
	return true, failed, nil
}

type comment struct {
	ID   int64  `json:"id"`
	Body string `json:"body"`
	User actor  `json:"user"`
}

func (c *client) comments() ([]comment, error) {
	var rows []comment
	if err := c.get(fmt.Sprintf("/issues/%d/comments?per_page=100", c.cfg.Issue), &rows); err != nil {
		return nil, err
	}
	if rows == nil || len(rows) > 100 {
		return nil, invalid
	}
	// An incomplete row may hide the marker for this mission.
	seen := make(map[int64]bool, len(rows))
	for _, row := range rows {
		if row.ID < 1 || seen[row.ID] || row.User.ID < 1 || strings.TrimSpace(row.Body) == "" {
			return nil, invalid
		}
		seen[row.ID] = true
	}
	return rows, nil
}
func (c *client) findComment(marker, body string) (int64, error) {
	rows, err := c.comments()
	if err != nil {
		return 0, err
	}
	var id int64
	for _, row := range rows {
		if row.User.ID != c.cfg.BotID || !strings.Contains(row.Body, marker) {
			continue
		}
		if row.Body != body || id > 0 {
			return 0, invalid
		}
		id = row.ID
	}
	if id == 0 {
		return 0, missing
	}
	return id, nil
}
func commentBody(mission string, pr int, head string) (string, string) {
	marker := "<!-- ensemble:" + mission + " -->"
	body := fmt.Sprintf("Pull request #%d is ready for human review. Required checks passed on %s. No merge or deployment was performed. Live impact remains unmeasured.\n\n%s", pr, head, marker)
	return marker, body
}

func (c *client) updateIssue(pr int, head string) (int64, error) {
	marker, body := commentBody(c.dispatch.Mission.ID, pr, head)
	id, err := c.findComment(marker, body)
	if err != missing || c.dispatch.Reconcile {
		return id, err
	}
	var made comment
	if err = c.post(fmt.Sprintf("/issues/%d/comments", c.cfg.Issue), map[string]string{"body": body}, &made); err != nil {
		return 0, err
	}
	id, err = c.findComment(marker, body)
	if err != nil || id != made.ID {
		return 0, ambiguous
	}
	return id, nil
}
func (c *client) perform() (core.Result, error) {
	var r core.Result
	target := c.dispatch.Effect.Target
	if target == "1-branch" {
		head, err := c.prepare()
		return core.Result{Reference: c.url + "/tree/" + c.branch, Head: head, Detail: "Verified remote tree and parent"}, err
	}
	c.checkpoint = missionBranch
	head, err := c.branchHead()
	if err != nil {
		return r, err
	}
	prior := map[string]core.Effect{}
	for _, e := range c.dispatch.Steps {
		if e.State == "confirmed" {
			prior[e.Target] = e
		}
	}
	if prior["1-branch"].Head != head {
		return r, invalid
	}
	c.checkpoint = pullTarget
	pr, err := c.ensurePR(head, target == "2-pull-request")
	if err != nil {
		return r, err
	}
	link := c.url + "/pull/" + strconv.Itoa(pr)
	if c.dispatch.Effect.Round > 0 && link != c.dispatch.Mission.Repairs[0].Pull.Reference {
		return r, invalid
	}
	if target == "2-pull-request" {
		return core.Result{Reference: link, Head: head, Detail: "Verified open pull request"}, nil
	}
	if prior["2-pull-request"].Reference != link || prior["2-pull-request"].Head != head {
		return r, invalid
	}
	c.checkpoint = checkTarget
	ok, failed, err := c.checks(head)
	if err != nil {
		return r, err
	}
	if !ok {
		return core.Result{Pending: true, Detail: "Waiting for required checks on the current head"}, nil
	}
	if len(failed) > 0 {
		if target != "3-checks" || c.dispatch.Mission.RepairLimit == 0 || c.dispatch.Reconcile {
			return r, invalid
		}
		return core.Result{Reference: link + "/checks", Head: head, Failed: true, Detail: "Required CI failed on the confirmed pull request head", FailedChecks: failed}, nil
	}
	if target == "3-checks" {
		return core.Result{Reference: link + "/checks", Head: head, Detail: "All configured checks passed"}, nil
	}
	if target != "4-issue" || prior["3-checks"].Head != head {
		return r, invalid
	}
	c.checkpoint = commentTarget
	id, err := c.updateIssue(pr, head)
	if err != nil {
		return r, err
	}
	return core.Result{Reference: fmt.Sprintf("%s/issues/%d#issuecomment-%d", c.url, c.cfg.Issue, id), Head: head, Detail: "Confirmed one bot-owned progress comment"}, nil
}
