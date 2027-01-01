package intake

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"

	"github.com/eoisa/ensemble/internal/project"
	"github.com/eoisa/ensemble/internal/strictjson"
)

// MatchesReceipt checks the local review reference only. The caller must
// independently bind the bundle bytes to the owner's saved receipt digest.
func (b Bundle) MatchesReceipt(mission string, revision int) bool {
	// Archived reviews carry the original branch name in the saved receipt.
	ref := fmt.Sprintf("%s-r%d", mission, revision)
	return revision > 0 && reviewMission.MatchString(mission) && objectID.MatchString(b.Parent) &&
		objectID.MatchString(b.Commit) && b.Parent != b.Commit && b.VerdictUnix >= 0 &&
		(b.Ref == "refs/heads/ensemble-review/"+ref || b.Ref == "refs/heads/isa-review/"+ref)
}

// CompareSurvey reproduces the ranking using the original survey and the
// protected scores from a trusted receipt. It never runs project code.
func (s *Selection) CompareSurvey(raw []byte, next, period string) (project.Baseline, project.CheckInfo, error) {
	var zero project.Baseline
	var empty project.CheckInfo
	invalid := errors.New("portfolio does not match the reviewed selection")
	var p Portfolio
	if s == nil || s.Selected == "" || s.Input != digest(raw) || s.Rule != selectionRule ||
		strictjson.Decode(bytes.NewReader(raw), &p, 4<<20) != nil || len(p.Areas) != len(s.Areas) || len(s.Areas) != len(s.Outcome.Rates) {
		return zero, empty, invalid
	}
	if _, err := p.files(); err != nil {
		return zero, empty, invalid
	}
	after, err := p.Outcome.FollowUp(s.Outcome, next, period)
	if err != nil {
		return zero, empty, err
	}
	verify := Selection{Outcome: s.Outcome, Areas: slices.Clone(s.Areas)}
	for i, a := range p.Areas {
		found := s.Areas[i]
		c := a.Checks
		examples, err := json.Marshal(c)
		check := project.CheckInfo{ObjectInput: c.ObjectFields != nil, Path: c.Path, Function: c.Function, PairStatements: c.PairStatements, Count: len(c.Cases), Digest: digest(examples)}
		if err != nil || c.ValidateExamples() != nil || found.Checks != check ||
			found.Passed < 0 || found.Passed > check.Count || a.Group != found.Group || len(found.Files) != len(a.paths()) {
			return zero, empty, invalid
		}
		for _, path := range a.paths() {
			if !slices.ContainsFunc(found.Files, func(f File) bool { return f.Path == path && f.Bytes > 0 && reviewDigest.MatchString(f.SHA256) }) {
				return zero, empty, invalid
			}
		}
		index := slices.IndexFunc(s.Outcome.Rates, func(r project.Rate) bool { return r.Group == a.Group })
		if index < 0 {
			return zero, empty, invalid
		}
		rate := s.Outcome.Rates[index]
		if found.Trials != rate.Trials || found.Missing != rate.Trials-rate.Successes {
			return zero, empty, invalid
		}
	}
	selected := verify.choose()
	if selected < 0 || verify.Selected != s.Selected || verify.Rationale != s.Rationale || !reflect.DeepEqual(s.Areas, verify.Areas) {
		return zero, empty, invalid
	}
	return after, verify.Areas[selected].Checks, nil
}
