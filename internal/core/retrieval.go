package core

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/eoisa/ensemble/internal/project"
)

// ReadResult is local to the task. Its receipt is visible to oversight
// without copying source text or search terms to the audit stream.
type ReadReceipt struct {
	Turn     int      `json:"turn"`
	Kind     string   `json:"kind"`
	Path     string   `json:"path,omitempty"`
	Artifact string   `json:"artifact,omitempty"`
	Offset   int      `json:"offset"`
	Size     int      `json:"size"`
	Bytes    int      `json:"bytes"`
	Digest   string   `json:"digest"`
	Listed   []string `json:"listed,omitempty"`
}
type ReadResult struct {
	ReadReceipt
	// Prior settled model inputs for this task only. Omitted from the public read receipt.
	Submitted  int    `json:"submitted,omitempty"`
	Generation int    `json:"generation,omitempty"`
	Query      string `json:"query,omitempty"`
	Body       string `json:"body"`
	More       bool   `json:"more,omitempty"`
}

const readBytes = 8192

// retrieve only reads immutable supplied text and current authorized evidence.
// No file path or query is interpreted by a host filesystem, shell or regex.
func (t *Tx) retrieve(m Mission, x *Task, a Action) error {
	if m.Mode != Connected || m.Revision != x.Revision || m.ID != x.Mission || !x.Grant.Read || x.Role == "verifier" {
		return ErrDenied
	}
	if a.Offset < 0 || (a.Query != "" && a.Kind != "find") || (a.Path != "" && a.Kind != "read") || (a.Artifact != "" && a.Kind != "evidence") {
		return invalid("only use the documented read parameters")
	}
	if !m.validTarget(*x) {
		return ErrDenied
	}
	scoped := m.AssignFiles && x.Role == "builder"
	r := ReadResult{ReadReceipt: ReadReceipt{Kind: a.Kind, Turn: x.Turn, Offset: a.Offset}}
	var value string
	switch a.Kind {
	case "prerequisites":
		if x.Role == "reviewer" || m.Withheld >= m.Revision || !t.sourcesClear(m) {
			return ErrDenied
		}
		if len(x.Needs) == 0 {
			return invalid("no prerequisites on this assignment")
		}
		encoded, err := json.Marshal(x.Needs)
		if err != nil {
			return err
		}
		value = string(encoded)
	case "evidence", "catalog":
		if x.Role == "reviewer" || m.Withheld >= m.Revision || !t.sourcesClear(m) {
			return ErrDenied
		}
		var visible []string
		if scoped {
			// A paged lookup must not reintroduce a sibling's patch or
			// combined diff that was omitted from this assignment.
			var e Exposure
			if !t.get("exposures", x.Attempt, &e) || e.Attempt != x.Attempt || e.Task != x.ID ||
				e.Target != x.Grant.Target || e.Mission != m.ID || e.Revision != m.Revision {
				return ErrDenied
			}
			visible = e.Artifacts
		}
		if a.Kind == "evidence" {
			if scoped && !slices.Contains(visible, a.Artifact) {
				return ErrDenied
			}
			var source Artifact
			if !ValidID(a.Artifact) || !t.get("artifacts", a.Artifact, &source) || source.Mission != m.ID || source.Revision != m.Revision {
				return invalid("select evidence from this mission revision")
			}
			r.Artifact = source.ID
			value = source.Body
		} else {
			if a.Offset > 1_000_000 {
				return ErrInvalid
			}
			// A catalog position counts records, unlike text byte offsets.
			q := `SELECT data-'body'-'edits' FROM ensemble.artifacts
             WHERE mission=$1 AND (data->>'revision')::int=$2`
			args := []any{m.ID, m.Revision, a.Offset}
			if scoped {
				q += ` AND tenant=$4 AND space=$5 AND id=ANY($6::text[])`
				args = append(args, t.Tenant, t.Space, visible)
			}
			items := list[Artifact](t, q+` ORDER BY logged_at,id LIMIT 9 OFFSET $3`, args...)
			r.More = len(items) > 8
			var b strings.Builder
			for _, item := range items[:min(len(items), 8)] {
				r.Listed = append(r.Listed, item.ID)
				fmt.Fprintf(&b, "%s %s %.48s", item.ID, item.Kind, strings.Join(strings.Fields(item.Title), " "))
				if item.Kind == "verdict" {
					fmt.Fprintf(&b, " checks %s passed=%v", item.Verifies, item.Passed)
				}
				b.WriteByte('\n')
			}
			r.Body = b.String()
			r.Size = len(r.Listed)
		}
	case "read", "files", "find", "brief":
		snap, err := t.Snapshot(m.Snapshot)
		if err != nil {
			return err
		}
		if scoped {
			if a.Kind == "read" && a.Path != x.Grant.Target {
				return ErrDenied
			}
			file, ok := snap.Files[x.Grant.Target]
			if !ok {
				return ErrDenied
			}
			snap.Files = map[string]string{x.Grant.Target: file}
		}
		switch a.Kind {
		case "read":
			file, ok := snap.Files[a.Path]
			if !ok {
				return invalid("select a listed file")
			}
			value = file
			r.Path = a.Path
		case "brief":
			value = snap.Brief
		case "files":
			names := snap.Paths()
			for i, path := range names {
				if x.Grant.Edit && project.Modifiable(path) && (len(m.Editable) == 0 || slices.Contains(m.Editable, path)) {
					names[i] += " [editable]"
				}
			}
			value = strings.Join(names, "\n")
		case "find":
			if !validText(a.Query, 160) || strings.ContainsAny(a.Query, "\r\n") {
				return invalid("use a literal search term up to 160 bytes")
			}
			r.Query = a.Query
			var b strings.Builder
			for _, path := range snap.Paths() {
				if index := strings.Index(snap.Files[path], a.Query); index >= 0 {
					fmt.Fprintf(&b, "%s @ byte %d\n", path, index)
				}
			}
			value = b.String()
		}
	default:
		return ErrInvalid
	}
	if a.Kind != "catalog" {
		r.Size = len(value)
		if r.Offset > r.Size || r.Offset < r.Size && !utf8.RuneStart(value[r.Offset]) {
			return invalid("use the next byte offset from the previous observation")
		}
		end := min(r.Size, r.Offset+readBytes)
		for end < r.Size && !utf8.RuneStart(value[end]) {
			end--
		}
		r.Body = value[r.Offset:end]
		r.More = end < r.Size
	}
	r.Bytes = len(r.Body)
	r.Digest = Digest([]byte(r.Body))
	x.Reads = append(x.Reads, r)
	t.record(Event{Mission: m.ID, Actor: x.Attempt, Subject: x.ID, Kind: "input." + a.Kind, Detail: fmt.Sprintf("Offset %d · %d bytes", a.Offset, r.Bytes)})
	return t.failure
}
