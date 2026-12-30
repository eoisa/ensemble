package intake

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/project"
)

func repo(t *testing.T) (string, func(...string) string, func(string, string)) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "example checkout")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "LC_ALL=C"}
		data, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %s: %v %s", args[0], err, data)
		}
		return strings.TrimSpace(string(data))
	}
	git("init", "-q", "--template=", "--object-format=sha1")
	git("config", "user.name", "Test")
	git("config", "user.email", "test@example.invalid")
	put := func(path, text string) {
		t.Helper()
		dest := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dest, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir, git, put
}

func spec(paths ...string) []byte {
	data, _ := json.Marshal(Plan{Name: "Intake", Brief: "Internal brief marker", Paths: paths})
	return data
}

func TestPinnedLocalCommit(t *testing.T) {
	dir, git, put := repo(t)
	const path = "src/check.js"
	const original = "function sign(x) { return x < 0 }\r\n// Café"
	put(path, original)
	put("docs/other.txt", "UNLISTED_NEVER_EXPORT")
	put("empty", "")
	put("-leading", "one\ntwo\n")
	git("add", ".")
	git("commit", "-qm", "first")
	head := git("rev-parse", "HEAD")
	linked := filepath.Join(t.TempDir(), "linked")
	git("worktree", "add", "--detach", "-q", linked, head)
	put(path, "modified in a later commit")
	git("commit", "-qam", "second")
	current := git("rev-parse", "HEAD")
	git("replace", head, current)
	put(path, "modified in the index")
	git("add", path)
	put(path, "dirty worktree")
	put("untracked.txt", "uncommitted")
	put(".gitattributes", "*.js filter=forbidden\n")
	git("config", "filter.forbidden.smudge", "touch ran-filter; exit 1")
	git("config", "filter.forbidden.required", "true")
	git("config", "core.fsmonitor", "touch ran-monitor; exit 1")
	t.Setenv("GIT_DIR", filepath.Join(dir, "nonexistent"))
	t.Setenv("GIT_WORK_TREE", linked)
	t.Setenv("GIT_TRACE", filepath.Join(dir, "ran-trace"))
	t.Setenv("GIT_OBJECT_DIRECTORY", filepath.Join(dir, "nonexistent"))
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(dir, "nonexistent"))
	inputs := spec("empty", "-leading", path)
	for _, tc := range []struct{ dir, requested, commit, want string }{
		{dir, head, head, original}, {dir, "", current, "modified in a later commit"}, {linked, "", head, original},
	} {
		r, body, err := Prepare(t.Context(), tc.dir, tc.requested, inputs)
		if err != nil {
			t.Fatal(err)
		}
		var snap project.Submission
		if err = json.Unmarshal(body, &snap); err != nil {
			t.Fatal(err)
		}
		if r.Base != tc.commit || snap.Base != tc.commit || snap.Files[path] != tc.want || snap.Files["-leading"] != "one\ntwo\n" || r.Files[1].Path != "empty" || r.Files[1].Bytes != 0 ||
			len(r.Files) != 3 || len(snap.Files) != 3 || r.FilesDigest != snap.Hash() || r.Bytes != len(body) || r.SHA256 != digest(body) || r.Files[2].SHA256 != digest([]byte(tc.want)) ||
			bytes.Contains(body, []byte("UNLISTED_NEVER_EXPORT")) {
			t.Fatal("different selection", r)
		}
		encoded, _ := json.Marshal(r)
		for _, excluded := range []string{dir, linked, original, "Internal brief marker", "UNLISTED_NEVER_EXPORT", "dirty worktree"} {
			if bytes.Contains(encoded, []byte(excluded)) {
				t.Fatal("preview exposed private data")
			}
		}
		again, copy, err := Prepare(t.Context(), tc.dir, tc.commit, spec(path, "-leading", "empty"))
		if err != nil || r.SHA256 != again.SHA256 || !bytes.Equal(body, copy) {
			t.Fatal("not reproducible", err)
		}
	}
	for _, name := range []string{"ran-trace", "ran-filter", "ran-monitor"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatal("checkout activated external configuration", name)
		}
	}
}

func TestRejectInvalidSelection(t *testing.T) {
	dir, git, put := repo(t)
	put("src/a.txt", "plain")
	put("src/b.txt", "new\x00line")
	put("src/cred.txt", "Bearer "+strings.Repeat("x", 30))
	put("src/lfs", "version https://git-lfs.github.com/spec/v1\n")
	put("too-big", strings.Repeat("x", 128<<10+1))
	put("program", "executable")
	if err := os.Symlink("src/a.txt", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	git("add", ".")
	git("update-index", "--chmod=+x", "program")
	git("commit", "-qm", "synthetic")
	put("only-local", "never committed")
	for _, in := range [][]byte{spec(), spec("src"), spec("src/*"), spec("src/a.txt", "src/a.txt"), spec("src/a.txt", "SRC/a.txt"),
		spec("too-big"), spec("link"), spec("program"), spec("missing"), spec("only-local"), spec("src/b.txt"), spec("src/cred.txt"), spec("src/lfs"),
		spec("../outside"), spec(".git/config"), spec(".env"), spec("/absolute"), spec("src/a.txt", "src/missing"), spec("src/a.txt\n"),
		[]byte(`{"name":"n","paths":["src/a.txt"],"paths":["src/a.txt"]}`),
		[]byte(`{"name":"n","paths":["src/a.txt"],"files":{}}`),
	} {
		if _, b, err := Prepare(t.Context(), dir, "", in); err == nil || len(b) != 0 {
			t.Errorf("accepted %s", in)
		}
	}
	for _, id := range []string{"HEAD", "--help", "../outside", "deadbeef", strings.Repeat("0", 40), git("rev-parse", "HEAD^{tree}"), git("rev-parse", "HEAD:src/a.txt")} {
		if _, b, err := Prepare(t.Context(), dir, id, spec("src/a.txt")); err == nil || len(b) != 0 {
			t.Errorf("accepted wrong object %q", id)
		}
	}
	if _, _, err := Prepare(t.Context(), filepath.Join(dir, "src"), "", spec("src/a.txt")); err == nil {
		t.Fatal("non-root checkout accepted")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := Prepare(ctx, dir, "", spec("src/a.txt")); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestLargeSelection(t *testing.T) {
	dir, git, put := repo(t)
	paths := []string{}
	for i := range 501 {
		file := fmt.Sprintf("src/%03d.txt", i)
		put(file, strings.Repeat("k", 20))
		paths = append(paths, file)
	}
	git("add", ".")
	git("commit", "-qm", "many equal blobs")
	r, _, err := Prepare(t.Context(), dir, "", spec(paths[:500]...))
	if err != nil || len(r.Files) != 500 {
		t.Fatal(len(r.Files), err)
	}
	if _, _, err := Prepare(t.Context(), dir, "", spec(paths...)); err == nil {
		t.Fatal("accepted 501 files")
	}
	for _, p := range paths[:17] {
		put(p, strings.Repeat("j", 128<<10))
	}
	git("commit", "-qam", "larger than aggregate limit")
	if _, _, err := Prepare(t.Context(), dir, "", spec(paths[:17]...)); err == nil {
		t.Fatal("accepted oversized set")
	}
}

func TestGitFraming(t *testing.T) {
	id := strings.Repeat("b", 40)
	hdr := id + " blob 4\n"
	for _, input := range []string{"", hdr + "1234", hdr + "12345\n", id + " tree 4\n1234\n", hdr + "1234\nextra", strings.Repeat("c", 40) + " blob 4\n1234\n"} {
		if _, err := readBlobs([]byte(input), []entry{{"x", id, 4}}); err == nil {
			t.Fatal("accepted malformed batch")
		}
	}
	for _, input := range []string{"100644 blob " + id + " 4\tx", "100644 blob " + id + " 4\ty\x00", "160000 commit " + id + " -\tx\x00", "100644 blob " + id + " 4\tx\x00100644 blob " + id + " 4\tx\x00"} {
		if _, err := parseTree([]byte(input), []string{"x"}); err == nil {
			t.Fatal("accepted malformed or unauthorized tree")
		}
	}
}
