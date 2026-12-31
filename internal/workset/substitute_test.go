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
