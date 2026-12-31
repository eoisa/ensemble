package core

import (
	"bytes"
	"errors"
	"slices"
	"testing"

	"github.com/eoisa/isa-harness/internal/capacity"
	"github.com/eoisa/isa-harness/internal/workset"
)

func choiceFixture(t *testing.T, s *Store, p Principal) NewMission {
	t.Helper()
	var b bytes.Buffer
	if err := workset.Example(&b, 4, 4); err != nil {
		t.Fatal(err)
	}
	other, err := workset.Parse(bytes.NewReader(bytes.Replace(b.Bytes(), []byte("Seat availability"), []byte("Seating test"), 1)))
	if err != nil {
		t.Fatal(err)
	}
	in := NewMission{Mode: Evaluation, Binding: "profile", ChoiceBinding: DeviceBinding(Digest([]byte("demo"))), Evaluator: Digest([]byte("checker")), Goal: "Compare the supplied test fixtures"}
	for _, c := range []*workset.Prepared{prepareCorpus(t, 5, 4), other} {
		source := registerCorpus(t, s, p, c)
		in.EvaluationOffers = append(in.EvaluationOffers, EvaluationOffer{Source: source, Digest: c.Manifest().Digest})
	}
	return in
}
func chooseLaunch(t *testing.T, s *Store, p Principal, in NewMission) (string, Job) {
	t.Helper()
	var id string
	mustWrite(t, s, p, func(tx *Tx) error { r, err := tx.Create(in); id = r.ID; return err })
	j, err := s.Claim(t.Context(), p.Scope, evaluationPrice)
	if err != nil || j.Mission.ID != id || !j.Mission.ChoosingEvaluation() || j.Mission.Corpus != nil || j.Mission.Snapshot != "" ||
		len(j.Snapshot.Files)+len(j.Messages)+len(j.Artifacts)+len(j.Children)+len(j.Posts) != 0 || j.Checks != nil || j.Matrix != nil || j.Task.Provider != DeviceQuote().Provider || j.Task.Pack != nil || j.Task.Partition != nil || j.Task.Grant.Read || j.Task.Grant.Forum {
		t.Fatal("wrong selection assignment", err, j.Task.Provider)
	}
	return id, j
}
func chooseStart(t *testing.T, s *Store, j Job) {
	t.Helper()
	prompt := "pick-rule"
	if j.Mission.EvaluationChoice.First != nil {
		prompt = "read-action"
	}
	j.Request = &ModelRequest{Bytes: 140, Digest: Digest([]byte(prompt)), Forum: []PostRange{}}
	if _, err := s.CheckIn(t.Context(), []Job{j}); err != nil {
		t.Fatal(err)
	}
}
func confirmJob(t *testing.T, s *Store, p Principal, j Job, expect int) Job {
	t.Helper()
	second, err := s.Claim(t.Context(), p.Scope, evaluationPrice)
	if err != nil || !second.Mission.ChoosingEvaluation() || second.Mission.Corpus != nil || second.Task.ID != j.Task.ID ||
		second.Task.Attempt == j.Task.Attempt || second.Mission.Snapshot != "" || second.Task.Partition != nil || len(second.Messages) > 0 {
		t.Fatal("second reading not isolated", err, second.Task.Role, second.Mission.State)
	}
	receipt := second.Mission.EvaluationChoice.First
	if receipt == nil || receipt.Attempt != j.Task.Attempt || receipt.Option != expect {
		t.Fatal("lost proposal", receipt)
	}
	return second
}
func decisionChoice(source string) Outcome {
	return Outcome{Action: Action{Kind: "select_evaluation", Selection: source, Text: "Inspect this check first."}, Input: 301, Output: 21, Reference: "device-1"}
}
func TestEvaluationChoice(t *testing.T) {
	a, b := database(t), database(t)
	p := seed(t, a)
	in := choiceFixture(t, a, p)
	for _, change := range []func(*NewMission){
		func(m *NewMission) { m.Mode = Local },
		func(m *NewMission) { m.ChoiceBinding = "" },
		func(m *NewMission) { m.EvaluationOffers[1].Description = "ambiguous\nsummary" },
		func(m *NewMission) { m.Measurement = &capacity.Request{Target: 1, Seconds: 1801} },
		func(m *NewMission) { m.Publish = true }, func(m *NewMission) { m.WaitForOwner = true },
		func(m *NewMission) { m.Forum = true }, func(m *NewMission) { m.Snapshot = m.EvaluationOffers[0].Source },
		func(m *NewMission) { m.LocalModel = DeviceModel }, func(m *NewMission) { m.MatrixID = m.EvaluationOffers[0].Digest },
		func(m *NewMission) { m.EvaluationOffers = m.EvaluationOffers[:1] },
		func(m *NewMission) { m.EvaluationOffers[0].Digest = m.EvaluationOffers[1].Digest },
		func(m *NewMission) { m.EvaluationOffers[0] = m.EvaluationOffers[1] },
		func(m *NewMission) { m.EvaluationOffers[1].Source = ID("missing") },
	} {
		c := in
		c.EvaluationOffers = slices.Clone(in.EvaluationOffers)
		change(&c)
		if err := b.Write(t.Context(), p, func(tx *Tx) error { _, err := tx.Create(c); return err }); err == nil {
			t.Fatal("invalid option set accepted")
		}
	}
	for _, who := range []Principal{seed(t, a), {p.Scope, "sam"}, {p.Scope, "zoe"}, {p.Scope, "bot"}} {
		if err := b.Write(t.Context(), who, func(tx *Tx) error { _, err := tx.Create(in); return err }); err == nil {
			t.Fatal("unauthorized chooser", who)
		}
	}
	id, j := chooseLaunch(t, a, p, in)
	if _, err := a.CheckIn(t.Context(), []Job{j}); !errors.Is(err, ErrInvalid) {
		t.Fatal("unsealed", err)
	}
	altered := j
	c := *j.Mission.EvaluationChoice
	c.Options = slices.Clone(c.Options)
	c.Options[1].Name = "changed"
	altered.Mission.EvaluationChoice = &c
	if _, err := a.CheckIn(t.Context(), []Job{altered}); !errors.Is(err, ErrStale) {
		t.Fatal("replaced choice", err)
	}
	chooseStart(t, a, j)
	selected := in.EvaluationOffers[1]
	out := decisionChoice(selected.Source)
	if err := a.Complete(t.Context(), j, out); err != nil {
		t.Fatal(err)
	}
	if err := a.Complete(t.Context(), j, out); !errors.Is(err, ErrStale) {
		t.Fatal("duplicate", err)
	}
	m := inspect(t, b, p, id).Mission
	if m.Snapshot != "" || m.Corpus != nil || m.EvaluationChoice.Attempt != "" || m.EvaluationChoice.First == nil || m.DeviceTurns != 1 {
		t.Fatal("one vote started work")
	}
	j = confirmJob(t, b, p, j, 2)
	chooseStart(t, b, j)
	if err := b.Complete(t.Context(), j, out); err != nil {
		t.Fatal(err)
	}
	if err := a.Complete(t.Context(), j, out); !errors.Is(err, ErrStale) {
		t.Fatal("duplicate confirmation", err)
	}
	m = inspect(t, a, p, id).Mission
	if m.Snapshot != selected.Source || m.Corpus == nil || m.Corpus.Digest != selected.Digest || m.EvaluationChoice.Selected != 2 || m.EvaluationChoice.Attempt != j.Task.Attempt || m.DeviceTurns != 2 || m.State != "running" {
		t.Fatal("wrong choice", m.State, m.Snapshot, m.EvaluationChoice, m.DeviceTurns)
	}
	jobs, grades := evaluationWorkers(t, b, p, 4)
	for _, job := range jobs {
		if job.Mission.EvaluationChoice != nil || job.Mission.Snapshot != selected.Source {
			t.Fatal("worker received unrelated records")
		}
	}
	if err := b.CompleteGrades(t.Context(), jobs, grades); err != nil {
		t.Fatal(err)
	}
	evaluationLead(t, a, p, "reduce")
	m = inspect(t, b, p, id).Mission
	if m.State != "delivered" || m.Tally == nil || m.Tally.Jobs != 4 || m.Tally.Cases != 16 || m.DeviceTurns != 2 || m.Spent != 0 || m.Held != 0 {
		t.Fatal("incorrect settlement", m.State, m.Tally)
	}
}

func TestEvaluationChoiceStops(t *testing.T) {
	for _, variant := range []string{"decline", "other", "malformed", "unsealed", "pause", "unrelated"} {
		t.Run(variant, func(t *testing.T) {
			a, b := database(t), database(t)
			p := seed(t, a)
			in := choiceFixture(t, a, p)
			id, j := chooseLaunch(t, a, p, in)
			if variant != "unsealed" {
				chooseStart(t, a, j)
			}
			out := decisionChoice(in.EvaluationOffers[0].Source)
			switch variant {
			case "decline":
				out.Action.Selection = "none"
				out.Action.Text = "No listed option covers the request."
			case "other":
				out.Action.Selection = ID("src")
			case "unrelated":
				another := seed(t, a)
				out.Action.Selection = registerCorpus(t, a, another, prepareCorpus(t, 5, 4))
			case "malformed":
				out.Action.Team = []Assignment{{Role: "analyst", Name: "extra", Goal: "make another request"}}
			case "pause":
				runCommand(t, b, p, id, Control{Action: "pause"})
			}
			err := a.Complete(t.Context(), j, out)
			if variant == "pause" {
				if !errors.Is(err, ErrStale) {
					t.Fatal("late lead", err)
				}
			} else if err != nil && !errors.Is(err, ErrStale) {
				t.Fatal(err)
			}
			m := inspect(t, b, p, id).Mission
			if m.Snapshot != "" || m.Corpus != nil || m.Tally != nil || m.EvaluationChoice.Selected != 0 || m.State == "delivered" {
				t.Fatal("selection took effect", m.State, m.Snapshot)
			}
			if err := b.View(t.Context(), p, func(tx *Tx) error {
				if tx.counts(m).Total != 1 {
					t.Fatal("spawned unauthorized evaluations")
				}
				_, err := tx.Activity(m)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if variant == "decline" {
				if m.State != "blocked" || m.EvaluationChoice.Attempt != j.Task.Attempt || m.EvaluationChoice.Reason != out.Action.Text {
					t.Fatal(m.State, m.EvaluationChoice)
				}
				err := a.Write(t.Context(), p, func(tx *Tx) error {
					_, err := tx.CommandMission(id, Control{Action: "resume", Revision: m.Revision, Generation: m.Generation})
					return err
				})
				if !errors.Is(err, ErrDenied) {
					t.Fatal("resumed rejected choice", err)
				}
			}
			if variant == "pause" {
				runCommand(t, b, p, id, Control{Action: "resume"})
				fresh, err := b.Claim(t.Context(), p.Scope, evaluationPrice)
				if err != nil || fresh.Task.Attempt == j.Task.Attempt || fresh.Mission.EvaluationChoice.Digest != m.EvaluationChoice.Digest {
					t.Fatal("failed to restore approved menu", err)
				}
				chooseStart(t, b, fresh)
				if err = b.Complete(t.Context(), fresh, out); err != nil {
					t.Fatal(err)
				}
				fresh = confirmJob(t, a, p, fresh, 1)
				chooseStart(t, a, fresh)
				if err = a.Complete(t.Context(), fresh, out); err != nil {
					t.Fatal(err)
				}
				if got := inspect(t, a, p, id).Mission; got.Snapshot != out.Action.Selection || got.EvaluationChoice.Attempt != fresh.Task.Attempt {
					t.Fatal("wrong selection on resume", got.State)
				}
			}
		})
	}
}

func TestEvaluationChoiceAssignmentFailure(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	in := choiceFixture(t, s, p)
	_, j := chooseLaunch(t, s, p, in)
	chooseStart(t, s, j)
	if err := s.Complete(t.Context(), j, decisionChoice(in.EvaluationOffers[1].Source)); err != nil {
		t.Fatal(err)
	}
	j = confirmJob(t, s, p, j, 2)
	chooseStart(t, s, j)
	// Deny the entire first wave even after a valid sealed selection. A
	// transaction may record this denial. It must not switch to the chosen
	// program, record the decision or leave any children.
	mustWrite(t, s, p, func(tx *Tx) error {
		m, x := j.Mission, j.Task
		x.Grant.Delegate = []string{"coordinator"}
		if !m.validSelector(x) {
			t.Fatal("not a valid selector")
		}
		if err := tx.chooseEvaluation(&m, &x, decisionChoice(in.EvaluationOffers[1].Source)); !errors.Is(err, ErrDenied) {
			t.Fatal(err)
		}
		if !m.ChoosingEvaluation() || m.Snapshot != "" || m.Corpus != nil || m.EvaluationChoice.Selected != 0 || x.Partition != nil || tx.counts(m).Total != 1 {
			t.Fatal("partial selection")
		}
		return tx.failure
	})
}

func TestEvaluationChoiceNeedsMatchingReadings(t *testing.T) {
	for _, variant := range []string{"disagree", "decline", "duplicate-prompt", "revoke-between", "limit"} {
		t.Run(variant, func(t *testing.T) {
			a, b := database(t), database(t)
			p := seed(t, a)
			in := choiceFixture(t, a, p)
			id, original := chooseLaunch(t, a, p, in)
			chooseStart(t, a, original)
			first := decisionChoice(in.EvaluationOffers[1].Source)
			if err := a.Complete(t.Context(), original, first); err != nil {
				t.Fatal(err)
			}
			second := confirmJob(t, b, p, original, 2)
			result := first
			if variant == "duplicate-prompt" {
				second.Request = &ModelRequest{Bytes: 140, Digest: Digest([]byte("pick-rule")), Forum: []PostRange{}}
				if _, err := b.CheckIn(t.Context(), []Job{second}); err != nil {
					t.Fatal(err)
				}
			} else {
				chooseStart(t, b, second)
			}
			switch variant {
			case "disagree":
				result = decisionChoice(in.EvaluationOffers[0].Source)
			case "decline":
				result = decisionChoice("none")
			case "revoke-between", "limit":
				runCommand(t, a, p, id, Control{Action: "pause"})
				if err := b.Complete(t.Context(), second, result); !errors.Is(err, ErrStale) {
					t.Fatal("late second reading", err)
				}
				runCommand(t, a, p, id, Control{Action: "resume"})
				second = confirmJob(t, b, p, original, 2)
				chooseStart(t, b, second)
				if variant == "limit" {
					runCommand(t, a, p, id, Control{Action: "pause"})
					runCommand(t, a, p, id, Control{Action: "resume"})
					if next, _ := b.Claim(t.Context(), p.Scope, evaluationPrice); next.Task.ID != "" {
						t.Fatal("fourth attempt claimed")
					}
				}
			}
			if variant != "limit" {
				if err := b.Complete(t.Context(), second, result); err != nil {
					t.Fatal(err)
				}
			}
			m := inspect(t, a, p, id).Mission
			if variant == "revoke-between" {
				if m.Corpus == nil || m.Snapshot != in.EvaluationOffers[1].Source || m.DeviceTurns != 3 || m.EvaluationChoice.Attempt != second.Task.Attempt {
					t.Fatal("failed to restore a single second reading", m.State, m.DeviceTurns)
				}
				return
			}
			if m.State != "blocked" || m.Corpus != nil || m.Snapshot != "" || m.EvaluationChoice.Selected != 0 || m.EvaluationChoice.First == nil ||
				(variant == "disagree") != (m.EvaluationChoice.Disagreement == 1) || m.DeviceTurns > 3 {
				t.Fatal("invalid confirmation", m.State, m.Snapshot, m.DeviceTurns, m.EvaluationChoice)
			}
			if err := a.View(t.Context(), p, func(tx *Tx) error {
				if tx.counts(m).Total != 1 {
					t.Fatal("unapproved jobs")
				}
				return tx.failure
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
