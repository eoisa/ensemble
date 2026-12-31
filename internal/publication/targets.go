package publication

import (
	"encoding/json"
	"fmt"

	"github.com/eoisa/isa-harness/internal/strictjson"
)

// A client handles exactly one publication attempt. Only the current fixed
// diagnostic can escape to a receipt. A failed parse, authorization loss or
// conflicting response must never include a remote body, URL or credential.
type checkpoint uint8

const (
	appGrant checkpoint = iota
	repositoryTarget
	issueTarget
	baseTarget
	sourceFiles
	candidatePaths
	missionBranch
	correctionRound
	pullTarget
	checkTarget
	commentTarget
	dispatchAuthority
)

func (s checkpoint) detail() string {
	switch s {
	case appGrant:
		return "Could not verify the GitHub App installation grant. Check the key, installation, repository and exact permissions."
	case repositoryTarget:
		return "Could not verify the GitHub repository. Check its identity, visibility and whether it is active."
	case issueTarget:
		return "Could not verify the GitHub issue. Check its identity and confirm that it is open and unlocked."
	case baseTarget:
		return "Could not verify the base branch at the approved commit. Compare the current branch with the imported snapshot."
	case sourceFiles:
		return "Could not verify the approved commit and source files. Compare the snapshot with the remote Git tree."
	case candidatePaths:
		return "Could not verify the approved edit. Check the candidate, snapshot and permitted files."
	case missionBranch:
		return "Could not confirm the mission branch. Check its commit, parent and changed files."
	case correctionRound:
		return "Could not verify the correction. Check the previous verdict, pull request and branch history."
	case pullTarget:
		return "Could not confirm the open pull request. Check the author and both branch commits."
	case checkTarget:
		return "Could not verify required checks. Check the commit, results and trusted GitHub App identities."
	case commentTarget:
		return "Could not confirm one matching issue comment from the approved bot. Inspect the issue before taking further action."
	case dispatchAuthority:
		return "Could not confirm publication authority. Review the current mission and assignment before proceeding."
	default:
		return "Could not confirm publication."
	}
}

// Accept additional descriptive fields but never let repeated fields change
// the identity of the target as encoding/json decodes it.
func (c *client) readTarget(path string, dest any) error {
	var raw json.RawMessage
	if err := c.get(path, &raw); err != nil {
		return err
	}
	if strictjson.Object(raw) != nil || json.Unmarshal(raw, dest) != nil {
		return invalid
	}
	return nil
}

type ref struct {
	Ref    string `json:"ref"`
	Node   string `json:"node_id"`
	Object struct {
		Type string `json:"type"`
		SHA  string `json:"sha"`
	} `json:"object"`
}

func (c *client) readBranch(name string) (ref, error) {
	var r ref
	if err := c.readTarget("/git/ref/heads/"+name, &r); err != nil {
		return ref{}, err
	}
	if r.Ref != "refs/heads/"+name || r.Object.Type != "commit" || !sha.MatchString(r.Object.SHA) {
		return ref{}, invalid
	}
	return r, nil
}

func (c *client) preflight() error {
	g := c.cfg
	c.checkpoint = repositoryTarget
	var repository struct {
		ID       int64  `json:"id"`
		Name     string `json:"full_name"`
		Private  *bool  `json:"private"`
		Archived *bool  `json:"archived"`
		Disabled *bool  `json:"disabled"`
	}
	if err := c.readTarget("", &repository); err != nil {
		return err
	}
	if repository.ID != g.RepoID || repository.Name != g.Repository || repository.Private == nil || *repository.Private != g.Private ||
		repository.Disabled == nil || *repository.Disabled || repository.Archived == nil || *repository.Archived {
		return invalid
	}

	c.checkpoint = issueTarget
	var issue struct {
		ID         int64           `json:"id"`
		Number     int             `json:"number"`
		Repository string          `json:"repository_url"`
		State      string          `json:"state"`
		PR         json.RawMessage `json:"pull_request"`
		Locked     *bool           `json:"locked"`
	}
	if err := c.readTarget(fmt.Sprintf("/issues/%d", g.Issue), &issue); err != nil {
		return err
	}
	if issue.ID != g.IssueID || issue.Number != g.Issue || issue.Repository != "https://api.github.com"+c.prefix ||
		issue.PR != nil || issue.State != "open" || issue.Locked == nil || *issue.Locked {
		return invalid
	}
	c.checkpoint = baseTarget
	base, err := c.readBranch(g.Base)
	if err != nil {
		return err
	}
	if base.Object.SHA != c.dispatch.Snapshot.Base {
		return invalid
	}
	return nil
}
