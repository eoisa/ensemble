package providers

import (
	"regexp"
	"slices"
	"strings"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
)

// A narrow repair tool for a boolean guard or numeric boundary. It receives only the
// approved source and public patch verdicts. Do not modify a string literal,
// a compound guard or a different line in response to a failed proposal.
var boundary = regexp.MustCompile(`^([ \t]*if[ \t]*\([ \t]*[a-zA-Z_$][a-zA-Z_0-9$]*[ \t]*)(<=|>=|<|>)([ \t]*(?:[a-zA-Z_$][a-zA-Z_0-9$]*|-?[0-9]+)[ \t]*\)[ \t]+return[ \t]+[^;]+;[ \t]*)$`)

var booleanGuard = regexp.MustCompile(`^([ \t]*if[ \t]*\([ \t]*)(!?)([a-zA-Z_$][a-zA-Z_0-9$]*[ \t]*\)[ \t]+return[ \t]+[^;]+;[ \t]*)$`)

func alternateGuard(s string) string {
	if p := boundary.FindStringSubmatch(s); len(p) > 0 {
		op := map[string]string{"<": "<=", "<=": "<", ">": ">=", ">=": ">"}[p[2]]
		return p[1] + op + p[3]
	}
	if p := booleanGuard.FindStringSubmatch(s); len(p) > 0 {
		op := "!"
		if p[2] == "!" {
			op = ""
		}
		return p[1] + op + p[3]
	}
	return ""
}
func boundaryRepair(j core.Job, lines []string, allowed []int) (int, string) {
	if j.Mission.Checks == nil || j.Task.Role != "builder" || !j.Task.Grant.Edit || j.Checks != nil {
		return 0, ""
	}
	path := j.Mission.Checks.Path
	if !hasRead(j.Task, path) {
		return 0, ""
	}
	failed := map[string]bool{}
	tested := map[project.Edit]bool{}
	for _, a := range j.Artifacts {
		if a.Kind == "verdict" && !a.Passed && a.Verifies != "" {
			failed[a.Verifies] = true
		}
		if a.Kind == "patch" && len(a.Edits) == 1 {
			tested[a.Edits[0]] = true
		}
	}
	for i := len(j.Artifacts) - 1; i >= 0; i-- {
		a := j.Artifacts[i]
		if a.Kind != "patch" || !failed[a.ID] || len(a.Edits) != 1 || a.Edits[0].Path != path {
			continue
		}
		old := a.Edits[0].Before
		n := slices.Index(lines, old) + 1
		if n < 1 || !slices.Contains(allowed, n) || strings.Count(j.Snapshot.Files[path], old) != 1 {
			continue
		}
		line := alternateGuard(strings.TrimRight(old, "\r\n"))
		if line == "" {
			continue
		}
		e := project.Edit{Path: path, Before: old, After: styleFunctionLine(old, line)}
		if !tested[e] && j.Mission.Checks.Allows(j.Snapshot, []project.Edit{e}) {
			return n, line
		}
	}
	return 0, ""
}

// Offer bounded alternatives when a builder gets stuck repeating an invalid
// edit. All identifiers and scale factors come from this source. No examples,
// expected values, fixture paths or prior selected solution are available.
type trial struct {
	Option      int    `json:"option"`
	Line        int    `json:"line"`
	Replacement string `json:"replacement"`
}

const ident = `[A-Za-z_$][A-Za-z0-9_$]*`

var (
	params     = regexp.MustCompile(`^[ \t]*function[ \t]+(` + ident + `)[ \t]*\(([ \ta-zA-Z0-9_$,]+)\)[ \t]*\{[ \t]*$`)
	parameter  = regexp.MustCompile(`^` + ident + `$`)
	scale      = regexp.MustCompile(`(?:^|[ \t])return[ \t]+([1-9][0-9]{0,5});$`)
	expression = regexp.MustCompile(`^return[ \t]+(?:(Math\.(?:round|floor|ceil)\(|Math\.(?:max|min)\([0-9]+,[ \t]*))?(` + ident + `)(?:[ \t]*([/+*-])[ \t]*(` + ident + `))?(\)?);$`)
)

func repairOptions(j core.Job) []trial {
	x, m := j.Task, j.Mission
	if m.Checks == nil || x.Role != "builder" || !x.Grant.Read || !x.Grant.Edit || x.Failures < 1 || j.Checks != nil || !hasRead(x, m.Checks.Path) {
		return nil
	}
	path := m.Checks.Path
	code := j.Snapshot.Files[path]
	if len(code) > 3200 {
		return nil
	}
	lines := strings.SplitAfter(code, "\n")
	var args, factors []string
	var options []trial
	var size int
	used := map[project.Edit]bool{}
	for _, a := range j.Artifacts {
		if a.Kind == "patch" && len(a.Edits) == 1 {
			used[a.Edits[0]] = true
		}
	}
	for _, line := range lines {
		s := strings.TrimSpace(line)
		if p := params.FindStringSubmatch(s); len(p) > 0 && p[1] == m.Checks.Function {
			for _, token := range strings.Split(p[2], ",") {
				token = strings.TrimSpace(token)
				if parameter.MatchString(token) && len(args) < 8 {
					args = append(args, token)
				}
			}
		}
		if n := scale.FindStringSubmatch(s); len(n) > 0 && n[1] != "1" && !slices.Contains(factors, n[1]) {
			factors = append(factors, n[1])
		}
	}
	for i, line := range lines {
		if !project.LocalStatement(line) || strings.Count(code, line) != 1 {
			continue
		}
		add := func(replacement string) {
			if len(options) >= 8 || replacement == "" || size+len(replacement) > 720 {
				return
			}
			e := project.Edit{Path: path, Before: line, After: styleFunctionLine(line, replacement)}
			if used[e] || !m.Checks.Allows(j.Snapshot, []project.Edit{e}) {
				return
			}
			used[e] = true
			size += len(replacement)
			options = append(options, trial{len(options) + 1, i + 1, replacement})
		}
		s := strings.TrimSpace(line)
		add(alternateGuard(s))
		// Match a simple expression, optionally inside an existing rounding
		// function or clamp. Preserve that wrapper and all existing operands.
		p := expression.FindStringSubmatch(s)
		if len(p) == 0 || (p[1] != "") != (p[5] != "") || !slices.Contains(args, p[2]) || p[4] != "" && !slices.Contains(args, p[4]) {
			continue
		}
		emit := func(expr string) { add("return " + p[1] + expr + p[5] + ";") }
		base := p[2]
		if p[3] != "" {
			base += " " + p[3] + " " + p[4]
		}
		if p[3] == "/" || p[3] == "" {
			for _, n := range factors {
				emit(n + " * " + base)
			}
		}
		for _, arg := range args {
			if arg != p[2] && arg != p[4] {
				emit(base + " - " + arg)
				emit(base + " + " + arg)
			}
		}
	}
	return options
}
