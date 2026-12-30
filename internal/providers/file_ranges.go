package providers

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/eoisa/isa-harness/internal/core"
)

// A model-authored note that resembles a file is still only a note.
// Local execution retains a typed receipt and the file text separately.
func observedFile(t core.Task, line string) (string, string, bool) {
	line, ok := strings.CutPrefix(line, "File ")
	if !ok {
		return "", "", false
	}
	path, body, ok := strings.Cut(line, "\n")
	if !ok {
		return "", "", false
	}
	for _, r := range t.Reads {
		if r.Kind == "read" && r.Path == path && r.Offset == 0 && r.Bytes == len(body) && r.Size == r.Bytes && r.Digest == core.Digest([]byte(body)) {
			return path, body, true
		}
	}
	return "", "", false
}

func hasRead(t core.Task, path string) bool {
	for _, line := range t.History {
		if name, _, ok := observedFile(t, line); ok && name == path {
			return true
		}
	}
	return false
}

// Preserve the local model's line-numbered representation. Count only
// bytes from the original text, including real newlines. Never offer an
// incomplete line for editing just because its number fits.
func numberedFile(body string) (string, int, int) {
	const limit = 4200
	var b strings.Builder
	shown, complete := 0, 0
	for i, line := range strings.Split(body, "\n") {
		b.WriteString(strconv.Itoa(i + 1))
		b.WriteByte('|')
		start := b.Len()
		b.WriteString(line)
		b.WriteByte('\n')
		end := min(limit, b.Len())
		for end < b.Len() && end > start && !utf8.RuneStart(b.String()[end]) {
			end--
		}
		real := min(len(body)-shown, len(line)+1)
		n := max(0, min(real, end-start))
		shown += n
		if n == real {
			complete++
		}
		if b.Len() > limit {
			break
		}
	}
	return excerpt(b.String(), limit), shown, complete
}

func fileObservation(r core.ReadResult, value string) string {
	next := "end"
	if stop := r.Offset + len(value); stop < r.Size {
		next = fmt.Sprintf("next offset %d", stop)
	}
	return fmt.Sprintf("File %s · byte %d of %d · %s\n%s", r.Path, r.Offset, r.Size, next, value)
}

// Look only in the final structured input. A path in the file list,
// a forum post, a matching note without a real read, and a requested
// page omitted by the input limit all contribute zero source bytes.
func fileRanges(j core.Job, history []string, observations []json.RawMessage) []core.FileRange {
	out := []core.FileRange{}
	used := map[int]bool{}
	for k := len(j.Task.Reads) - 1; k >= 0; k-- {
		r := j.Task.Reads[k]
		if r.Kind != "read" || r.Bytes == 0 {
			continue
		}
		var sent string
		index := -1
		if j.Mission.Mode == core.Connected {
			for i, line := range history {
				if used[i] {
					continue
				}
				_, v, ok := strings.Cut(line, "\n")
				if ok && len(v) > len(sent) && strings.HasPrefix(r.Body, v) && fileObservation(r, v) == line {
					sent = v
					index = i
				}
			}
		} else if j.Mission.LocalModel == core.DeviceModel {
			body := j.Snapshot.Files[r.Path]
			if r.Offset != 0 || r.Bytes != len(body) || r.Digest != core.Digest([]byte(body)) {
				continue
			}
			numbered, n, _ := numberedFile(body)
			for i, item := range observations {
				if used[i] {
					continue
				}
				var record struct {
					File string `json:"file"`
					Text string `json:"numberedLines"`
				}
				if json.Unmarshal(item, &record) == nil && record.File == r.Path && record.Text == numbered {
					sent = body[:n]
					index = i
					break
				}
			}
		}
		if len(sent) != 0 {
			used[index] = true
			out = append(out, core.FileRange{Turn: r.Turn, Bytes: len(sent), Digest: core.Digest([]byte(sent))})
		}
	}
	return out
}
