package intake

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/project"
)

type testAssessor struct {
	count  int
	fail   int
	grades map[string]int
}

func (e *testAssessor) Digest() string { return digest([]byte("checker")) }
func (e *testAssessor) Baseline(ctx context.Context, s project.Snapshot, c *project.FunctionChecks) (int, error) {
	e.count++
	if len(s.Files) != 1 || !strings.Contains(s.Files[c.Path], "return x") || e.count == e.fail {
		return 0, errors.New("unavailable")
	}
	return e.grades[c.Path], nil
}

func TestChooseArea(t *testing.T) {
	for _, test := range []struct {
		name                    string
		first, second, expected Finding
	}{
		{"more misses", Finding{Group: "a", Missing: 10, Trials: 2000}, Finding{Group: "z", Missing: 9, Trials: 10}, Finding{Group: "a"}},
		{"equal misses", Finding{Group: "a", Missing: 9, Trials: 16}, Finding{Group: "z", Missing: 9, Trials: 10}, Finding{Group: "z"}},
		{"exact tie", Finding{Group: "z", Missing: 1, Trials: 10}, Finding{Group: "a", Missing: 1, Trials: 10}, Finding{Group: "a"}},
		{"distinct rounded", Finding{Group: "a", Missing: 1, Trials: 1000000000}, Finding{Group: "z", Missing: 1, Trials: 999999999}, Finding{Group: "z"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, order := range [][]Finding{{test.first, test.second}, {test.second, test.first}} {
				for i := range order {
					order[i].Checks.Count = 10
				}
				s := Selection{Areas: order}
				if i := s.choose(); i < 0 || s.Areas[i].Group != test.expected.Group {
					t.Fatal("wrong priority", s.Selected)
				}
			}
		})
	}
}

func TestPortfolioBounds(t *testing.T) {
	dir, git, put := repo(t)
	for _, file := range []string{"a.js", "b.js"} {
		put(file, "function mode(x) { return x; }\n")
	}
	git("add", "a.js", "b.js")
	git("commit", "-qm", "two areas")
	base := git("rev-parse", "HEAD")
	put("a.js", "different working tree copy")
	area := func(name string) Area {
		return Area{Group: name, Brief: "private " + name, Checks: project.FunctionChecks{Path: name + ".js", Function: "mode",
			Cases: []project.FunctionCase{
				{Args: []project.Scalar{{Value: true}}, Expect: project.Scalar{Value: false}},
				{Args: []project.Scalar{{Value: false}}, Expect: project.Scalar{Value: true}},
			}}}
	}
	p := Portfolio{Name: "onboarding", Outcome: project.Measurement{Name: "activated", CSV: "step,yes,all\na,2,10\nb,2,3\n", Group: "step", Successes: "yes", Trials: "all"}, Areas: []Area{area("a"), area("b")}}
	dest := filepath.Join(t.TempDir(), "change.bundle")
	raw := func(p Portfolio) []byte {
		data, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	check := func(e *testAssessor, input []byte) (Receipt, []byte, error) {
		return PreparePortfolio(t.Context(), dir, base, input, dest, e)
	}
	plan := raw(p)
	r, data, err := check(&testAssessor{}, plan)
	if err != nil || r.Base != base || r.Selection.Selected != "a" || len(r.Files) != 1 || r.Files[0].Path != "a.js" || r.Selection.Input != digest(plan) {
		t.Fatal("wrong approved files", err)
	}
	if bytes.Contains(data, []byte("private b")) || bytes.Contains(data, []byte("b.js")) || bytes.Contains(data, []byte("step,yes,all")) {
		t.Fatal("unselected area disclosed")
	}
	r, _, err = check(&testAssessor{grades: map[string]int{"a.js": 2}}, plan)
	if err != nil || r.Selection.Selected != "b" || r.Selection.Areas[0].Decision != "already_passing" {
		t.Fatal("passing area not excluded", err)
	}
	r, data, err = check(&testAssessor{grades: map[string]int{"a.js": 2, "b.js": 2}}, plan)
	if err != nil || r.Action != "no_change" || data != nil || r.Selection.Selected != "" {
		t.Fatal("forced change", err)
	}
	for _, e := range []*testAssessor{{fail: 1}, {fail: 2}, {grades: map[string]int{"a.js": 3}}, {grades: map[string]int{"a.js": -1}}} {
		if _, data, err := check(e, plan); err == nil || data != nil {
			t.Fatal("incomplete evidence accepted")
		}
	}
	zero := p
	zero.Outcome.CSV = "step,yes,all\na,10,10\nb,3,3\n"
	r, data, err = check(&testAssessor{}, raw(zero))
	if err != nil || r.Action != "no_change" || data != nil || r.Selection.Areas[0].Decision != "no_recorded_gap" {
		t.Fatal("no gaps", err)
	}
	for name, change := range map[string]func(*Portfolio){
		"unknown group":        func(p *Portfolio) { p.Areas[1].Group = "absent" },
		"duplicate group":      func(p *Portfolio) { p.Areas[1].Group = "A" },
		"missing area":         func(p *Portfolio) { p.Areas = p.Areas[:1] },
		"extra group":          func(p *Portfolio) { p.Outcome.CSV += "c,3,4\n" },
		"overlap":              func(p *Portfolio) { p.Areas[0].Checks.Path = "b.js" },
		"protected":            func(p *Portfolio) { p.Areas[1].Checks.Path = ".github/secret.js" },
		"invalid second suite": func(p *Portfolio) { p.Areas[1].Checks.Cases = nil },
		"wrong function":       func(p *Portfolio) { p.Areas[1].Checks.Function = "missing" },
		"bad counts":           func(p *Portfolio) { p.Outcome.CSV = "step,yes,all\na,20,10\nb,3,3\n" },
	} {
		t.Run(name, func(t *testing.T) {
			var p Portfolio
			if err := json.Unmarshal(plan, &p); err != nil {
				t.Fatal(err)
			}
			change(&p)
			assessor := &testAssessor{}
			if _, d, err := check(assessor, raw(p)); err == nil || d != nil || assessor.count > 0 {
				t.Fatal("accepted invalid portfolio or started verification early")
			}
		})
	}
	if _, _, err := check(&testAssessor{}, append([]byte(`{"name":"x",`), plan[1:]...)); err == nil {
		t.Fatal("duplicate key")
	}
	if _, _, err := PreparePortfolio(t.Context(), dir, base, plan, filepath.Join(dir, "bad.bundle"), &testAssessor{}); err == nil {
		t.Fatal("unsafe output")
	}
}
