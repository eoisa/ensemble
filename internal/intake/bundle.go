package intake

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/eoisa/ensemble/internal/project"
)

// A Bundle is a private incremental Git bundle. Data contains changed
// file contents and tree metadata, never suitable for a public receipt.
type Bundle struct {
	VerdictUnix int64  `json:"verdictUnix,omitempty"`
	Parent      string `json:"parent"`
	Commit      string `json:"commit"`
	Ref         string `json:"ref"`
	Data        []byte `json:"-"`
}

var errBundle = errors.New("could not construct and verify the review bundle from the local commit")
var reviewMission = regexp.MustCompile("^mission_[a-z2-7]{26,64}$")
var reviewDigest = regexp.MustCompile("^[0-9a-f]{64}$")

const treeLimit = 8 << 20
const packLimit = 16 << 20

// Keep the CLI output outside the checkout and common Git directory,
// including with linked checkouts and symlinked destination directories.
func outside(name string, roots ...string) bool {
	dir, err := filepath.Abs(filepath.Dir(name))
	if err != nil {
		return false
	}
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	for _, root := range roots {
		info, err := os.Stat(root)
		if err != nil {
			return false
		}
		for d := dir; ; d = filepath.Dir(d) {
			parent, err := os.Stat(d)
			if err != nil || os.SameFile(parent, info) {
				return false
			}
			if filepath.Dir(d) == d {
				break
			}
		}
	}
	return true
}

// PrepareBundle creates no references, index or objects in the selected
// checkout. It writes only to disposable private bare repositories. The
// caller must still check that the receipt is current before releasing it.
func PrepareBundle(ctx context.Context, dir, dest, mission string, revision int, review string, verdictUnix int64, base project.Snapshot, edits []project.Edit) (Bundle, error) {
	if !objectID.MatchString(base.Base) || !reviewMission.MatchString(mission) || revision < 1 || verdictUnix < 1 || verdictUnix > 253402300799 || !reviewDigest.MatchString(review) || base.Validate() != nil {
		return Bundle{}, errBundle
	}
	next, _, err := base.Apply(edits)
	if err != nil {
		return Bundle{}, errBundle
	}
	b := Bundle{VerdictUnix: verdictUnix, Parent: base.Base, Ref: fmt.Sprintf("refs/heads/ensemble-review/%s-r%d", mission, revision)}
	_, _, err = loadWith(ctx, dir, base.Base, base.Paths(), func(ctx context.Context, source reader, files map[string]string) error {
		if !maps.Equal(files, base.Files) {
			return errors.New("reviewed files differ from the selected Git commit")
		}
		if !outside(dest, source.root, filepath.Dir(source.objects)) {
			return errors.New("choose a private output directory outside the source checkout and Git directory")
		}
		build, err := source.scratch(ctx, "build.git")
		if err != nil {
			return errBundle
		}
		tree, objects, err := build.editTree(ctx, base.Base, next, edits)
		if err != nil {
			return errBundle
		}
		// Only bounded identifiers reach Git. No model or repository text
		// becomes a subject, author identity, command option or branch name.
		message := fmt.Sprintf("Review verified change for %s (revision %d)\n\nIsa-Review: %s\nIsa-Candidate: %s\n", mission, revision, review, next.Hash())
		// Repeated exports of one decision must have the same object ID.
		build.commitTime = verdictUnix
		b.Commit, err = build.oid(ctx, strings.NewReader(message), "-c", "user.name=Ensemble", "-c", "user.email=review@ensemble.invalid", "-c", "commit.gpgsign=false", "commit-tree", tree, "-p", b.Parent)
		if err != nil {
			return errBundle
		}
		b.Data, err = build.pack(ctx, b, append(objects, b.Commit))
		if err != nil {
			return errBundle
		}
		inspect, err := source.scratch(ctx, "inspect.git")
		if err != nil || inspect.checkBundle(ctx, b, next, edits) != nil {
			return errBundle
		}
		return nil
	})
	if err != nil {
		return Bundle{}, err
	}
	return b, nil
}

func (r reader) scratch(ctx context.Context, name string) (reader, error) {
	if strings.ContainsAny(r.objects, "\r\n") || !filepath.IsAbs(r.objects) {
		return reader{}, errBundle
	}
	db := filepath.Join(r.tmp, name)
	w := reader{binary: r.binary, tmp: r.tmp}
	if _, err := w.run(ctx, w.tmp, nil, 2048, "init", "--bare", "--quiet", "--template=", "--object-format=sha1", db); err != nil {
		return reader{}, err
	}
	w.gitDir = db
	w.objects = filepath.Join(db, "objects")
	// Alternates are for reads only. The writable object directory is
	// always private, even for an index-pack or an interrupted write.
	if err := os.WriteFile(filepath.Join(w.objects, "info", "alternates"), []byte(r.objects+"\n"), 0600); err != nil {
		return reader{}, err
	}
	return w, nil
}
func (r reader) oid(ctx context.Context, body io.Reader, args ...string) (string, error) {
	out, err := r.run(ctx, r.tmp, body, 64, args...)
	id := strings.TrimSuffix(string(out), "\n")
	if err != nil || !objectID.MatchString(id) {
		return "", errBundle
	}
	return id, nil
}

// Rebuild only the directories above edited files. Reuse sibling entries
// byte for byte without checking out, filtering or walking their contents.
func (r reader) editTree(ctx context.Context, base string, next project.Snapshot, edits []project.Edit) (string, []string, error) {
	dirs := map[string]bool{}
	changes := map[string]string{}
	var objects []string
	for _, edit := range edits {
		oid, err := r.oid(ctx, strings.NewReader(next.Files[edit.Path]), "hash-object", "--no-filters", "-w", "--stdin")
		if err != nil {
			return "", nil, err
		}
		changes[edit.Path] = oid
		objects = append(objects, oid)
		for dir := path.Dir(edit.Path); ; dir = path.Dir(dir) {
			dirs[dir] = true
			if dir == "." {
				break
			}
		}
	}
	// Descendants follow their own prefixes in lexical order. The root
	// always comes last, including for directory names beginning with '-'.
	delete(dirs, ".")
	ordered := slices.Sorted(maps.Keys(dirs))
	slices.Reverse(ordered)
	ordered = append(ordered, ".")
	remaining := treeLimit
	for _, dir := range ordered {
		rev := base
		if dir != "." {
			rev += ":" + dir
		}
		raw, err := r.run(ctx, r.tmp, nil, remaining, "ls-tree", "-z", rev)
		if err != nil {
			return "", nil, err
		}
		remaining -= len(raw)
		for data := raw; len(data) > 0; {
			row, rest, ok := bytes.Cut(data, []byte{0})
			if !ok {
				return "", nil, errBundle
			}
			data = rest
			head, name, ok := bytes.Cut(row, []byte{'\t'})
			if !ok || len(name) == 0 || string(name) == "." || string(name) == ".." || bytes.IndexByte(name, '/') >= 0 {
				return "", nil, errBundle
			}
			p := path.Join(dir, string(name))
			if id, ok := changes[p]; ok {
				prefix := "100644 blob "
				if dirs[p] {
					prefix = "040000 tree "
				}
				if len(head) != len(prefix)+40 || !bytes.HasPrefix(head, []byte(prefix)) {
					return "", nil, errBundle
				}
				copy(head[len(prefix):], id)
				delete(changes, p)
			}
		}
		// Only the selected object IDs changed in the NUL-delimited buffer.
		id, err := r.oid(ctx, bytes.NewReader(raw), "mktree", "-z")
		if err != nil {
			return "", nil, err
		}
		changes[dir] = id
		objects = append(objects, id)
	}
	if len(changes) != 1 || changes["."] == "" {
		return "", nil, errBundle
	}
	return changes["."], objects, nil
}

// Feed an explicit object list to pack-objects. No history walk, thin
// pack, reused delta base, tags, remote refs or original commit subject.
func (r reader) pack(ctx context.Context, b Bundle, objects []string) ([]byte, error) {
	slices.Sort(objects)
	objects = slices.Compact(objects)
	pack, err := r.run(ctx, r.tmp, strings.NewReader(strings.Join(objects, "\n")+"\n"), packLimit,
		"pack-objects", "--stdout", "--no-reuse-delta", "--no-reuse-object", "--window=0", "--threads=1")
	if err != nil || len(pack) < 32 || string(pack[:4]) != "PACK" || int(binary.BigEndian.Uint32(pack[8:12])) != len(objects) {
		return nil, errBundle
	}
	// Git bundle v2, one prerequisite commit and one review ref.
	header := fmt.Sprintf("# v2 git bundle\n-%s reviewed base\n%s %s\n\n", b.Parent, b.Commit, b.Ref)
	return append([]byte(header), pack...), nil
}

// Check the actual bundle in an independent object store that can see
// the original base, with no access to the build repository.
func (r reader) checkBundle(ctx context.Context, b Bundle, next project.Snapshot, edits []project.Edit) error {
	file := filepath.Join(r.tmp, "change.bundle")
	if err := os.WriteFile(file, b.Data, 0600); err != nil {
		return errBundle
	}
	if _, err := r.run(ctx, r.tmp, nil, 1024, "update-ref", "refs/heads/base", b.Parent); err != nil {
		return err
	}
	if _, err := r.run(ctx, r.tmp, nil, 4096, "bundle", "verify", file); err != nil {
		return err
	}
	refs, err := r.run(ctx, r.tmp, nil, 4096, "bundle", "unbundle", file)
	if err != nil || string(refs) != b.Commit+" "+b.Ref+"\n" {
		return errBundle
	}
	parents, err := r.run(ctx, r.tmp, nil, 128, "rev-list", "--parents", "--max-count=1", b.Commit)
	if err != nil || string(parents) != b.Commit+" "+b.Parent+"\n" {
		return errBundle
	}
	data, err := r.run(ctx, r.tmp, nil, 4096, "diff-tree", "--no-renames", "--no-commit-id", "-r", "--name-only", "-z", b.Parent, b.Commit, "--")
	var want []string
	for _, edit := range edits {
		want = append(want, edit.Path)
	}
	slices.Sort(want)
	if err != nil || string(data) != strings.Join(want, "\x00")+"\x00" {
		return errBundle
	}
	files, err := r.selected(ctx, b.Commit, next.Paths())
	if err != nil || !maps.Equal(files, next.Files) {
		return errBundle
	}
	return nil
}
