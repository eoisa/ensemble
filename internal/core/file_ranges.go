package core

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/eoisa/isa-harness/internal/project"
)

// FileRange identifies a prefix of one typed file read, in original
// unescaped UTF-8 bytes. The parent exposure supplies the path and offset.
// Numbering, continuation labels and synthetic final newlines never count.
type FileRange struct {
	Turn   int    `json:"turn"`
	Bytes  int    `json:"bytes"`
	Digest string `json:"digest"`
}

func (r ModelRequest) validFiles(j Job, in Exposure) (int, bool) {
	if len(r.Files) > len(in.Reads) || len(r.Files) > MaxTurn {
		return 0, false
	}
	seen := map[int]bool{}
	total := 0
	for _, f := range r.Files {
		if !j.Task.Grant.Read || f.Turn < 1 || f.Turn > j.Task.Turn || seen[f.Turn] || f.Bytes < 1 {
			return 0, false
		}
		seen[f.Turn] = true
		k := slices.IndexFunc(in.Reads, func(v ReadReceipt) bool { return v.Turn == f.Turn })
		if k < 0 {
			return 0, false
		}
		page := in.Reads[k]
		src, ok := j.Snapshot.Files[page.Path]
		if !ok || page.Kind != "read" || j.Task.Grant.Target != "" && page.Path != j.Task.Grant.Target ||
			page.Offset < 0 || page.Offset > len(src) || page.Size != len(src) || page.Bytes > len(src)-page.Offset || f.Bytes > page.Bytes {
			return 0, false
		}
		raw := src[page.Offset : page.Offset+page.Bytes]
		if Digest([]byte(raw)) != page.Digest || !utf8.ValidString(raw[:f.Bytes]) || f.Digest != Digest([]byte(raw[:f.Bytes])) {
			return 0, false
		}
		total += f.Bytes
	}
	return total, true
}

// Only the server can advance a builder's coverage. Call after a
// successful, settled provider response under the live task lease.
// Deployment-bound workers require the trusted dispatch receipt. The
// standalone control drills can also exercise synthetic unsealed jobs.
func (t *Tx) recordFileRanges(m Mission, x *Task) bool {
	if !x.Grant.Edit || (m.Mode != Connected && m.LocalModel == "") {
		return false
	}
	var req ModelRequest
	found := t.get("model_requests", x.Attempt, &req)
	if found {
		for _, f := range req.Files {
			for k := range x.Reads {
				page := &x.Reads[k]
				if page.Kind != "read" || page.Turn != f.Turn || page.Bytes < f.Bytes {
					continue
				}
				if page.Generation != m.Generation {
					page.Submitted = 0
				}
				page.Generation = m.Generation
				page.Submitted = max(page.Submitted, f.Bytes)
			}
		}
	}
	return found || t.binding != ""
}

// An exact before-string may straddle pages. Require gapless coverage
// by this builder in this generation. Never substitute another task's
// receipt, a matching snippet in a post, or a request for an empty page.
func checkEditRanges(m Mission, x Task, snapshot project.Snapshot, edits []project.Edit) error {
	for _, e := range edits {
		text, ok := snapshot.Files[e.Path]
		if !ok || e.Before == "" {
			return ErrInvalid
		}
		from := strings.Index(text, e.Before)
		if from < 0 {
			return invalid("select the exact original bytes in a permitted file")
		}
		end := from + len(e.Before)
		for from < end {
			before := from
			for _, page := range x.Reads {
				if page.Kind != "read" || page.Path != e.Path || page.Generation != m.Generation || page.Offset < 0 || page.Offset > from ||
					page.Submitted <= 0 || page.Submitted > page.Bytes || page.Submitted > len(text)-page.Offset {
					continue
				}
				from = max(from, page.Offset+page.Submitted)
			}
			if before == from {
				if m.Mode == Connected {
					return invalid(fmt.Sprintf("the edit extends beyond the source in your model inputs. Read %s from byte %d before editing", e.Path, from))
				}
				return invalid("the complete original statement must fit in the source shown in your model input")
			}
		}
	}
	return nil
}
