package providers

import (
	"slices"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/project"
)

func TestHintedEdits(t *testing.T) {
	ask := func(line, brief string) []string {
		var result []string
		code := "function stage(a,b) {\n  " + line + "\n}\n"
		retryProposals(strings.SplitAfter(code, "\n"), "stage", brief, func(_ int, text string) { result = append(result, text) })
		for _, r := range result {
			if !project.LocalStatement(r) {
				t.Fatalf("extra program %q", r)
			}
		}
		return result
	}
	for _, tc := range []struct{ line, brief, want string }{
		{`return b + " & " + a;`, "", `return a + " & " + b;`},
		{`return a+" @ "+b;`, "", `return b+" @ "+a;`},
		{`return Math.max(2, a);`, "Keep at least one plate.", `return Math.max(1, a);`},
		{`return Math.min(7,b);`, "At most 34 trays.", `return Math.min(34, b);`},
		{`return a === b;`, "Flag each cycle.", `return a > 0 && b > 0 && a % b === 0;`},
		{`const d = a - b;`, "Find the remainder.", `const d = a % b;`},
	} {
		got := ask(tc.line, tc.brief)
		if !slices.Contains(got, tc.want) {
			t.Errorf("%s wanted %q, got %q", tc.line, tc.want, got)
		}
	}
	for _, line := range []string{
		"return a + a;", "return a > a;", "return a > unknown;", "return a - unknown;", "return a > b;", "return a - b;", "return a - b - a;", "return a() - b;", "if (a > b) return true;",
		`return a + "@" + unknown;`, `return a + "@token" + b;`, "return a > b; // quick",
	} {
		brief := "Show the next multiple."
		if line == "return a > b;" || line == "return a - b;" {
			brief = "Compare enrollment counts."
		}
		for _, v := range ask(line, brief) {
			if strings.ContainsAny(v, "%@") {
				t.Fatalf("unjustified option %q from %q", v, line)
			}
		}
	}
}

func TestBoundHint(t *testing.T) {
	for _, tc := range []struct{ s, lo, hi string }{
		{"maximum of six. Minimum of 2.", "2", "6"},
		{"At LEast ten and at most 999.", "10", "999"},
		{"Keep at most zero.", "", "0"},
		{"at least 02.", "", ""},
		{"at least -4.", "", ""},
		{"at most 1.4", "", ""},
		{"at least 3,500", "", ""},
		{"at most fifty", "", ""},
		{"at least one hundred", "", ""},
		{"at most 4 or at most 7", "", ""},
		{"at least 2000", "", ""},
		{"at most 9; reject();", "", "9"},
		{strings.Repeat("x ", 920) + "at least 7", "", ""},
	} {
		if lo, hi := boundHint(tc.s, true), boundHint(tc.s, false); lo != tc.lo || hi != tc.hi {
			t.Errorf("%q got %q and %q", tc.s, lo, hi)
		}
	}
}
