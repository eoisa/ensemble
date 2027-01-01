package intake

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eoisa/ensemble/internal/project"
)

func TestReviewBundle(t *testing.T) {
	dir, git, put := repo(t)
	sub := project.Snapshot{Name: "Example", Brief: "Internal brief marker", Files: map[string]string{
		"-feature/js/a.js": "old\n", "-feature/js/b.js": "also old\n", "src/second.js": "before\n", "COPY": "baseline\n", "guide": "readonly\n",
	}}
	for p, s := range sub.Files {
		put(p, s)
	}
	put("-feature/key", "private unrelated content")
	put("unchanged/file", "private unrelated content")
	put("line\nwith\ttab", "unusual name")
	put(".gitattributes", "*.js filter=trap\n")
	git("add", "--all")
	git("commit", "-qm", "Original subject stays private")
	sub.Base = git("rev-parse", "HEAD")
	put("COPY", "local pending changes")
	git("add", "COPY")
	git("commit", "-qm", "later history")
	put("src/second.js", "unstaged change")
	put("-feature/js/a.js", "staged change")
	git("add", "--", "-feature/js/a.js")
	git("config", "filter.trap.smudge", "false")
	git("config", "filter.trap.clean", "false")
	before := func() string { return git("show-ref") + git("ls-files", "-s") + git("count-objects", "-v") }
	original := before()
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "user.name")
	t.Setenv("GIT_CONFIG_VALUE_0", "Other author")
	t.Setenv("GIT_DIR", t.TempDir())
	t.Setenv("GIT_INDEX_FILE", filepath.Join(dir, "bad-index"))
	t.Setenv("GIT_OBJECT_DIRECTORY", t.TempDir())
	edits := []project.Edit{
		{Path: "src/second.js", Before: "before\n", After: "after\n"},
		{Path: "COPY", Before: "baseline", After: "copy changed"},
		{Path: "-feature/js/a.js", Before: "old", After: "same"},
		{Path: "-feature/js/b.js", Before: "also old", After: "same"},
	}
	mission := "mission_" + strings.Repeat("a", 26)
	dest := filepath.Join(t.TempDir(), "one.bundle")
	makeBundle := func(name string, s project.Snapshot, changes []project.Edit) (Bundle, error) {
		return PrepareBundle(t.Context(), dir, name, mission, 2, strings.Repeat("9", 64), 1712312345, s, changes)
	}
	b, err := makeBundle(dest, sub, edits)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_AUTHOR_DATE", "1700000000 -0400")
	t.Setenv("GIT_COMMITTER_DATE", "1700000800 +0500")
	again, err := makeBundle(filepath.Join(t.TempDir(), "retry.bundle"), sub, edits)
	if err != nil || b.VerdictUnix != 1712312345 || again.Commit != b.Commit || !bytes.Equal(again.Data, b.Data) {
		t.Fatal("unstable review bundle", err)
	}
	for _, stamp := range []int64{-1, 0, 253402300800} {
		if _, err := PrepareBundle(t.Context(), dir, dest, mission, 2, strings.Repeat("9", 64), stamp, sub, edits); err == nil {
			t.Fatal("accepted invalid verdict time", stamp)
		}
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatal("released bundle before final authorization")
	}
	if b.Parent != sub.Base || !b.MatchesReceipt(mission, 2) || !objectID.MatchString(b.Commit) || b.Ref != "refs/heads/ensemble-review/"+mission+"-r2" || bytes.Contains(b.Data, []byte("Original subject")) {
		t.Fatal("incorrect review identity or metadata")
	}
	if original != before() {
		t.Fatal("wrote to source repository")
	}
	if local, _ := os.ReadFile(filepath.Join(dir, "src/second.js")); string(local) != "unstaged change" {
		t.Fatal("touched developer file")
	}
	if _, err := os.Stat(filepath.Join(dir, "bad-index")); !os.IsNotExist(err) {
		t.Fatal("used caller's index")
	}
	// Inspect the exact set of exported objects without access to the base.
	// Three new blobs (two paths share one), four trees, one new commit.
	rawDir, rawGit, _ := repo(t)
	_, pack, ok := bytes.Cut(b.Data, []byte("\n\n"))
	if !ok {
		t.Fatal("missing header")
	}
	cmd := exec.Command("git", "unpack-objects", "-q")
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + rawDir, "GIT_CONFIG_NOSYSTEM=1"}
	cmd.Dir = rawDir
	cmd.Stdin = bytes.NewReader(pack)
	if log, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(log))
	}
	var blobs []string
	counts := map[string]int{}
	for _, object := range strings.Split(rawGit("cat-file", "--batch-all-objects", "--batch-check=%(objectname) %(objecttype)"), "\n") {
		id, kind, _ := strings.Cut(object, " ")
		counts[kind]++
		if kind == "blob" {
			blobs = append(blobs, rawGit("cat-file", "blob", id))
		}
		if kind == "commit" {
			text := rawGit("cat-file", "commit", id)
			if id != b.Commit || strings.Count(text, "<review@ensemble.invalid> 1712312345 +0000\n") != 2 || strings.Contains(text, "Other author") || !strings.Contains(text, "author Ensemble <review@ensemble.invalid>") || strings.Contains(text, "Internal brief") {
				t.Fatal("unexpected commit")
			}
		}
	}
	if counts["commit"] != 1 || counts["tree"] != 4 || counts["blob"] != 3 || len(counts) != 3 {
		t.Fatal(counts)
	}
	for _, value := range blobs {
		if value != "same" && value != "copy changed" && value != "after" {
			t.Fatal("unexpected file content")
		}
	}
	// Apply only in an independent copy of the complete base repository.
	if err = os.WriteFile(dest, b.Data, 0600); err != nil {
		t.Fatal(err)
	}
	_, other, _ := repo(t)
	other("fetch", "--quiet", dir, sub.Base)
	other("update-ref", "refs/heads/base", sub.Base)
	other("bundle", "verify", dest)
	other("fetch", "--quiet", dest, b.Ref)
	if other("rev-parse", "FETCH_HEAD") != b.Commit || other("rev-parse", "FETCH_HEAD^") != sub.Base ||
		other("show", "FETCH_HEAD:src/second.js") != "after" || other("show", "FETCH_HEAD:-feature/key") != "private unrelated content" {
		t.Fatal("incorrect handoff")
	}
	other("update-ref", b.Ref, b.Commit)
	other("fsck", "--strict")
	reject := func(name string, s project.Snapshot, changes []project.Edit) {
		if bad, err := makeBundle(name, s, changes); err == nil || len(bad.Data) != 0 {
			t.Fatal("invalid review released")
		}
	}
	reject(filepath.Join(dir, "inside.bundle"), sub, edits)
	bridge := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(filepath.Join(dir, ".git", "refs", "heads"), bridge); err != nil {
		t.Fatal(err)
	}
	reject(filepath.Join(bridge, "wrong"), sub, edits)
	reject(dest, sub, []project.Edit{{Path: "other", Before: "old", After: "new"}})
	changed := sub
	changed.Base = git("rev-parse", "HEAD")
	reject(dest, changed, edits)
	changed.Base = "HEAD"
	reject(dest, changed, edits)
	sub.Files["guide"] = "different read-only file"
	reject(dest, sub, edits)
	if original != before() {
		t.Fatal("touched source repository on error")
	}
}
