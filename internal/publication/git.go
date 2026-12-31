package publication

import (
	"encoding/base64"
	"slices"
	"strings"

	"github.com/eoisa/isa-harness/internal/project"
)

type commit struct {
	SHA     string   `json:"sha"`
	Tree    object   `json:"tree"`
	Parents []object `json:"parents"`
	Message string   `json:"message"`
}
type file struct {
	Path string `json:"path"`
	Type string `json:"type"`
	SHA  string `json:"sha"`
	Mode string `json:"mode"`
}

func (c *client) tree(id string) (map[string]file, error) {
	var r struct {
		Entries   []file `json:"tree"`
		Truncated *bool  `json:"truncated"`
		SHA       string `json:"sha"`
	}
	if !sha.MatchString(id) {
		return nil, invalid
	}
	if err := c.get("/git/trees/"+id+"?recursive=1", &r); err != nil {
		return nil, err
	}
	if r.Truncated == nil || *r.Truncated || r.SHA != id || len(r.Entries) == 0 {
		return nil, invalid
	}
	files := map[string]file{}
	for _, f := range r.Entries {
		if f.Type != "tree" {
			if f.Path == "" || files[f.Path].Path != "" || !sha.MatchString(f.SHA) {
				return nil, invalid
			}
			files[f.Path] = f
		}
	}
	return files, nil
}
func (c *client) blob(f file) (string, error) {
	if f.Mode != "100644" || f.Type != "blob" || !sha.MatchString(f.SHA) {
		return "", invalid
	}
	var b struct {
		SHA      string  `json:"sha"`
		Encoding string  `json:"encoding"`
		Content  *string `json:"content"`
	}
	if err := c.get("/git/blobs/"+f.SHA, &b); err != nil {
		return "", err
	}
	if b.SHA != f.SHA || b.Encoding != "base64" || b.Content == nil {
		return "", invalid
	}
	text, err := base64.StdEncoding.DecodeString(*b.Content)
	if err != nil || len(text) > 128<<10 {
		return "", invalid
	}
	return string(text), nil
}

func (c *client) matchFile(f file, want string) error {
	text, err := c.blob(f)
	if err != nil || text != want {
		return invalid
	}
	return nil
}
func (c *client) branchHead() (string, error) {
	r, err := c.readBranch(c.branch)
	if err != nil {
		return "", err
	}
	return r.Object.SHA, nil
}
func (c *client) prepare() (string, error) {
	d := c.dispatch
	c.checkpoint = candidatePaths
	source := d.Snapshot
	after, _, err := source.Apply(d.Candidate.Edits)
	if err != nil || d.Candidate.Base != source.Hash() || d.Candidate.Hash != after.Hash() {
		return "", invalid
	}
	c.checkpoint = sourceFiles
	var base commit
	if err = c.get("/git/commits/"+source.Base, &base); err != nil {
		return "", err
	}
	if base.SHA != source.Base {
		return "", invalid
	}
	old, err := c.tree(base.Tree.SHA)
	if err != nil {
		return "", err
	}
	if len(source.Files) > 100 {
		return "", invalid
	}
	// Reproduce the exact authorized input, including unmodified test inputs.
	for _, p := range source.Paths() {
		if err = c.matchFile(old[p], source.Files[p]); err != nil {
			return "", err
		}
	}
	c.checkpoint = candidatePaths
	changes := []map[string]string{}
	changed := map[string]bool{}
	for _, edit := range d.Candidate.Edits {
		p := edit.Path
		if !slices.Contains(c.cfg.Files, p) || !project.Modifiable(p) || !project.SafeText(after.Files[p], 128<<10) {
			return "", invalid
		}
		changed[p] = true
		changes = append(changes, map[string]string{"path": p, "mode": "100644", "type": "blob", "content": after.Files[p]})
	}
	if d.Effect.Round > 0 {
		c.checkpoint = correctionRound
		return c.correct(old, after, changed)
	}
	c.checkpoint = missionBranch
	message := headline(d.Mission.ID, 0, d.Candidate.Hash)
	head, err := c.branchHead()
	if err == absentBranch && !d.Reconcile {
		var tree, created object
		if err = c.post("/git/trees", map[string]any{"base_tree": base.Tree.SHA, "tree": changes}, &tree); err != nil || !sha.MatchString(tree.SHA) {
			return "", ambiguous
		}
		if err = c.post("/git/commits", map[string]any{"tree": tree.SHA, "parents": []string{source.Base}, "message": message}, &created); err != nil || !sha.MatchString(created.SHA) {
			return "", ambiguous
		}
		var made ref
		if err = c.post("/git/refs", map[string]any{"ref": "refs/heads/" + c.branch, "sha": created.SHA}, &made); err != nil {
			return "", err
		}
		head, err = c.branchHead()
		if err != nil || head != created.SHA {
			return "", ambiguous
		}
	} else if err != nil {
		return "", err
	}
	return c.verifyCommit(head, source.Base, message, old, after, changed)
}
func (c *client) verifyCommit(head, parent, message string, old map[string]file, after project.Snapshot, changed map[string]bool) (string, error) {
	var written commit
	if err := c.get("/git/commits/"+head, &written); err != nil {
		return "", err
	}
	if written.SHA != head || strings.TrimSpace(written.Message) != message || len(written.Parents) != 1 || written.Parents[0].SHA != parent {
		return "", invalid
	}
	actual, err := c.tree(written.Tree.SHA)
	if err != nil {
		return "", err
	}
	if len(actual) != len(old) {
		return "", invalid
	}
	for p, f := range old {
		if changed[p] {
			if err = c.matchFile(actual[p], after.Files[p]); err != nil {
				return "", err
			}
		} else if actual[p] != f {
			return "", invalid
		}
	}
	return head, nil
}
