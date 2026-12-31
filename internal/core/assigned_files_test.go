package core

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/project"
)

func TestAssignedFileBoundary(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	const left, right, other = "src/open.js", "src/close.js", "src/keep.js"
	snap := project.Snapshot{Name: "Navigation", Brief: "Preserve account checks.", Files: map[string]string{
		left: "function open() {\n  return false;\n}\n", right: "function close() {\n  return false;\n}\n", other: "unchanged\n",
	}}
	var id string
	mustWrite(t, s, p, func(tx *Tx) error {
		src, err := tx.Import(snap)
		if err != nil {
			return err
		}
		stored, err := tx.Snapshot(src.ID)
		if err != nil {
			return err
		}
		request := NewMission{Mode: Connected, Snapshot: src.ID, Goal: "Improve navigation", Budget: Micro, Publish: true, Binding: "w", Roles: []string{"lead", "builder"}, Editable: []string{left, right}, SourceReview: project.ReviewHash(stored, project.CheckInfo{}, nil)}
		for _, bad := range [][]string{{left, left}, {left, "missing.js"}, {left, "../bad.js"}} {
			rejected := request
			rejected.Editable = bad
			if _, err := tx.Create(rejected); err == nil {
				t.Fatal("invalid allowlist", bad)
			}
		}
		r, err := tx.Create(request)
		id = r.ID
		return err
	})
	lead := take(t, s, p, 1)
	m := lead.Mission
	if m.ID != id || !m.FileTeam() || len(lead.Snapshot.Files) != 3 {
		t.Fatal("bad lead inputs")
	}
	req := Action{Kind: "fork", Team: []Assignment{{"A", "builder", "Fix open"}, {"B", "builder", "Fix close"}}, Targets: map[string]string{"A": left, "B": right}}
	var own, hidden, joined Artifact
	mustWrite(t, s, p, func(tx *Tx) error {
		patch := func(paths ...string) Artifact {
			candidate := Artifact{Kind: "patch", Title: strings.Join(paths, ","), Body: "change " + strings.Join(paths, ",")}
			for _, name := range paths {
				candidate.Edits = append(candidate.Edits, project.Edit{Path: name, Before: "false", After: "true"})
			}
			return tx.artifact(m, lead.Task, candidate)
		}
		own, hidden, joined = patch(left), patch(right), patch(left, right)
		for _, bad := range []map[string]string{nil, {"A": left}, {"A": left, "B": left}, {"A": left, "B": other}, {"A": left, "B": right, "C": other}} {
			if tx.spawn(m, lead.Task, req.Team, nil, bad) == nil || tx.counts(m).Total != 1 {
				t.Fatal("invalid target materialized", bad)
			}
		}
		return nil
	})
	complete(t, s, lead, req, 1)
	tasks := map[string]Job{}
	for range 2 {
		j := take(t, s, p, 1)
		x := j.Task
		if len(j.Snapshot.Files) != 1 || x.Grant.Target != req.Targets[x.Name] || j.Snapshot.Files[x.Grant.Target] == "" {
			t.Fatal("builder received wrong source", x.Name)
		}
		tasks[x.Name] = j
	}
	a, b := tasks["A"], tasks["B"]
	if a.Snapshot.Hash() == b.Snapshot.Hash() || len(lead.Snapshot.Files) != 3 {
		t.Fatal("shared projection")
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		x := a.Task
		changed := x
		changed.Grant.Target = right
		if a.matches(m, changed) {
			t.Fatal("replaced target on issued job")
		}
		for _, grants := range []Grant{{Target: left, Read: true}, {Target: other, Read: true, Edit: true}, {Target: left, Edit: true, Read: true, Plan: true}, {Target: left, Read: true, Edit: true, Delegate: []string{"builder"}}} {
			changed.Grant = grants
			if m.validTarget(changed) {
				t.Fatal("overbroad or stale grant")
			}
		}
		record, err := tx.Inputs(x.Attempt)
		if err != nil || record.Target != left || record.Snapshot != a.Snapshot.Hash() {
			t.Fatal("missing source receipt", err)
		}
		if !slices.Contains(record.Artifacts, own.ID) || slices.Contains(record.Artifacts, hidden.ID) || slices.Contains(record.Artifacts, joined.ID) {
			t.Fatal("unscoped artifact receipt", record.Artifacts)
		}
		if err := tx.retrieve(m, &x, Action{Kind: "catalog"}); err != nil {
			return err
		}
		listed := x.Reads[len(x.Reads)-1].Listed
		if !slices.Contains(listed, own.ID) || slices.Contains(listed, hidden.ID) || slices.Contains(listed, joined.ID) {
			t.Fatal("unscoped catalog", listed)
		}
		if err := tx.retrieve(m, &x, Action{Kind: "evidence", Artifact: own.ID}); err != nil {
			return err
		}
		for _, bad := range []Artifact{hidden, joined} {
			if !errors.Is(tx.retrieve(m, &x, Action{Kind: "evidence", Artifact: bad.ID}), ErrDenied) {
				t.Fatal("cross-file evidence")
			}
		}
		if !tx.issued(record, a, a.digestWith(a.Snapshot.Hash())) {
			t.Fatal("original receipt rejected")
		}
		tampered := a
		tampered.Snapshot = lead.Snapshot
		if tx.issued(record, tampered, tampered.digestWith(tampered.Snapshot.Hash())) {
			t.Fatal("projection widened after issue")
		}
		for _, path := range []string{right, other} {
			if !errors.Is(tx.retrieve(m, &x, Action{Kind: "read", Path: path}), ErrDenied) {
				t.Fatal("sibling source read")
			}
		}
		for _, read := range []Action{{Kind: "read", Path: left}, {Kind: "files"}, {Kind: "find", Query: "return false"}} {
			if err := tx.retrieve(m, &x, read); err != nil {
				return err
			}
			value := x.Reads[len(x.Reads)-1].Body
			if strings.Contains(value, right) || strings.Contains(value, other) || strings.Contains(value, "function close") {
				t.Fatal("sibling read", value)
			}
		}
		for _, paths := range [][]string{{right}, {left, other}, {left, left}} {
			patch := Action{Kind: "patch", Text: "Adjust the return value."}
			for _, path := range paths {
				patch.Edits = append(patch.Edits, project.Edit{Path: path, Before: "false", After: "true"})
			}
			if !errors.Is(tx.apply(&m, &x, Outcome{Action: patch}), ErrDenied) {
				t.Fatal("outside assigned edit", paths)
			}
		}
		return nil
	})
}
