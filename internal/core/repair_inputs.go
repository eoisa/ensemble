package core

import (
	"slices"
	"strings"

	"github.com/eoisa/isa-harness/internal/project"
)

// RepairInput describes one concrete statement in the device adapter's
// repair menu. The list preserves presentation order. The digest covers
// the unescaped UTF-8 string before any indentation or quote adjustment.
// A menu entry is neither a submitted patch nor a verdict.
type RepairInput struct {
	Path   string `json:"path"`
	Line   int    `json:"line"`
	Bytes  int    `json:"bytes"`
	Digest string `json:"digest"`
}

func (r ModelRequest) validRepairs(j Job, in Exposure) (int, bool) {
	if len(r.Repairs) == 0 {
		return 0, true
	}
	m := j.Mission
	c, ok := m.BuilderCheck(j.Task)
	if !ok || len(r.Repairs) > 8 || m.Mode != Local || m.LocalModel != DeviceModel || m.Publish || m.Deliverable != "change" || !j.Task.Grant.Read || j.Checks != nil {
		return 0, false
	}
	code := j.Snapshot.Files[c.Path]
	if len(code) > 3200 || code == "" {
		return 0, false
	}
	// The receipt for this very request must include the complete
	// numbered line. Earlier reads do not suffice.
	limit := 0
	for _, f := range r.Files {
		i := slices.IndexFunc(in.Reads, func(v ReadReceipt) bool {
			return v.Kind == "read" && v.Turn == f.Turn && v.Offset == 0 && v.Path == c.Path
		})
		if i >= 0 {
			limit = max(limit, f.Bytes)
		}
	}
	lines := strings.SplitAfter(code, "\n")
	seen := map[RepairInput]bool{}
	total := 0
	for _, item := range r.Repairs {
		if item.Path != c.Path || item.Line < 1 || item.Line > len(lines) || !bodyDigest.MatchString(item.Digest) ||
			item.Bytes < 1 || item.Bytes > 720 || seen[item] {
			return 0, false
		}
		src := lines[item.Line-1]
		if !project.LocalStatement(src) || strings.Count(code, src) != 1 || strings.Index(code, src)+len(src) > limit {
			return 0, false
		}
		seen[item] = true
		total += item.Bytes
	}
	return total, total <= 720
}
