// Package project validates immutable source snapshots. No caller-supplied path
// is opened by the server. Inputs are supplied as a bounded map of UTF-8 files.
package project

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/pmezard/go-difflib/difflib"
)

type Snapshot struct {
	ID    string            `json:"id"`
	Name  string            `json:"name"`
	Base  string            `json:"base"`
	Files map[string]string `json:"files"`
	Brief string            `json:"brief"`
}
type Edit struct {
	Path   string `json:"path"`
	Before string `json:"before"`
	After  string `json:"after"`
}

var secretPatterns = regexp.MustCompile("(?i)(-----BEGIN [A-Z ]*PRIVATE KEY-----|github_pat_[A-Za-z0-9_]{20,}|gh[pours]_[A-Za-z0-9]{20,}|sk-[A-Za-z0-9_-]{20,}|AKIA[A-Z0-9]{16}|Bearer [a-zA-Z0-9._-]{24,})")
var forbidden = regexp.MustCompile("(?i)(^|/)([.]git[^/]*|[.]env[^/]*|[.]ssh|[.]aws|[.]npmrc|[.]netrc|node_modules|credentials[^/]*|secrets?([.][^/]*)?|id_(rsa|ed25519|ecdsa|dsa)([.][^/]*)?|[^/]*[.](pem|key|p12|pfx|crt))(/|$)")
var writable = regexp.MustCompile("(?i)(^|/)(deploy(ment)?s?|scripts|__tests__|e2e|fixtures|migrations|test(s|data)?|dockerfile[^/]*|makefile|[^/]*[._-](spec|test)[.][^/]*|[^/]*[.]lock|package(-lock)?[.]json|go[.](mod|sum)|[.][^/]*)($|/)")
var safePath = regexp.MustCompile("^[A-Za-z0-9._@/+=-]+$")

func Path(p string) bool {
	return SafeText(p, 200) && fs.ValidPath(p) && p != "." && safePath.MatchString(p) && !forbidden.MatchString(p)
}
func Modifiable(p string) bool { return Path(p) && !writable.MatchString(p) }
func SafeText(s string, n int) bool {
	return len(s) <= n && utf8.ValidString(s) && !strings.ContainsRune(s, 0) && !secretPatterns.MatchString(s)
}

// PathPolicy tags immutable records checked by this path policy. Bump it
// when a new release must recheck paths approved by older deployments.
const PathPolicy = 1

func (s Snapshot) AllowedPaths() bool {
	for name := range s.Files {
		if !Path(name) {
			return false
		}
	}
	return true
}

func (s Snapshot) Validate() error {
	if !SafeText(s.Name, 100) || strings.TrimSpace(s.Name) == "" || !SafeText(s.Brief, 64<<10) || !SafeText(s.Base, 80) || len(s.Files) == 0 || len(s.Files) > 500 {
		return errors.New("invalid snapshot metadata or file count")
	}
	total := 0
	for p, body := range s.Files {
		if !Path(p) || !SafeText(body, 128<<10) {
			return errors.New("snapshot contains a disallowed path, secret, binary or oversized file")
		}
		total += len(body) + len(p)
	}
	if total > 2<<20 {
		return errors.New("source files exceed 2 MiB")
	}
	return nil
}
func (s Snapshot) Paths() []string {
	paths := make([]string, 0, len(s.Files))
	for p := range s.Files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	return paths
}
func (s Snapshot) Hash() string {
	b, _ := json.Marshal(s.Files)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
func (s Snapshot) Apply(edits []Edit) (Snapshot, string, error) {
	if len(edits) == 0 || len(edits) > 12 {
		return s, "", errors.New("expected 1 to 12 changes")
	}
	next := s
	next.Files = make(map[string]string, len(s.Files))
	for p, v := range s.Files {
		next.Files[p] = v
	}
	var diff strings.Builder
	seen := map[string]bool{}
	for _, edit := range edits {
		p := edit.Path
		old, ok := s.Files[p]
		if !ok || seen[p] || !Modifiable(p) || edit.Before == "" || strings.Count(old, edit.Before) != 1 || edit.Before == edit.After || !SafeText(edit.After, 32<<10) {
			return s, "", fmt.Errorf("each change must match a unique passage in one permitted original file")
		}
		seen[p] = true
		updated := strings.Replace(old, edit.Before, edit.After, 1)
		if !SafeText(updated, 128<<10) {
			return s, "", errors.New("resulting file is invalid")
		}
		next.Files[p] = updated
		text, err := difflib.GetUnifiedDiffString(difflib.UnifiedDiff{A: patchLines(old), B: patchLines(updated), FromFile: "a/" + p, ToFile: "b/" + p, Context: 3})
		if err != nil {
			return s, "", err
		}
		diff.WriteString(text)
	}
	if diff.Len() > 128<<10 {
		return s, "", errors.New("patch exceeds 128 KiB")
	}
	return next, diff.String(), next.Validate()
}

// Keep real line terminators, with the unified-diff marker for a partial
// final line. difflib.SplitLines adds a phantom line to LF-terminated files.
func patchLines(s string) []string {
	if s == "" {
		return nil
	}
	lines := strings.SplitAfter(s, "\n")
	last := len(lines) - 1
	if lines[last] == "" {
		return lines[:last]
	}
	lines[last] += "\n\\ No newline at end of file\n"
	return lines
}

// ReviewHash binds a locally reviewed function submission to its record
// after import. Only the server-assigned ID changes. The suite digest
// includes helper declarations, exact arguments and expected answers.
// Aggregate records bind the original CSV bytes without retaining them.
// The v1 digest tag must stay stable for existing review receipts.
func ReviewHash(s Snapshot, checks CheckInfo, values []Baseline) string {
	s.ID = ""
	b, _ := json.Marshal(struct {
		Version   string     `json:"version"`
		Snapshot  Snapshot   `json:"snapshot"`
		Checks    CheckInfo  `json:"checks"`
		Baselines []Baseline `json:"baselines,omitempty"`
	}{"isa-review-v1", s, checks, values})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
