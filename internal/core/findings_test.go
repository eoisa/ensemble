package core

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/fixture"
)

func TestCopiedClaim(t *testing.T) {
	for _, v := range []string{"35% invited", "３５％  Invited.", "“35%  invite\u200bd!”", "35%\ninvited?", " 35% \u00a0invited ", "35% invited…"} {
		if !copiedClaim(v, "35% invited") {
			t.Errorf("missed %q", v)
		}
	}
	for _, pair := range [][2]string{{"x < y", "x <= y"}, {"!x", "x"}, {"5", ".5"}, {"10", "1 0"}, {"a b", "ab"}, {"5%", "-5%"}, {"10", "10%"}, {"+2", "2"}, {".5", "0.5"}, {"x != y", "x = y"}, {"35% invited", "35% invited, how many completed?"}} {
		if copiedClaim(pair[0], pair[1]) {
			t.Errorf("merged %q and %q", pair[0], pair[1])
		}
	}
}

func TestFirstObservationBeforeTeam(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	var id, shared string
	const goal = "Inspect the return from login."
	mustWrite(t, s, p, func(tx *Tx) error {
		th, err := tx.CreateThread(NewThread{Title: "Earlier results"})
		if err != nil {
			return err
		}
		post, err := tx.Post(th.ID, NewPost{Intent: "finding", Text: "Earlier inputs must not be handed to the first reader", AllowAgents: true})
		if err != nil {
			return err
		}
		shared = post.ID
		r, err := tx.Create(NewMission{Mode: Local, Goal: goal, Binding: Digest([]byte("checker")), LocalModel: DeviceModel, Deliverable: "change", Forum: true})
		id = r.ID
		return err
	})
	readInput := func(j Job) Exposure {
		t.Helper()
		var in Exposure
		if err := s.View(t.Context(), p, func(tx *Tx) error { var err error; in, err = tx.Inputs(j.Task.Attempt); return err }); err != nil {
			t.Fatal(err)
		}
		return in
	}
	lead, err := s.Claim(t.Context(), p.Scope, devicePrice)
	if err != nil || len(lead.Posts) != 1 || lead.Posts[0].ID != shared || readInput(lead).FirstObservation {
		t.Fatal("lead lost approved context", err)
	}
	thread := lead.Mission.Topic
	complete(t, s, lead, Action{Kind: "fork", Text: "Earlier decisions for the team", Team: []Assignment{{"source", "researcher", goal}, {"rates", "analyst", goal}}}, 0)
	two := func() []Job {
		t.Helper()
		jobs, err := s.ClaimBatch(t.Context(), p.Scope, devicePrice, 2)
		if err != nil || len(jobs) != 2 {
			t.Fatal("expected two researchers", len(jobs), err)
		}
		return jobs
	}
	blind := func(j Job) {
		t.Helper()
		input := readInput(j)
		if !input.FirstObservation || !slices.Contains(input.Sources, shared) || len(input.Direct)+len(input.Messages)+len(input.Artifacts)+len(input.ForumInputs) > 0 || len(j.Posts)+len(j.Artifacts)+len(j.Messages) > 0 {
			t.Fatal("direct exposure or lost conservative attribution", input)
		}
	}
	for _, j := range two() {
		blind(j)
		if err := s.Complete(t.Context(), j, Outcome{Action: Action{Kind: "read", Path: fixture.File}, Observation: "Private initial observation by " + j.Task.Role}); err != nil {
			t.Fatal(err)
		}
	}
	jobs := two()
	for _, j := range jobs {
		blind(j)
		if len(j.Task.Reads) != 1 || !strings.Contains(strings.Join(j.Task.History, "\n"), "Private initial observation by "+j.Task.Role) {
			t.Fatal("worker lost own reading")
		}
	}
	const fact = "Measured 6 successful returns from 12 trials"
	done := make(chan error, 2)
	for i, j := range jobs {
		go func() {
			line := fact
			if i == 1 {
				line = "“MEASURED  6 successful returns from 12 trials.”"
			}
			done <- s.Complete(t.Context(), j, Outcome{Action: Action{Kind: "post", Intent: "finding", Text: line}})
		}()
	}
	for range jobs {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	posts := func() []Post {
		t.Helper()
		var out []Post
		mustWrite(t, s, p, func(tx *Tx) error {
			page, err := tx.Forum(ForumQuery{Thread: thread})
			if err == nil {
				out = page.Discussion.Posts
			}
			return err
		})
		return out
	}
	team := posts()
	if len(team) != 1 || team[0].Intent != "finding" || !copiedClaim(team[0].Text, fact) {
		t.Fatal("duplicate observation", team)
	}
	source := team[0]
	for _, j := range two() {
		in := readInput(j)
		if !j.Task.ObservedFirst || j.Task.FollowedUp || in.FirstObservation || !slices.Contains(in.Direct, source.ID) || len(in.Messages) < 1 || len(in.Artifacts) != 2 {
			t.Fatal("expected shared context after observation", in)
		}
		prefix := strings.Index(source.Text, " 6")
		if prefix < 1 {
			t.Fatal("bad prefix")
		}
		j.Request = &ModelRequest{Bytes: 340, Digest: Digest([]byte(j.Task.Attempt)), Forum: []PostRange{{ID: source.ID, Bytes: prefix, Total: len(source.Text)}}}
		if _, err := s.CheckIn(t.Context(), []Job{j}); err != nil {
			t.Fatal(err)
		}
		a := Action{Kind: "post", Intent: "challenge", Post: source.ID, Text: source.Text[:prefix] + ExcerptSuffix}
		if j.Task.ID == source.Author {
			mustWrite(t, s, p, func(tx *Tx) error {
				if _, err := tx.agentCitation(j.Mission, j.Task, a); !errors.Is(err, ErrDenied) {
					t.Fatal("self challenge", err)
				}
				return nil
			})
			a = Action{Kind: "report", Text: "This small sample cannot establish impact."}
		}
		complete(t, s, j, a, 0)
	}
	if len(posts()) != 1 {
		t.Fatal("copied excerpt created a challenge")
	}
	n := 0
	for _, e := range inspect(t, s, p, id).Events {
		if e.Kind == "forum.repetition" {
			n++
			if strings.Contains(e.Detail, "Measured") {
				t.Fatal("stored duplicate content")
			}
		}
	}
	if n != 2 {
		t.Fatal("missing repetition receipt", n)
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		_, err := tx.Post(thread, NewPost{Intent: "challenge", Text: fact + "?", References: []string{source.ID}})
		if !errors.Is(err, ErrInvalid) {
			t.Fatal("human repetition", err)
		}
		q, err := tx.Claim(ClaimQuery{Post: source.ID})
		if err != nil || len(q.Objections) > 0 || q.Limited {
			t.Fatal("spurious objection", q, err)
		}
		return nil
	})
	j, err := s.Claim(t.Context(), p.Scope, devicePrice)
	if err != nil || !j.Task.FollowedUp || j.Task.Failures != 0 {
		t.Fatal("repeat should not cause retries", err)
	}
}
