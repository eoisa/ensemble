package execution

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
)

// The local file exercise can read any validated snapshot. Keep each
// sub-team small enough that even maximal paths fit a single report.
const inventoryWidth = 25

func inventory(j core.Job) core.Outcome {
	paths := j.Snapshot.Paths()
	if len(paths) == 0 {
		return step("block", "The snapshot has no files.")
	}
	fail := func() core.Outcome { return step("block", "Inventory coverage changed. Check the original snapshot.") }
	if j.Task.Role == "analyst" {
		path := j.Task.Goal
		body, ok := j.Snapshot.Files[path]
		if !ok {
			return fail()
		}
		return step("report", describeFile(path, body))
	}
	chunks := slices.Collect(slices.Chunk(paths, inventoryWidth))
	if j.Task.Role == "coordinator" {
		n := slices.IndexFunc(chunks, func(p []string) bool { return j.Task.Goal == inventoryGoal(p) })
		if n < 0 {
			return fail()
		}
		paths = chunks[n]
	} else if j.Task.Role != "lead" {
		return fail()
	}
	grouped := j.Task.Role == "lead" && len(chunks) > 1
	if len(j.Children) == 0 {
		var team []core.Assignment
		if grouped {
			for i, chunk := range chunks {
				team = append(team, core.Assignment{Name: fmt.Sprintf("Files %d–%d", i*inventoryWidth+1, i*inventoryWidth+len(chunk)), Role: "coordinator", Goal: inventoryGoal(chunk)})
			}
		} else {
			for i, path := range paths {
				name := path
				if len(name) > 80 {
					name = "…" + name[len(name)-80:]
				}
				team = append(team, core.Assignment{Name: fmt.Sprintf("%02d · %s", i+1, name), Role: "analyst", Goal: path})
			}
		}
		return fork("I’ll count files, lines and bytes, then check every file digest against the supplied snapshot.", team...)
	}
	// An accepted child alone is insufficient. Verify exact coverage and
	// compare each returned digest with a fresh read of the pinned input.
	expected := make(map[string]string)
	if grouped {
		for _, p := range chunks {
			expected[inventoryGoal(p)] = groupReport(j.Snapshot, p)
		}
	} else {
		for _, p := range paths {
			expected[p] = describeFile(p, j.Snapshot.Files[p])
		}
	}
	for _, c := range j.Children {
		value, ok := expected[c.Goal]
		if !ok || c.State != "accepted" || c.Output != value {
			return fail()
		}
		delete(expected, c.Goal)
	}
	if len(expected) != 0 {
		return fail()
	}
	summary := groupReport(j.Snapshot, paths)
	if j.Task.Role == "coordinator" {
		return step("report", summary)
	}
	if grouped {
		summary = totals(j.Snapshot, paths) + fmt.Sprintf("\nChecked %d groups. Full paths and per-file digests are recorded in Evidence.", len(chunks))
	}
	return step("deliver", fmt.Sprintf("%s\nSnapshot SHA-256 · %s", summary, j.Snapshot.Hash()))
}

func inventoryGoal(p []string) string {
	return "Verify the file range from " + p[0] + " through " + p[len(p)-1] + "."
}
func lines(body string) int {
	n := strings.Count(body, "\n")
	if body != "" && !strings.HasSuffix(body, "\n") {
		n++
	}
	return n
}
func describeFile(path, body string) string {
	return fmt.Sprintf("%s\n%d bytes · %d lines\nSHA-256 · %x", path, len(body), lines(body), sha256.Sum256([]byte(body)))
}
func totals(s project.Snapshot, paths []string) string {
	size, count := 0, 0
	for _, p := range paths {
		size += len(s.Files[p])
		count += lines(s.Files[p])
	}
	return fmt.Sprintf("%d files · %d bytes · %d lines", len(paths), size, count)
}
func groupReport(s project.Snapshot, paths []string) string {
	return totals(s, paths) + "\n" + strings.Join(paths, "\n")
}
