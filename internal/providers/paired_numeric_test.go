package providers

import (
	"slices"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/project"
)

func TestPairedNumericGrammar(t *testing.T) {
	factors := briefQuantities("Give two credits for a new selection, TWO for each copy and 20 for a full box. Ten credits expire.")
	if !slices.Equal(factors, []string{"2", "20"}) || len(briefQuantities(strings.Repeat("x", 1801)+" five")) != 0 ||
		len(briefQuantities("tone 012 1200 1 point twenty")) != 0 {
		t.Fatal(factors)
	}
	generate := func(s string) []string {
		return pairedChoices(s, []string{"n", "d", "limit"}, []string{"points"}, []string{"2"})
	}
	for _, tc := range []struct {
		line string
		want []string
	}{
		{`if (d === 1) return "one";`, []string{`if (d === 0) return "one";`, `if (d === 2) return "one";`}},
		{"if (n !== 0) return true;", []string{"if (n !== 1) return true;"}},
		{"const points = n + d;", []string{"const points = n + d * 2;", "const points = n * 2 + d;"}},
		{"var diff = n-d;", []string{"var diff = n-d * 2;", "var diff = n * 2-d;"}},
		{"return Math.min(points, limit);", []string{"return Math.max(points, limit);"}},
		{"return Math.max(n, d);", []string{"return Math.min(n, d);"}},
	} {
		if got := generate(tc.line); !slices.Equal(tc.want, got) {
			t.Fatal(tc.line, got)
		}
	}
	for _, line := range []string{"if (d === obj.n) return true;", "if (d === 12) return call();", "if (d == 2) return true;",
		"if (d === 003) return true;", "if (n === 1) return 'two words';", "if (other === 1) return true;",
		"const other = n + value;", "const other = n + n;", "const other = n + d + limit;", "const d = n + limit;",
		"return Math.min(a,b);", "return Math.max(n, n);", "return Math.min(n, f());", "return Math.max(points,limit); // foo"} {
		if got := generate(line); len(got) != 0 {
			t.Fatal(line, got)
		}
	}
}

func TestPairedRecoveryScope(t *testing.T) {
	j := failedCalculation()
	c := j.Mission.Checks
	c.PairStatements = true
	j.Mission.Editable = []string{c.Path}
	j.Snapshot.Brief = "Use two points per second batch."
	const first = "  const points = count + batch;\n"
	const last = "  return Math.max(limit, points);\n"
	src := "function size(count, batch, limit) {\n" + first + last + "}\n"
	j.Snapshot.Files[c.Path] = src
	supplyRead(&j, c.Path, src)
	j.Artifacts[0].Edits = []project.Edit{{Path: c.Path, Before: last, After: "  const points = count + batch * 2;\n"}}
	j.Artifacts[0].Base = j.Snapshot.Hash()
	j.Artifacts[1].Base = j.Snapshot.Hash()
	j.Artifacts[1].Scores = nil
	results := repairOptions(j)
	if len(results) != 3 || results[0].Line != 2 || results[2].Line != 3 {
		t.Fatal(results)
	}
	j.Artifacts[1].Author = j.Artifacts[0].Author
	if len(repairOptions(j)) != 0 {
		t.Fatal("self grading enabled choices")
	}
	j.Artifacts[1].Author = "verifier"
	j.Artifacts = j.Artifacts[:1]
	if len(repairOptions(j)) != 0 {
		t.Fatal("offered choices before an independent attempt")
	}
}
