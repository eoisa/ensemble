package intake

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/strictjson"
)

// A portfolio maps every disjoint measurement group to a separately
// checkable behavior on the same Git commit. All file names are explicit.
type Portfolio struct {
	Name    string              `json:"name"`
	Outcome project.Measurement `json:"outcome"`
	Areas   []Area              `json:"areas"`
}

type Area struct {
	Group  string                 `json:"group"`
	Brief  string                 `json:"brief"`
	Checks project.FunctionChecks `json:"checks"`
}

func (a Area) paths() []string {
	paths := []string{a.Checks.Path}
	for _, helper := range a.Checks.Helpers {
		paths = append(paths, helper.Path)
	}
	return paths
}

// Selection is kept on the reviewer's machine. The chosen area alone is
// prepared for the mission. Counts are evidence of exposure, not causation.
type Selection struct {
	Input     string           `json:"portfolioSHA256"`
	Checker   string           `json:"checker"`
	Outcome   project.Baseline `json:"outcome"`
	Rule      string           `json:"rule"`
	Areas     []Finding        `json:"areas"`
	Selected  string           `json:"selected,omitempty"`
	Rationale string           `json:"rationale"`
}

type Finding struct {
	Group    string            `json:"group"`
	Files    []File            `json:"files"`
	Checks   project.CheckInfo `json:"checks"`
	Passed   int               `json:"passed"`
	Missing  uint64            `json:"nonCompletions"`
	Trials   uint64            `json:"trials"`
	Decision string            `json:"decision"`
}

type BaselineChecker interface {
	Digest() string
	Baseline(context.Context, project.Snapshot, *project.FunctionChecks) (int, error)
}

const selectionRule = "Require at least one recorded non-completion and a failing protected check. Prefer the largest non-completion count, then the lower completion rate, then ascending group name."

// With equal, positive failure counts, fewer trials implies a lower
// completion rate. No rounding or multiplication of large counts is needed.
func (a Finding) ahead(b Finding) bool {
	if a.Missing != b.Missing {
		return a.Missing > b.Missing
	}
	if a.Trials != b.Trials {
		return a.Trials < b.Trials
	}
	return a.Group < b.Group
}

func (s *Selection) choose() int {
	first := -1
	for i, a := range s.Areas {
		switch {
		case a.Passed == a.Checks.Count:
			s.Areas[i].Decision = "already_passing"
		case a.Missing == 0:
			s.Areas[i].Decision = "no_recorded_gap"
		default:
			s.Areas[i].Decision = "lower_priority"
			if first < 0 || a.ahead(s.Areas[first]) {
				first = i
			}
		}
	}
	if first < 0 {
		s.Rationale = "No area had both recorded non-completions and a reproducible defect. No change was started."
		return -1
	}
	a := &s.Areas[first]
	a.Decision = "selected"
	s.Selected = a.Group
	s.Rationale = fmt.Sprintf("Of %d areas, %s ranked first among reproduced defects with a recorded gap in %s. There were %d non-completions in %d trials. The unchanged product passed %d of %d protected checks. These counts guide prioritization. They cannot establish cause or predict the effect of this change.", len(s.Areas), a.Group, s.Outcome.Name, a.Missing, a.Trials, a.Passed, a.Checks.Count)
	return first
}

func (s *Selection) MatchesBaseline(passed int, suite project.CheckInfo) bool {
	if s == nil || s.Selected == "" {
		return false
	}
	for _, a := range s.Areas {
		if a.Group == s.Selected {
			return a.Decision == "selected" && a.Passed == passed && a.Checks == suite
		}
	}
	return false
}

func (p Portfolio) files() ([]string, error) {
	if len(p.Areas) < 2 || len(p.Areas) > 12 || !project.SafeText(p.Name, 100) || strings.TrimSpace(p.Name) == "" {
		return nil, errors.New("provide a portfolio name and 2 to 12 separate product areas")
	}
	var paths []string
	seen, groups := map[string]bool{}, map[string]bool{}
	for _, a := range p.Areas {
		group := strings.ToLower(a.Group)
		if a.Group == "" || groups[group] || strings.TrimSpace(a.Brief) == "" || !project.SafeText(a.Brief, 60<<10) || len(a.Checks.Helpers) > 3 {
			return nil, errors.New("each area needs a distinct group, a brief and at most three helpers")
		}
		groups[group] = true
		for _, file := range a.paths() {
			key := strings.ToLower(file)
			if !project.Modifiable(file) || !strings.HasSuffix(file, ".js") || seen[key] {
				return nil, errors.New("use disjoint, editable JavaScript paths across areas")
			}
			seen[key] = true
			paths = append(paths, file)
		}
	}
	return paths, nil
}

// PreparePortfolio reads one commit, validates every input and reproduces
// each area's baseline in isolation. An inconclusive run cannot silently
// remove a candidate from the comparison. No change is a valid result.
// Pass the intended bundle path for a solve or "" for a local survey.
func PreparePortfolio(ctx context.Context, dir, commit string, raw []byte, dest string, e BaselineChecker) (Receipt, []byte, error) {
	if dest != "" {
		if err := checkDestination(dest); err != nil {
			return Receipt{}, nil, err
		}
	}
	var p Portfolio
	if e == nil || strictjson.Decode(bytes.NewReader(raw), &p, 4<<20) != nil {
		return Receipt{}, nil, errors.New("expected a protected checker and a valid portfolio")
	}
	paths, err := p.files()
	if err != nil {
		return Receipt{}, nil, err
	}
	base, files, err := loadChecked(ctx, dir, commit, paths, dest)
	if err != nil {
		return Receipt{}, nil, err
	}
	s, candidates, err := p.validate(base, files)
	if err != nil {
		return Receipt{}, nil, err
	}
	s.Input, s.Checker = digest(raw), e.Digest()
	for i, c := range candidates {
		if err := ctx.Err(); err != nil {
			return Receipt{}, nil, err
		}
		passed, err := e.Baseline(ctx, c.Snapshot, c.Checks)
		if err != nil || passed < 0 || passed > s.Areas[i].Checks.Count {
			return Receipt{}, nil, fmt.Errorf("could not complete protected checks for area %d. No selection made", i+1)
		}
		s.Areas[i].Passed = passed
	}
	if err := ctx.Err(); err != nil {
		return Receipt{}, nil, err
	}
	selected := s.choose()
	if selected < 0 {
		return Receipt{Base: base, Selection: s, Action: "no_change"}, nil, nil
	}
	chosen := candidates[selected]
	chosen.Brief += "\n\n" + s.Rationale
	result, data, err := encode(chosen)
	if err != nil {
		return Receipt{}, nil, err
	}
	result.Selection = s
	return result, data, nil
}

// Validate all areas and measurements before any protected check. File
// discovery reuses these checks without scoring the candidates.
func (p Portfolio) validate(base string, files map[string]string) (*Selection, []project.Submission, error) {
	study := project.Submission{Snapshot: project.Snapshot{Base: base, Name: p.Name, Files: files}, Measurements: []project.Measurement{p.Outcome}}
	values, err := study.Prepare()
	if err != nil {
		return nil, nil, err
	}
	s := &Selection{Outcome: values[0], Rule: selectionRule}
	if len(values[0].Rates) != len(p.Areas) {
		return nil, nil, errors.New("one area is required for every measured group")
	}
	var candidates []project.Submission
	for i := range p.Areas {
		a := &p.Areas[i]
		n := slices.IndexFunc(s.Outcome.Rates, func(r project.Rate) bool { return r.Group == a.Group })
		if n < 0 {
			return nil, nil, errors.New("each product area must exactly match a measured group")
		}
		r := s.Outcome.Rates[n]
		sub := project.Submission{Snapshot: project.Snapshot{Base: base, Name: p.Name, Brief: a.Brief, Files: map[string]string{}}, Checks: &a.Checks}
		for _, name := range a.paths() {
			sub.Files[name] = files[name]
		}
		info, err := a.Checks.Inspect(sub.Snapshot)
		if err != nil {
			return nil, nil, fmt.Errorf("area %d: %w", i+1, err)
		}
		receipt, _, err := encode(sub)
		if err != nil {
			return nil, nil, err
		}
		candidates = append(candidates, sub)
		s.Areas = append(s.Areas, Finding{Group: a.Group, Files: receipt.Files, Checks: info, Missing: r.Trials - r.Successes, Trials: r.Trials})
	}
	return s, candidates, nil
}
