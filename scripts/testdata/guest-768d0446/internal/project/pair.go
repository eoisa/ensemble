package project

import (
	"strings"
)

// Pair reconstructs one file from two independently permitted replacements
// against the SAME original. It never interprets one change on top of the
// other. The resulting single edit is an internal storage format, never a
// builder grant. Single edits and all other suites keep their usual limits.
func (c CheckInfo) Pair(s Snapshot, a, b Edit) (Edit, bool) {
	original := s.Files[c.Path]
	if !c.PairStatements || len(original) > 3200 || a.Before == b.Before || a.After == b.After {
		return Edit{}, false
	}
	for _, part := range []Edit{a, b} {
		if part.After == "" || !c.Allows(s, []Edit{part}) || strings.Count(original, part.Before) != 1 ||
			strings.Contains(original, part.After) || !SafeText(part.After, 512) ||
			indent(part.Before) != indent(part.After) || ending(part.Before) != ending(part.After) {
			return Edit{}, false
		}
	}
	i, j := strings.Index(original, a.Before), strings.Index(original, b.Before)
	if i > j {
		a, b = b, a
		i, j = j, i
	}
	if i < 0 || i+len(a.Before) > j {
		return Edit{}, false
	}
	updated := original[:i] + a.After + original[i+len(a.Before):j] + b.After + original[j+len(b.Before):]
	if !SafeText(updated, 4096) {
		return Edit{}, false
	}
	return Edit{Path: c.Path, Before: original, After: updated}, true
}

func indent(line string) string { return line[:len(line)-len(strings.TrimLeft(line, " \t"))] }
func ending(line string) string { return line[len(strings.TrimRight(line, "\r\n")):] }

// A checker receives only the combined edit. Recover both statements from
// the two files and require exact reconstruction before executing a byte.
func (c CheckInfo) permitsPair(s Snapshot, edit Edit) bool {
	if !c.PairStatements || edit.Path != c.Path || edit.Before != s.Files[c.Path] || len(edit.Before) > 3200 || len(edit.After) > 4096 {
		return false
	}
	before, after := strings.SplitAfter(edit.Before, "\n"), strings.SplitAfter(edit.After, "\n")
	if len(before) != len(after) {
		return false
	}
	var parts []Edit
	for i, old := range before {
		if old == after[i] {
			continue
		}
		if len(parts) == 2 {
			return false
		}
		parts = append(parts, Edit{Path: c.Path, Before: old, After: after[i]})
	}
	if len(parts) != 2 {
		return false
	}
	candidate, ok := c.Pair(s, parts[0], parts[1])
	return ok && candidate == edit
}
