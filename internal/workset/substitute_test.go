package workset

import (
	"errors"
	"github.com/eoisa/isa-harness/internal/project"
	"strings"
	"testing"
)

func TestTrialSubstitution(t *testing.T) {
	raw := sample(t, 4, 4)
	set := accepted(t, strings.Replace(raw, "[1,0,0]", "[1,-0,0]", 1))
	m := set.Manifest()
	original := set.Source()
	suite, err := set.Checks(1)
	if err != nil {
		t.Fatal(err)
	}
	// An altered label for an input in a hidden suite is still a repeat.
	suite.Cases[0].Expect.Value = int64(99)
	if err := set.CheckTemplate(original, suite, nil); !errors.Is(err, errRepeated) {
		t.Fatal(err)
	}
	overlap := suite.Cases
	var checks []project.FunctionCase
	for _, n := range []int64{999000, 999001} {
		checks = append(checks, project.FunctionCase{Args: []project.Scalar{{Value: n}, {Value: int64(1)}, {Value: int64(0)}}, Expect: project.Scalar{Value: n - 1}})
	}
	suite.Cases = checks
	if err := set.CheckTemplate(original, suite, overlap); !errors.Is(err, errRepeated) {
		t.Fatal("owner overlap", err)
	}
	if err := set.CheckTemplate(original, suite, nil); err != nil {
		t.Fatal(err)
	}
	other := set.Source()
	other.Files[m.Path] += "\n"
	if err := set.CheckTemplate(other, suite, nil); err == nil {
		t.Fatal("changed original file")
	}
	for _, edit := range []func(*project.FunctionChecks){
		func(c *project.FunctionChecks) { c.Path = "renamed.js" },
		func(c *project.FunctionChecks) { c.Function = "changed" },
		func(c *project.FunctionChecks) {
			c.Helpers = []project.FunctionTarget{{Path: "other.js", Function: "outside"}}
		},
	} {
		c := *suite
		edit(&c)
		if err := set.CheckTemplate(original, &c, nil); err == nil {
			t.Fatal("accepted altered scope")
		}
	}
	if _, err := set.Substitute(original); err == nil {
		t.Fatal("unchanged program")
	}
	if _, err := set.Substitute(project.Snapshot{}); err == nil {
		t.Fatal("empty program")
	}
	malicious := set.Source()
	malicious.Files[m.Path] = "function different(){return 42;}"
	if _, err := set.Substitute(malicious); err == nil {
		t.Fatal("new function")
	}
	other.Files["extra.js"] = "out-of-scope"
	out, err := set.Substitute(other)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Source().Files) != 1 || out.Source().Files[m.Path] != other.Files[m.Path] ||
		out.Manifest().Program == m.Program || out.Manifest().Digest == m.Digest || set.Manifest() != m || set.Source().Hash() != m.Program {
		t.Fatal("file selection drift")
	}
	for n := 1; n <= m.Jobs; n++ {
		before, _ := set.Entry(n)
		after, _ := out.Entry(n)
		if before != after {
			t.Fatal("replacement changed case assignment")
		}
	}
}

func TestMatrixReplacement(t *testing.T) {
	d := matrixSample(t)
	d.Matrix.Retries = 1
	set, err := parseTable(d)
	if err != nil {
		t.Fatal(err)
	}
	m := set.Manifest()
	check := func(args []project.Scalar, value bool) project.FunctionCase {
		return project.FunctionCase{Args: append([]project.Scalar(nil), args...), Expect: project.Scalar{Value: value}}
	}
	first, second := check(d.Matrix.Allow, true), check(d.Matrix.Deny, false)
	first.Args[2].Value = int64(-1)
	second.Args[0].Value = "unknown"
	suite := &project.FunctionChecks{Path: d.Path, Function: d.Function, Cases: []project.FunctionCase{first, second}}
	if err = set.CheckTemplate(set.Source(), suite, nil); err != nil {
		t.Fatal(err)
	}

	// The overlap is at an interior tuple, neither supplied witness. Even
	// an owner who expects the opposite result must not reuse the tuple.
	private := check(d.Matrix.Allow, false)
	private.Args[2].Value = int64(3)
	private.Args[5].Value = int64(4)
	if err := set.CheckTemplate(set.Source(), suite, []project.FunctionCase{private}); !errors.Is(err, errRepeated) {
		t.Fatal("owner overlap", err)
	}
	partial := check(private.Args[:4], false)
	if set.CheckTemplate(set.Source(), suite, []project.FunctionCase{partial}) == nil {
		t.Fatal("inconsistent arity")
	}
	suite.Cases[1] = private
	if err := set.CheckTemplate(set.Source(), suite, nil); !errors.Is(err, errRepeated) {
		t.Fatal("original overlap", err)
	}
	delivered := set.Source()
	if _, err := set.Substitute(delivered); err == nil {
		t.Fatal("no change")
	}
	delivered.Files[m.Path] = strings.Replace(delivered.Files[m.Path], "used <= limit", "used < limit", 1)
	delivered.Files["ignored.js"] = "unused"
	next, err := set.Substitute(delivered)
	if err != nil {
		t.Fatal(err)
	}
	if next.Manifest().Program == m.Program || next.Manifest().Digest == m.Digest || len(next.Source().Files) != 1 || set.Manifest() != m || set.Source().Hash() != m.Program {
		t.Fatal("replacement scope")
	}
	want := m
	want.Program, want.Digest = next.Manifest().Program, next.Manifest().Digest
	if next.Manifest() != want || next.Matrix() == nil {
		t.Fatal("rule, limits or inputs changed")
	}
	for n := 1; n <= m.Jobs; n++ {
		a, _ := set.Entry(n)
		b, ok := next.Entry(n)
		if !ok || a != b {
			t.Fatal("shard drift", n)
		}
	}
}
