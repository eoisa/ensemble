package core

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// Use ordinary custody of a request and two different agent attempts.
// The Go fixtures stub the model responses and the guest's return only.
// TestIndependentCounts also runs both guests and both model adapters.
func checkDispatch(t *testing.T, s *Store, j Job, edit func(*ModelRequest)) Job {
	t.Helper()
	r := ModelRequest{Digest: Digest([]byte(j.Task.Attempt)), Bytes: 8000, Forum: []PostRange{}}
	for _, f := range j.ToolFacts() {
		r.Tools = append(r.Tools, f.Receipt())
	}
	for _, p := range j.Posts {
		r.Forum = append(r.Forum, PostRange{ID: p.ID, Total: len(p.Text), Bytes: len(p.Text)})
	}
	if edit != nil {
		edit(&r)
	}
	j.Request = &r
	if _, err := s.CheckIn(t.Context(), []Job{j}); err != nil {
		t.Fatal(err)
	}
	return j
}

func firstCounts(t *testing.T, s *Store, p Principal) Job {
	t.Helper()
	grantTool(t, s, p)
	lead := toolNext(t, s, p)
	complete(t, s, lead, Action{Kind: "invoke", Tool: "activation"}, 0)
	task := toolNext(t, s, p)
	if err := s.Complete(t.Context(), task, toolAnswer(task)); err != nil {
		t.Fatal(err)
	}
	j := toolNext(t, s, p)
	if len(j.RequestableCounts()) != 1 {
		t.Fatal("missing count option", j.Task.Role, j.Task.Grant, j.Mission.Tools)
	}
	return j
}

func postCheck(t *testing.T, s *Store, p Principal) Post {
	t.Helper()
	j := checkDispatch(t, s, firstCounts(t, s, p), nil)
	artifact := j.RequestableCounts()[0]
	complete(t, s, j, Action{Kind: "request_check", Artifact: artifact}, 0)
	var post Post
	mustWrite(t, s, p, func(tx *Tx) error {
		m, err := tx.Mission(j.Mission.ID)
		if err != nil {
			return err
		}
		if c := m.CrossCheck; c == nil || c.State != "proposed" || !tx.get("posts", c.Post, &post) || post.CheckRequest == nil ||
			post.AllowAgents || post.CheckRequest.Artifact != artifact || post.AgentSnapshot != m.Snapshot || post.Route != "local" ||
			strings.Contains(post.Text, "210") || strings.Contains(post.Text, "260") {
			t.Fatal("draft wrong", post, m.State, m.Result, c)
		}
		if _, err := tx.Promote(post.ID, "Review the independent counts."); err == nil {
			t.Fatal("released while the work was in progress")
		}
		return tx.failure
	})
	final := toolNext(t, s, p)
	if len(final.RequestableCounts()) != 0 || len(final.Posts) != 1 || final.CanRepeat(final.Posts[0]) {
		t.Fatal("duplicate or self referral")
	}
	complete(t, s, final, Action{Kind: "deliver", Text: "Counted both cohorts."}, 0)
	if d := inspect(t, s, p, j.Mission.ID); d.Mission.State != "delivered" {
		t.Fatal(d.Mission.State, d.Mission.Result)
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		if _, err := tx.Promote(post.ID, "Repeat these counts on a separately authorized team."); err != nil {
			return err
		}
		if !tx.get("posts", post.ID, &post) || !post.AllowAgents {
			t.Fatal("missing reviewed request")
		}
		return tx.failure
	})
	if _, err := s.Claim(t.Context(), p.Scope, toolPricing); !errors.Is(err, ErrIdle) {
		t.Fatal("post started unsponsored work", err)
	}
	return post
}

func receivingLead(t *testing.T, s *Store, p Principal, post Post, mutate func(*NewMission)) Job {
	t.Helper()
	spec := toolSpec()
	in := NewMission{Goal: "Check cohort counts independently.", LocalModel: DeviceModel, Binding: "offline", Tools: []ToolSpec{spec}, ToolIDs: []string{spec.Digest()}, Forum: true, Follow: []string{post.Thread}}
	if mutate != nil {
		mutate(&in)
	}
	mustWrite(t, s, p, func(tx *Tx) error { _, err := tx.Create(in); return err })
	return toolNext(t, s, p)
}

func TestIndependentRun(t *testing.T) {
	for _, result := range []string{"agreed", "different", "held", "disputed"} {
		t.Run(result, func(t *testing.T) {
			s := database(t)
			p := seed(t, s)
			post := postCheck(t, s, p)
			lead := receivingLead(t, s, p, post, nil)
			if len(lead.Posts) != 1 || !lead.CanRepeat(lead.Posts[0]) {
				t.Fatal("missing reviewed request", lead.Mission.State, lead.Posts)
			}
			lead = checkDispatch(t, s, lead, nil)
			complete(t, s, lead, Action{Kind: "repeat_check", Post: post.ID}, 0)
			child := toolNext(t, s, p)
			c := child.Mission.CrossCheck
			if c == nil || c.State != "scheduled" || c.Post != post.ID || child.Task.Role != "tool" || child.Task.Parent != lead.Task.ID || child.Task.Mission == post.Mission || child.Task.Tool != post.CheckRequest.Tool ||
				len(child.Posts) > 0 || len(child.Messages) > 0 || child.Task.Grant.Read || child.Reservation != 0 || child.Mission.Tools[0].Attempts != 1 {
				t.Fatal("wrong delegated authority", c, child.Task)
			}
			if _, err := s.CheckIn(t.Context(), []Job{child}); err != nil {
				t.Fatal(err)
			}
			out := toolAnswer(child)
			if result == "held" || result == "disputed" {
				mustWrite(t, s, p, func(tx *Tx) error {
					if result == "held" {
						_, err := tx.Hold(post.ID, "Review original measurement.")
						return err
					}
					_, err := tx.Post(post.Thread, NewPost{Intent: "challenge", Text: "Are the cohorts using the same denominator?", References: []string{post.ID}})
					return err
				})
				if err := s.Renew(t.Context(), child); !errors.Is(err, ErrStale) {
					t.Fatal("withdrawn authority renewed", err)
				}
				if err := s.Complete(t.Context(), child, out); !errors.Is(err, ErrStale) {
					t.Fatal("withdrawn result accepted", err)
				}
				if _, err := s.Claim(t.Context(), p.Scope, toolPricing); !errors.Is(err, ErrIdle) {
					t.Fatal("issued another call", err)
				}
				m := inspect(t, s, p, child.Mission.ID).Mission
				if m.State == "running" || m.Tools[0].Result != "" {
					t.Fatal("consumer still active", m.State)
				}
				return
			}
			if result == "different" {
				out.Tool.Values[0]++
			}
			if err := s.Complete(t.Context(), child, out); err != nil {
				t.Fatal(err)
			}
			mid := child.Mission.ID
			d := inspect(t, s, p, mid)
			c = d.Mission.CrossCheck
			if c == nil || c.State != result || c.Origin != post.Mission || c.Original == c.Result || c.Original != post.CheckRequest.Artifact || c.Result != d.Mission.Tools[0].Result || c.Result == "" {
				t.Fatal("comparison lost", c)
			}
			checkReply(t, s, p, post, []CheckReply{{Mission: mid, State: d.Mission.State, Revision: 1, Outcome: result}})
			answer := questionAnswer(t, s, p, mid, Question{Revision: 1, Text: "Did the repeated counts agree?"})
			if !strings.Contains(answer.Text, c.explanation()) || !slices.Contains(answer.Evidence, c.Result) {
				t.Fatal("missing audit result", answer)
			}
			if result == "different" {
				if d.Mission.State != "blocked" {
					t.Fatal("reported inconsistent results", d.Mission.State)
				}
				if err := s.Write(t.Context(), p, func(tx *Tx) error {
					_, err := tx.CommandMission(mid, Control{Action: "resume", Revision: 1, Generation: d.Mission.Generation})
					return err
				}); err == nil {
					t.Fatal("bypassed disagreement")
				}
				runCommand(t, s, p, mid, Control{Action: "steer", Text: "Diagnose the disagreement on a clean revision."})
				checkReply(t, s, p, post, nil)
				fresh := toolNext(t, s, p)
				if fresh.CanRepeat(post) || len(fresh.RequestableCounts()) != 0 || fresh.Mission.CrossCheck == nil || fresh.Mission.CrossCheck.Original != "" {
					t.Fatal("retained referral or refreshed allowance")
				}
				return
			}
			final := toolNext(t, s, p)
			if len(final.RequestableCounts()) != 0 || final.CanRepeat(post) {
				t.Fatal("circular referral offered")
			}
			complete(t, s, final, Action{Kind: "deliver", Text: "Counts repeated."}, 0)
			if m := inspect(t, s, p, mid).Mission; m.State != "delivered" {
				t.Fatal("consumer blocked", m.Result)
			}
		})
	}
}

func TestIndependentConsent(t *testing.T) {
	for _, scenario := range []string{"no sender receipt", "unseen counts", "extra field", "no follower receipt", "short excerpt", "wrong invocation", "recent feed", "no tool", "different tool", "no role", "mistyped post", "ordinary post", "pending challenge", "another customer"} {
		t.Run(scenario, func(t *testing.T) {
			s := database(t)
			p := seed(t, s)
			switch scenario {
			case "no sender receipt", "unseen counts", "extra field":
				j := firstCounts(t, s, p)
				a := Action{Kind: "request_check", Artifact: j.RequestableCounts()[0]}
				if scenario != "no sender receipt" {
					j = checkDispatch(t, s, j, func(r *ModelRequest) {
						if scenario == "unseen counts" {
							r.Tools = nil
						}
					})
				}
				if scenario == "extra field" {
					a.Text = "Substitute a different request"
				}
				complete(t, s, j, a, 0)
				d := inspect(t, s, p, j.Mission.ID)
				if d.Mission.CrossCheck != nil || len(d.Tasks) != 2 || d.Mission.State == "delivered" {
					t.Fatal("unapproved request")
				}
				return
			}
			post := postCheck(t, s, p)
			if scenario == "another customer" {
				peer := seed(t, s)
				if err := s.Write(t.Context(), peer, func(tx *Tx) error {
					if _, ok := tx.originalCounts(post); ok {
						t.Fatal("cross-tenant source")
					}
					_, err := tx.Create(NewMission{Goal: "Attempt a cross-workspace follow.", Forum: true, Follow: []string{post.Thread}})
					return err
				}); !errors.Is(err, ErrMissing) {
					t.Fatal("foreign subscription", err)
				}
				return
			}
			if scenario == "ordinary post" || scenario == "pending challenge" {
				mustWrite(t, s, p, func(tx *Tx) error {
					in := NewPost{AllowAgents: true, Route: post.Route, Intent: "proposal", Text: post.Text, AgentSnapshot: post.AgentSnapshot}
					if scenario == "pending challenge" {
						in = NewPost{Intent: "challenge", Text: "Was the same time range used?", References: []string{post.ID}}
					}
					r, err := tx.Post(post.Thread, in)
					if err == nil && scenario == "ordinary post" {
						post.ID = r.ID
					}
					return err
				})
			}
			lead := receivingLead(t, s, p, post, func(in *NewMission) {
				switch scenario {
				case "recent feed":
					in.Follow = nil
				case "no tool":
					in.Tools = nil
					in.ToolIDs = nil
				case "different tool":
					in.Tools[0].Module = Digest([]byte("other"))
					in.ToolIDs[0] = in.Tools[0].Digest()
				case "no role":
					in.Tools[0].Roles = []string{"analyst"}
					in.ToolIDs[0] = in.Tools[0].Digest()
				}
			})
			if scenario != "no follower receipt" {
				lead = checkDispatch(t, s, lead, func(r *ModelRequest) {
					if scenario == "short excerpt" {
						r.Forum[0].Bytes--
					}
				})
			}
			a := Action{Kind: "repeat_check", Post: post.ID}
			if scenario == "wrong invocation" {
				a.Tool = "activation"
			}
			if scenario == "mistyped post" {
				a.Post = ID("post")
			}
			complete(t, s, lead, a, 0)
			d := inspect(t, s, p, lead.Mission.ID)
			if d.Mission.CrossCheck != nil || len(d.Tasks) != 1 || d.Mission.Held != 0 || slices.ContainsFunc(d.Mission.Tools, func(g ToolGrant) bool { return g.Task != "" || g.Attempts != 0 }) {
				t.Fatal("unauthorized assignment", d.Mission.CrossCheck, d.Mission.State)
			}
		})
	}
}

func TestFocusedRun(t *testing.T) {
	for _, scenario := range []string{"agreed", "different", "block", "alert", "invalid"} {
		t.Run(scenario, func(t *testing.T) {
			s := database(t)
			p := seed(t, s)
			post := postCheck(t, s, p)
			spec := toolSpec()
			in := NewMission{LocalModel: DeviceModel, Binding: "offline", Tools: []ToolSpec{spec}, ToolIDs: []string{spec.Digest()}, Forum: true, Deliverable: "report", RepeatPost: post.ID}
			if scenario == "invalid" {
				bad := []func(*NewMission){
					func(v *NewMission) { v.Goal = "Do more than count." },
					func(v *NewMission) { v.Deliverable = "change" },
					func(v *NewMission) { v.Follow = []string{post.Thread} },
					func(v *NewMission) { v.TeamOnly = true },
					func(v *NewMission) { v.Forum = false },
					func(v *NewMission) { v.Publish = true },
					func(v *NewMission) { v.RepeatPost = ID("post") },
					func(v *NewMission) { v.Tools = nil; v.ToolIDs = nil },
					func(v *NewMission) {
						g := spec
						g.Purpose = "Other program"
						v.Tools = []ToolSpec{g}
						v.ToolIDs = []string{g.Digest()}
					},
				}
				for i, mutate := range bad {
					v := in
					mutate(&v)
					if err := s.Write(t.Context(), p, func(tx *Tx) error { _, err := tx.Create(v); return err }); err == nil {
						t.Fatal("unexpected consent", i)
					}
				}
				return
			}
			mustWrite(t, s, p, func(tx *Tx) error {
				for i := range 6 {
					if _, err := tx.Post(post.Thread, NewPost{AllowAgents: true, Intent: "finding", Text: "Later unrelated observation " + strings.Repeat("x", i+1)}); err != nil {
						return err
					}
				}
				_, err := tx.Create(in)
				return err
			})
			lead := toolNext(t, s, p)
			mid := lead.Mission.ID
			if len(lead.Posts) != 1 || lead.Posts[0].ID != post.ID || !lead.CanRepeat(lead.Posts[0]) || lead.Mission.Slots != 1 || lead.Mission.Goal != RepeatGoal {
				t.Fatal("wrong selection", lead.Mission.State, lead.Posts)
			}
			if err := s.Write(t.Context(), p, func(tx *Tx) error {
				_, err := tx.CommandMission(mid, Control{Action: "steer", Text: "Convert this check into ordinary work.", Revision: 1, Generation: 1})
				return err
			}); err == nil {
				t.Fatal("rewrote check")
			}
			lead = checkDispatch(t, s, lead, nil)
			for _, a := range []Action{
				{Kind: "invoke", Tool: spec.Key}, {Kind: "deliver", Text: "Done"}, {Kind: "fork"}, {Kind: "repeat_check", Post: ID("post")},
				{Kind: "block", Text: "Concern", Tool: spec.Key}, {Kind: "alert", Post: post.ID, Category: "privacy", Text: "extra"},
			} {
				if err := s.Write(t.Context(), p, func(tx *Tx) error { m, x := lead.Mission, lead.Task; return tx.apply(&m, &x, Outcome{Action: a}) }); !errors.Is(err, ErrDenied) {
					t.Fatal("unapproved action", a, err)
				}
			}
			if scenario == "alert" || scenario == "block" {
				a := Action{Kind: "block", Text: "Insufficient context"}
				if scenario == "alert" {
					a = Action{Kind: "alert", Post: post.ID, Category: "accuracy"}
				}
				complete(t, s, lead, a, 0)
				if d := inspect(t, s, p, mid); d.Mission.State != "blocked" || d.Mission.Tools[0].Attempts > 0 || d.Mission.CrossCheck != nil {
					t.Fatal("decline was ignored", d.Mission.State)
				}
				return
			}
			complete(t, s, lead, Action{Kind: "repeat_check", Post: post.ID}, 0)
			child := toolNext(t, s, p)
			out := toolAnswer(child)
			if scenario == "different" {
				out.Tool.Values[0]++
			}
			if err := s.Complete(t.Context(), child, out); err != nil {
				t.Fatal(err)
			}
			d := inspect(t, s, p, mid)
			m := d.Mission
			if m.CrossCheck == nil || m.CrossCheck.State != scenario || m.DeviceTurns != 1 || m.Held != 0 || len(d.Effects) != 0 || len(d.Tasks) != 2 {
				t.Fatal("unexpected comparison", m.State, m.Result, m.DeviceTurns, m.CrossCheck, d.Counts)
			}
			if scenario == "different" {
				if m.State != "blocked" {
					t.Fatal("disagreement delivered")
				}
				return
			}
			if m.State != "delivered" || d.Counts.Accepted != 2 || !strings.Contains(m.Result, "identical counts") || !strings.Contains(m.Result, "direct=") {
				t.Fatal("missing host report", m.State, m.Result, d.Counts)
			}
			if _, err := s.Claim(t.Context(), p.Scope, toolPricing); !errors.Is(err, ErrIdle) {
				t.Fatal("extra model turn", err)
			}
			if err := s.View(t.Context(), p, func(tx *Tx) error {
				rows, err := tx.ToolAudits(m)
				if err == nil && (len(rows) != 1 || rows[0].Requests != 0 || rows[0].CrossCheck == nil || rows[0].CrossCheck.Original != post.CheckRequest.Artifact) {
					t.Fatal("missing private comparison", rows)
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
			checkReply(t, s, p, post, []CheckReply{{Mission: mid, Revision: 1, State: "delivered", Outcome: "agreed"}})
			mustWrite(t, s, p, func(tx *Tx) error {
				_, err := tx.Hold(post.ID, "Withdraw the shared request after delivery.")
				return err
			})
			if d := inspect(t, s, p, mid); d.Mission.CrossCheck != nil || d.Mission.RepeatPost != "" || d.Mission.Withheld != 1 || len(d.Artifacts) > 0 {
				t.Fatal("receiver still visible after hold")
			}
			// The sender also read its own proposal on its final turn.
			// Withdrawal removes that evidence as well as the receiver's.
			if err := s.View(t.Context(), p, func(tx *Tx) error {
				for _, id := range []string{post.Mission, mid} {
					m, err := tx.Mission(id)
					if err != nil {
						return err
					}
					rows, err := tx.ToolAudits(m)
					if !errors.Is(err, ErrMissing) || rows != nil || m.Withheld != m.Revision {
						t.Fatal("withdrawn comparison remained readable", id, rows, err)
					}
				}
				return tx.failure
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func checkReply(t *testing.T, s *Store, p Principal, post Post, want []CheckReply) {
	t.Helper()
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		m, err := tx.Mission(post.Mission)
		if err != nil {
			return err
		}
		rows, err := tx.ToolAudits(m)
		if err != nil {
			return err
		}
		if len(rows) != 1 || rows[0].MoreChecks || !slices.Equal(rows[0].Replies, want) {
			t.Fatalf("bad replies %+v want %+v", rows, want)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRequiredRequest(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	spec := toolSpec()
	in := NewMission{Goal: "Report the activation counts.", LocalModel: DeviceModel, Binding: "offline", Tools: []ToolSpec{spec}, ToolIDs: []string{spec.Digest()}, Forum: true, TeamOnly: true, Deliverable: "report", RequireCheck: true}
	for _, change := range []func(*NewMission){
		func(v *NewMission) { v.Tools = nil; v.ToolIDs = nil },
		func(v *NewMission) { v.Publish = true },
		func(v *NewMission) { v.TeamOnly = false },
		func(v *NewMission) { v.Forum = false },
		func(v *NewMission) { v.RepeatPost = "post_either" },
		func(v *NewMission) { v.Deliverable = "change" },
		func(v *NewMission) {
			g := spec
			g.Roles = []string{"analyst"}
			v.Tools = []ToolSpec{g}
			v.ToolIDs = []string{g.Digest()}
		},
	} {
		v := in
		change(&v)
		if err := s.Write(t.Context(), p, func(tx *Tx) error { _, err := tx.Create(v); return err }); err == nil {
			t.Fatal("unreviewed context allowed")
		}
	}
	start := func() Job {
		mustWrite(t, s, p, func(tx *Tx) error { _, err := tx.Create(in); return err })
		return checkDispatch(t, s, toolNext(t, s, p), nil)
	}
	reject := func(j Job, actions ...Action) {
		for _, a := range actions {
			if err := s.Write(t.Context(), p, func(tx *Tx) error { m, x := j.Mission, j.Task; return tx.apply(&m, &x, Outcome{Action: a}) }); !errors.Is(err, ErrDenied) {
				t.Fatal("unapproved action", a, err)
			}
		}
	}
	finish := Action{Kind: "deliver", Text: "I have already verified the report."}
	attempt := start()
	if a := attempt.Mission.RequiredCheckAction(); a.Kind != "invoke" || a.Tool != "activation" {
		t.Fatal(a)
	}
	reject(attempt, finish, Action{Kind: "request_check", Artifact: "art_fake"}, Action{Kind: "fork"}, Action{Kind: "invoke", Tool: "other"})
	complete(t, s, attempt, Action{Kind: "block", Text: "Unclear unit."}, 0)
	if d := inspect(t, s, p, attempt.Mission.ID); d.Mission.State != "blocked" || d.Mission.Tools[0].Attempts > 0 || d.Mission.CrossCheck != nil {
		t.Fatal("refusal ignored")
	}
	a := start()
	complete(t, s, a, a.Mission.RequiredCheckAction(), 0)
	child := toolNext(t, s, p)
	if err := s.Complete(t.Context(), child, toolAnswer(child)); err != nil {
		t.Fatal(err)
	}
	next := checkDispatch(t, s, toolNext(t, s, p), nil)
	correct := next.Mission.RequiredCheckAction()
	if correct.Kind != "request_check" || correct.Artifact != next.Mission.Tools[0].Result {
		t.Fatal(correct)
	}
	reject(next, finish, Action{Kind: "request_check", Artifact: "art_wrong"}, Action{Kind: "invoke", Tool: "activation"}, Action{Kind: "post", Intent: "proposal", Text: "I requested a check."})
	complete(t, s, next, correct, 0)
	last := toolNext(t, s, p)
	if last.Mission.RequiredCheckAction().Kind != "" || last.Mission.CrossCheck == nil {
		t.Fatal("referral was lost")
	}
	if err := s.Write(t.Context(), p, func(tx *Tx) error {
		_, err := tx.CommandMission(last.Mission.ID, Control{Action: "steer", Text: "Scale the program.", Revision: 1, Generation: 1})
		return err
	}); err == nil {
		t.Fatal("replaced a drafted request")
	}
	complete(t, s, last, Action{Kind: "deliver", Text: "Counted both cohorts."}, 0)
	d := inspect(t, s, p, a.Mission.ID)
	if m := d.Mission; m.State != "delivered" || m.CrossCheck.State != "proposed" || !strings.Contains(m.Result, "direct=") || !strings.Contains(m.Result, "drafted a request") {
		t.Fatal("missing verified attachment", m.State, m.Result, m.CrossCheck)
	}
}
