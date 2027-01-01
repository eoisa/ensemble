package core

import (
	"errors"
	"reflect"
	"testing"
)

func TestForumAuthorityAtIssue(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	q := seed(t, s)
	makeMission(t, s, p, 100, true)
	lead := take(t, s, p, 1)
	complete(t, s, lead, Action{Kind: "fork", Team: []Assignment{{"Onboarding", "coordinator", "Trace onboarding problems."}}}, 1)
	coord := take(t, s, p, 1)
	complete(t, s, coord, Action{Kind: "fork", Team: []Assignment{{"Baseline", "analyst", "Read product data."}}}, 1)
	author := take(t, s, p, 1)
	want := &ForumAuthority{Owner: "alex", Thread: lead.Mission.Topic, Grant: author.Task.Grant, Chain: []DeliveryAssignment{
		{Depth: 1, ID: lead.Task.ID, Role: "lead"}, {Depth: 2, ID: coord.Task.ID, Role: "coordinator"}, {Depth: 3, ID: author.Task.ID, Role: "analyst"},
	}}
	if want.Thread == "" || !want.Grant.Forum || want.Grant.Edit || want.Grant.Plan {
		t.Fatal("bad fixture", want)
	}
	for _, user := range []Principal{p, {p.Scope, "zoe"}, {p.Scope, "sam"}, {p.Scope, "bot"}, q} {
		err := s.View(t.Context(), user, func(tx *Tx) error {
			row, err := tx.Inputs(author.Task.Attempt)
			if err != nil {
				return err
			}
			if !reflect.DeepEqual(row.ForumAuthority, want) || row.InputDigest != author.digest() {
				t.Fatalf("wrong grant or changed job %#v", row.ForumAuthority)
			}
			return nil
		})
		switch user {
		case p, Principal{p.Scope, "zoe"}:
			if err != nil {
				t.Fatal(err)
			}
		case q:
			if !errors.Is(err, ErrMissing) {
				t.Fatal("cross-workspace", err)
			}
		default:
			if !errors.Is(err, ErrDenied) {
				t.Fatal("unauthorized", user, err)
			}
		}
	}
	// The receipt survives subsequent state changes. No audit read should
	// have to reconstruct the delegations from a new assignment.
	complete(t, s, author, Action{Kind: "post", Intent: "finding", Text: "Invitations were incomplete in the supplied report."}, 1)
	next := take(t, s, p, 1)
	if next.Task.Attempt == author.Task.Attempt || next.Task.ID != author.Task.ID {
		t.Fatal("expected second attempt")
	}
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		row, err := tx.Inputs(author.Task.Attempt)
		if !reflect.DeepEqual(row.ForumAuthority, want) {
			t.Fatal("receipt changed")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestForumAuthorityRejectsBrokenDelegation(t *testing.T) {
	m := Mission{ID: "m", Owner: "owner", Forum: true, Topic: "thread", Revision: 5}
	lead := Task{ID: "a", Mission: "m", Role: "lead", Grant: grant("lead", true), Depth: 1, Revision: 5}
	worker := Task{ID: "b", Mission: "m", Role: "builder", Grant: grant("builder", true), Parent: "a", Depth: 2, Revision: 5}
	tx := &Tx{}
	for _, change := range []func(*Task){
		func(p *Task) { p.ID = "wrong" }, func(p *Task) { p.Role = "coordinator" },
		func(p *Task) { p.Mission = "other" }, func(p *Task) { p.Revision++ },
		func(p *Task) { p.Parent = worker.ID }, func(p *Task) { p.Depth++ },
		func(p *Task) { p.Grant.Forum = false }, func(p *Task) { p.Grant.Plan = false },
		func(p *Task) { p.Grant.Delegate = []string{"analyst"} },
	} {
		p := lead
		change(&p)
		if tx.forumAuthority(m, worker, map[string]Task{"a": p}) != nil {
			t.Fatal("accepted inconsistent parent", p)
		}
	}
	a := tx.forumAuthority(m, lead, nil)
	lead.Grant.Delegate[0] = "changed"
	if a == nil || a.Grant.Delegate[0] == "changed" {
		t.Fatal("aliased grant")
	}
}
