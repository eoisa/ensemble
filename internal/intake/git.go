// Package intake reads a human-selected subset of a local Git commit. It is
// used by the operator CLI only. Neither a server nor a worker invokes Git.
package intake

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/eoisa/ensemble/internal/project"
)

var objectID = regexp.MustCompile("^[0-9a-f]{40}$")
var errGit = errors.New("cannot read the requested commit from local Git objects")
var errSelection = errors.New("every listed path must be a regular, non-executable file in the commit and within the snapshot limits")

type limitOutput struct {
	b     bytes.Buffer
	limit int
}

func (o *limitOutput) Write(p []byte) (int, error) {
	if len(p) > o.limit-o.b.Len() {
		return 0, errors.New("Git output exceeded its bound")
	}
	return o.b.Write(p)
}

type reader struct {
	commitTime                   int64
	binary, tmp, gitDir, objects string
	root                         string
}

// Drop caller-provided Git overrides, credentials and tracing. No shell,
// pager, network protocols, replacement objects or repository filters.
func (r reader) run(ctx context.Context, dir string, stdin io.Reader, limit int, args ...string) ([]byte, error) {
	opts := []string{"--no-pager", "--no-replace-objects", "--literal-pathspecs", "-c", "core.fsmonitor=false", "-c", "protocol.allow=never", "-c", "core.hooksPath=" + os.DevNull}
	cmd := exec.CommandContext(ctx, r.binary, append(opts, args...)...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "LC_ALL=C", "TZ=UTC", "HOME=" + r.tmp, "XDG_CONFIG_HOME=" + r.tmp,
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0",
		"GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=", "GIT_PROTOCOL_FROM_USER=0", "GIT_CEILING_DIRECTORIES=" + filepath.Dir(dir)}
	if r.commitTime > 0 {
		date := strconv.FormatInt(r.commitTime, 10) + " +0000"
		cmd.Env = append(cmd.Env, "GIT_AUTHOR_DATE="+date, "GIT_COMMITTER_DATE="+date)
	}
	if r.gitDir != "" {
		cmd.Env = append(cmd.Env, "GIT_DIR="+r.gitDir, "GIT_OBJECT_DIRECTORY="+r.objects)
	}
	cmd.Dir = dir
	cmd.Stdin = stdin
	out := &limitOutput{limit: limit}
	cmd.Stdout = out
	cmd.WaitDelay = 2 * time.Second
	// Git's errors can include local paths or repository content.
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errGit
	}
	return out.b.Bytes(), nil
}

type entry struct {
	path, object string
	size         int
}

func parseTree(raw []byte, paths []string) ([]entry, error) {
	wanted := make(map[string]bool, len(paths))
	for _, path := range paths {
		wanted[path] = true
	}
	var entries []entry
	size := 0
	for len(raw) > 0 {
		i := bytes.IndexByte(raw, 0)
		if i < 0 {
			return nil, errSelection
		}
		header, name, ok := strings.Cut(string(raw[:i]), "\t")
		raw = raw[i+1:]
		fields := strings.Fields(header)
		if !ok || !wanted[name] || len(fields) != 4 || fields[0] != "100644" || fields[1] != "blob" || !objectID.MatchString(fields[2]) {
			return nil, errSelection
		}
		n, err := strconv.Atoi(fields[3])
		if err != nil || n < 0 || n > 128<<10 {
			return nil, errSelection
		}
		size += len(name) + n
		if size > 2<<20 {
			return nil, errSelection
		}
		entries = append(entries, entry{name, fields[2], n})
		delete(wanted, name)
	}
	if len(wanted) != 0 || len(entries) != len(paths) {
		return nil, errSelection
	}
	return entries, nil
}

// These IDs come from ls-tree. Batch input never contains a path, revision
// expression, line ending from an operator or command supplied by a model.
func readBlobs(raw []byte, entries []entry) (map[string]string, error) {
	files := make(map[string]string, len(entries))
	for _, e := range entries {
		header, rest, ok := bytes.Cut(raw, []byte{'\n'})
		if !ok || string(header) != fmt.Sprintf("%s blob %d", e.object, e.size) || len(rest) <= e.size || rest[e.size] != '\n' {
			return nil, errGit
		}
		body := string(rest[:e.size])
		if !project.SafeText(body, 128<<10) {
			return nil, errors.New("a selected file contains disallowed data")
		}
		if strings.HasPrefix(body, "version https://git-lfs.github.com/spec/") {
			return nil, errors.New("a selected file is a Git LFS pointer")
		}
		files[e.path] = body
		raw = rest[e.size+1:]
	}
	if len(raw) != 0 {
		return nil, errGit
	}
	return files, nil
}

// after runs while the private read repository exists. The original object
// directory is for reads only. All writes require a separate scratch reader.
func loadWith(ctx context.Context, dir, commit string, paths []string, after func(context.Context, reader, map[string]string) error) (string, map[string]string, error) {
	return loadCommit(ctx, dir, commit, func(ctx context.Context, r reader, base string) (map[string]string, error) {
		files, err := r.selected(ctx, base, paths)
		if err == nil && after != nil {
			err = after(ctx, r, files)
		}
		return files, err
	})
}

// Operate on committed objects in the same disposable reader for both
// pinned paths and a locally authorized directory search.
func loadCommit(ctx context.Context, dir, commit string, read func(context.Context, reader, string) (map[string]string, error)) (string, map[string]string, error) {
	if commit != "" && !objectID.MatchString(commit) {
		return "", nil, errors.New("use a full lowercase 40-character commit ID")
	}
	root, err := filepath.Abs(dir)
	if err == nil {
		root, err = filepath.EvalSymlinks(root)
	}
	if err != nil || strings.ContainsAny(root, "\r\n") {
		return "", nil, errors.New("select a local checkout root")
	}
	binary, err := exec.LookPath("git")
	if err != nil || !filepath.IsAbs(binary) {
		return "", nil, errors.New("install Git on an absolute PATH")
	}
	tmp, err := os.MkdirTemp("", "ensemble-source-")
	if err != nil {
		return "", nil, errors.New("could not create private scratch directory")
	}
	defer os.RemoveAll(tmp)
	r := reader{binary: binary, tmp: tmp, root: root}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	// Discovery uses only local worktree metadata. In particular, do not
	// resolve a revision as a commit in a possibly partial source clone.
	header, err := r.run(ctx, root, nil, 32768, "rev-parse", "--path-format=absolute", "--show-toplevel", "--git-common-dir", "--show-object-format")
	if err != nil {
		return "", nil, err
	}
	lines := strings.Split(strings.TrimSuffix(string(header), "\n"), "\n")
	if len(lines) != 3 || lines[0] != root || !filepath.IsAbs(lines[1]) || lines[2] != "sha1" {
		return "", nil, errors.New("use the root of a local SHA-1 Git checkout")
	}
	if commit == "" {
		h, err := r.run(ctx, root, nil, 128, "rev-parse", "--verify", "--end-of-options", "HEAD")
		if err != nil {
			return "", nil, err
		}
		commit = strings.TrimSuffix(string(h), "\n")
		if !objectID.MatchString(commit) {
			return "", nil, errGit
		}
	}
	// No remotes, hooks, worktree, grafts, replace refs, user configuration
	// or aliases are present in this disposable repository. Object access
	// uses the local database directly, including in a linked worktree.
	db := filepath.Join(tmp, "read.git")
	if _, err := r.run(ctx, tmp, nil, 2048, "init", "--quiet", "--bare", "--template=", "--object-format=sha1", db); err != nil {
		return "", nil, err
	}
	r.gitDir = db
	r.objects = filepath.Join(lines[1], "objects")
	kind, err := r.run(ctx, tmp, nil, 64, "cat-file", "-t", commit)
	if err != nil {
		return "", nil, err
	}
	if string(kind) != "commit\n" {
		return "", nil, errors.New("the selected Git object is not a commit")
	}
	files, err := read(ctx, r, commit)
	if err != nil {
		return "", nil, err
	}
	return commit, files, nil
}

func (r reader) selected(ctx context.Context, commit string, paths []string) (map[string]string, error) {
	if len(paths) == 0 {
		return nil, errSelection
	}
	tmp := r.tmp
	raw, err := r.run(ctx, tmp, nil, 192<<10, append([]string{"ls-tree", "-l", "-z", "--full-tree", commit, "--"}, paths...)...)
	if err != nil {
		return nil, err
	}
	entries, err := parseTree(raw, paths)
	if err != nil {
		return nil, err
	}
	var input strings.Builder
	for _, e := range entries {
		input.WriteString(e.object)
		input.WriteByte('\n')
	}
	raw, err = r.run(ctx, tmp, strings.NewReader(input.String()), (2<<20)+64*len(entries), "cat-file", "--batch")
	if err != nil {
		return nil, err
	}
	return readBlobs(raw, entries)
}
