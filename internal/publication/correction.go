package publication

import (
	"encoding/base64"
	"encoding/json"

	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
)

// Validate every link to the original destination. The store separately
// authenticates the dispatch digest before each request.
func authorizedRound(d core.Dispatch, g config.GitHub) bool {
	m, e := d.Mission, d.Effect
	n := len(m.Repairs)
	if n != e.Round || m.Repairing || n > m.RepairLimit || m.RepairLimit > core.MaxCorrections || m.RepairLimit > g.RepairLimit ||
		(d.Previous != nil) != (n > 0 && e.Target == "1-branch") {
		return false
	}
	if n == 0 {
		return true
	}
	if e.Artifact != d.Candidate.ID || e.Verdict != d.Verdict.ID || e.Mission != m.ID || e.Revision != m.Revision {
		return false
	}
	root := "https://github.com/" + g.Repository
	for i, r := range m.Repairs {
		b, p, h := r.Branch, r.Pull, r.Check
		if b.Reference != root+"/tree/isa/"+m.ID || !sha.MatchString(b.Head) || !strings.HasPrefix(p.Reference, root+"/pull/") ||
			p.Reference != m.Repairs[0].Pull.Reference || h.Reference != p.Reference+"/checks" || b.Artifact == "" || b.Artifact == e.Artifact || b.Verdict == "" ||
			b.Target != "1-branch" || p.Target != "2-pull-request" || h.Target != "3-checks" ||
			b.State != "confirmed" || p.State != "confirmed" || h.State != "failed" || !core.ValidFailures(h.FailedChecks) {
			return false
		}
		for _, receipt := range []core.Effect{b, p, h} {
			if receipt.Mission != m.ID || receipt.Revision != m.Revision || receipt.Round != i || receipt.Head != b.Head || receipt.Artifact != b.Artifact || receipt.Verdict != b.Verdict {
				return false
			}
		}
		for _, failure := range h.FailedChecks {
			if g.Checks[failure.Name] != failure.App {
				return false
			}
		}
	}
	return d.Previous == nil || d.Previous.ID == m.Repairs[n-1].Branch.Artifact && d.Previous.Hash != d.Candidate.Hash
}

const correctQuery = `mutation Correct($input: CreateCommitOnBranchInput!) {
  createCommitOnBranch(input: $input) { clientMutationId commit { oid } }
}`

type addition struct {
	Path     string `json:"path"`
	Contents string `json:"contents"`
}
type update struct {
	Branch struct {
		ID string `json:"id"`
	} `json:"branch"`
	Expected string `json:"expectedHeadOid"`
	Message  struct {
		Headline string `json:"headline"`
	} `json:"message"`
	ClientID string `json:"clientMutationId"`
	Changes  struct {
		Additions []addition `json:"additions"`
	} `json:"fileChanges"`
}
type commitMutation struct {
	Query     string `json:"query"`
	Variables struct {
		Input update `json:"input"`
	} `json:"variables"`
}

func (c *client) approvedWrite(path string, data any) bool {
	if path == fmt.Sprintf("/app/installations/%d/access_tokens", c.cfg.Installation) {
		return c.approvedGrant(data)
	}
	d := c.dispatch
	if d.Reconcile {
		return false
	}
	switch d.Effect.Target {
	case "1-branch":
		if d.Effect.Round == 0 {
			return path == c.prefix+"/git/trees" || path == c.prefix+"/git/commits" || path == c.prefix+"/git/refs"
		}
		op, ok := data.(commitMutation)
		return path == "/graphql" && d.Previous != nil && !c.wrote && ok && op.Query == correctQuery
	case "2-pull-request":
		return d.Effect.Round == 0 && path == c.prefix+"/pulls"
	case "4-issue":
		return path == fmt.Sprintf("%s/issues/%d/comments", c.prefix, c.cfg.Issue)
	default:
		return false
	}
}

func headline(id string, round int, digest string) string {
	if round == 0 {
		return "Verified workspace change " + id
	}
	return fmt.Sprintf("Verified workspace correction %s %d %s", id, round, digest)
}

// This is the only permitted operation on an existing branch. Preconditions
// cover a concurrent branch edit even after the last local authority check.
// An uncertain response switches the broker to read-only reconciliation.
func (c *client) advance(node, parent, message string, before, after project.Snapshot) (string, error) {
	var q commitMutation
	q.Query = correctQuery
	v := &q.Variables.Input
	v.Branch.ID = node
	v.Expected = parent
	v.Message.Headline = message
	v.ClientID = c.dispatch.Effect.ID + "-" + strconv.Itoa(c.dispatch.Effect.Round)
	for _, p := range after.Paths() {
		if before.Files[p] == after.Files[p] {
			continue
		}
		if !slices.Contains(c.cfg.Files, p) || !project.Modifiable(p) || !project.SafeText(after.Files[p], 128<<10) {
			return "", invalid
		}
		// A file touched only by the previous candidate must be restored too.
		v.Changes.Additions = append(v.Changes.Additions, addition{p, base64.StdEncoding.EncodeToString([]byte(after.Files[p]))})
	}
	if len(v.Changes.Additions) == 0 || len(v.Changes.Additions) > 24 {
		return "", invalid
	}
	var reply struct {
		Errors []json.RawMessage `json:"errors"`
		Data   struct {
			Created struct {
				ClientID string `json:"clientMutationId"`
				Commit   struct {
					OID string `json:"oid"`
				} `json:"commit"`
			} `json:"createCommitOnBranch"`
		} `json:"data"`
	}
	if err := c.request("POST", "/graphql", q, &reply); err != nil {
		return "", err
	}
	result := reply.Data.Created
	if len(reply.Errors) != 0 || result.ClientID != v.ClientID || !sha.MatchString(result.Commit.OID) || result.Commit.OID == parent {
		return "", ambiguous
	}
	head, err := c.branchHead()
	if err != nil || head != result.Commit.OID {
		return "", ambiguous
	}
	return head, nil
}

func (c *client) samePull(head string) error {
	pr, err := c.ensurePR(head, false)
	if err != nil {
		return err
	}
	if c.url+"/pull/"+strconv.Itoa(pr) != c.dispatch.Mission.Repairs[0].Pull.Reference {
		return invalid
	}
	return nil
}

func (c *client) correct(old map[string]file, after project.Snapshot, changed map[string]bool) (string, error) {
	d := c.dispatch
	round := d.Effect.Round
	last := d.Mission.Repairs[round-1]
	parent := last.Branch.Head
	before, _, err := d.Snapshot.Apply(d.Previous.Edits)
	if err != nil || d.Previous.Base != d.Snapshot.Hash() || d.Previous.Hash != before.Hash() || d.Previous.Hash == after.Hash() {
		return "", invalid
	}
	priorEdits := map[string]bool{}
	for _, edit := range d.Previous.Edits {
		if !slices.Contains(c.cfg.Files, edit.Path) || !project.Modifiable(edit.Path) {
			return "", invalid
		}
		priorEdits[edit.Path] = true
	}
	priorParent := d.Snapshot.Base
	if round > 1 {
		priorParent = d.Mission.Repairs[round-2].Branch.Head
	}
	if _, err = c.verifyCommit(parent, priorParent, headline(d.Mission.ID, round-1, before.Hash()), old, before, priorEdits); err != nil {
		return "", err
	}
	var branch struct {
		Ref    string `json:"ref"`
		Node   string `json:"node_id"`
		Object object `json:"object"`
	}
	if err = c.get("/git/ref/heads/"+c.branch, &branch); err != nil {
		return "", err
	}
	head := branch.Object.SHA
	if branch.Ref != "refs/heads/"+c.branch || branch.Node == "" || len(branch.Node) > 512 || !sha.MatchString(head) {
		return "", invalid
	}
	message := headline(d.Mission.ID, round, after.Hash())
	if head == parent {
		if d.Reconcile {
			return "", invalid
		}
		if err = c.samePull(parent); err != nil {
			return "", err
		}
		ready, failures, err := c.checks(parent)
		if err != nil || !ready || !slices.Equal(failures, last.Check.FailedChecks) {
			return "", invalid
		}
		head, err = c.advance(branch.Node, parent, message, before, after)
		if err != nil {
			return "", err
		}
	}
	if _, err = c.verifyCommit(head, parent, message, old, after, changed); err != nil {
		return "", err
	}
	if err = c.samePull(head); err != nil {
		return "", err
	}
	return head, nil
}
