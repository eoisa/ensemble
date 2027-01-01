package intake

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/strictjson"
)

type Plan struct {
	Name         string                  `json:"name"`
	Brief        string                  `json:"brief"`
	Paths        []string                `json:"paths"`
	Measurements []project.Measurement   `json:"measurements,omitempty"`
	Checks       *project.FunctionChecks `json:"checks,omitempty"`
}

type File struct {
	Path   string `json:"path"`
	Bytes  int    `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// Receipts include paths and digests. A portfolio receipt also includes
// aggregate counts. Source text, the input brief, raw rows, test arguments
// and local checkout locations stay out of stdout.
type Receipt struct {
	ObjectInput    bool       `json:"objectInput,omitempty"`
	PairStatements bool       `json:"pairStatements,omitempty"`
	Selection      *Selection `json:"selection,omitempty"`
	Base           string     `json:"base"`
	Files          []File     `json:"files"`
	FilesDigest    string     `json:"filesDigest"`
	Measurements   int        `json:"measurements"`
	Checks         int        `json:"checks"`
	Bytes          int        `json:"bytes"`
	SHA256         string     `json:"sha256"`
	Action         string     `json:"action"`
}

func digest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func Prepare(ctx context.Context, dir, commit string, raw []byte) (Receipt, []byte, error) {
	return prepare(ctx, dir, commit, raw, "")
}

// PrepareReview validates the destination before a caller sends any
// source. PrepareBundle and the exclusive file creation check it again.
func PrepareReview(ctx context.Context, dir, commit string, raw []byte, dest string) (Receipt, []byte, error) {
	if err := checkDestination(dest); err != nil {
		return Receipt{}, nil, err
	}
	return prepare(ctx, dir, commit, raw, dest)
}

func checkDestination(dest string) error {
	if dest == "" || dest == "-" {
		return errors.New("choose a new review bundle file")
	}
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		return errors.New("choose an unused review bundle file")
	}
	return nil
}

func prepare(ctx context.Context, dir, commit string, raw []byte, dest string) (Receipt, []byte, error) {
	var p Plan
	if err := strictjson.Decode(bytes.NewReader(raw), &p, 4<<20); err != nil {
		return Receipt{}, nil, errors.New("invalid or ambiguous source plan JSON")
	}
	if len(p.Paths) == 0 || len(p.Paths) > 500 || !project.SafeText(p.Name, 100) || strings.TrimSpace(p.Name) == "" || !project.SafeText(p.Brief, 64<<10) {
		return Receipt{}, nil, errors.New("check plan metadata and choose 1 to 500 exact paths")
	}
	seen := map[string]bool{}
	for _, name := range p.Paths {
		key := strings.ToLower(name)
		if !project.Path(name) || seen[key] {
			return Receipt{}, nil, errors.New("plan contains a repeated, ambiguous or disallowed path")
		}
		seen[key] = true
	}
	base, files, err := loadChecked(ctx, dir, commit, p.Paths, dest)
	if err != nil {
		return Receipt{}, nil, err
	}
	sub := project.Submission{Snapshot: project.Snapshot{Name: p.Name, Brief: p.Brief, Base: base, Files: files}, Measurements: p.Measurements, Checks: p.Checks}
	return encode(sub)
}

func loadChecked(ctx context.Context, dir, commit string, paths []string, dest string) (string, map[string]string, error) {
	return loadWith(ctx, dir, commit, paths, func(_ context.Context, r reader, _ map[string]string) error {
		if dest != "" && !outside(dest, r.root, filepath.Dir(r.objects)) {
			return errors.New("choose a private output directory outside the source checkout and Git directory")
		}
		return nil
	})
}

func encode(sub project.Submission) (Receipt, []byte, error) {
	if _, err := sub.Prepare(); err != nil {
		return Receipt{}, nil, err
	}
	data, err := json.Marshal(sub)
	if err != nil || len(data) >= 4<<20 {
		return Receipt{}, nil, errors.New("the encoded snapshot must fit in a 4 MiB import")
	}
	data = append(data, '\n')
	r := Receipt{Base: sub.Base, FilesDigest: sub.Hash(), Measurements: len(sub.Measurements), Bytes: len(data), SHA256: digest(data), Action: "preview"}
	for _, name := range sub.Paths() {
		r.Files = append(r.Files, File{Path: name, Bytes: len(sub.Files[name]), SHA256: digest([]byte(sub.Files[name]))})
	}
	if sub.Checks != nil {
		r.Checks = len(sub.Checks.Cases)
		r.ObjectInput = sub.Checks.ObjectFields != nil
		r.PairStatements = sub.Checks.PairStatements
	}
	return r, data, nil
}
