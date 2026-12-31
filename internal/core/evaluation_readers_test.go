package core

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/capacity"
)

func readerFixture(t *testing.T) (*Store, Principal, NewMission, Pricing) {
	t.Helper()
	d := deployment()
	q := Quote{Account: "private-reader-one", Provider: "openai/brief", MaxCost: 50, Tokens: 512, RequestsPerMinute: 4, TokensPerMinute: 4096, Concurrent: 2}
	v := q
	v.Account = "private-reader-two"
	v.Provider = "anthropic/review"
	v.MaxCost = 87
	d.Prices = map[string]Quote{"lead": q, "reviewer": v, "analyst": q}
	s := install(t, database(t), d, false)
	p := Principal{d.Scope, "admin"}
	in := choiceFixture(t, s, p)
	in.Binding = d.Binding
	in.ChoiceBinding = d.Binding
	in.AccountReadings = true
	in.Budget = 137
	in.Measurement = &capacity.Request{Target: 1, Seconds: 10}
	price := func(scope Scope, m Mission, x Task) (Quote, error) {
		if scope != p.Scope {
			return Quote{}, ErrDenied
		}
		if r, ok := m.AccountReader(x); ok {
			return d.Prices[r.Role], nil
		}
		return m.CorpusQuote(x)
	}
	return s, p, in, price
}

func readerPreview(t *testing.T, s *Store, p Principal, in NewMission) LaunchPreview {
	t.Helper()
	var v LaunchPreview
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		var err error
		v, err = tx.PreviewLaunch(in)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return v
}
func readerClaim(t *testing.T, s *Store, p Principal, price Pricing) Job {
	t.Helper()
	jobs, err := s.ClaimBatchFor(t.Context(), p.Scope, price, 1, NonDeviceTasks)
	if err != nil || len(jobs) != 1 {
		t.Fatal("reader assignment", len(jobs), err)
	}
	return jobs[0]
}
func readerLaunch(t *testing.T, s *Store, p Principal, in NewMission) string {
	t.Helper()
	var id string
	in.PreviewID = readerPreview(t, s, p, in).ID
	mustWrite(t, s, p, func(tx *Tx) error { r, err := tx.Create(in); id = r.ID; return err })
	return id
}

func TestAccountReadings(t *testing.T) {
	s, p, in, price := readerFixture(t)
	ctx := t.Context()
	v := readerPreview(t, s, p, in)
	wire, _ := json.Marshal(v)
	if v.ReadingReserve != 137 || v.LeadReserve != 50 || v.Files != 0 || len(v.Readings) != 2 || len(v.Routes) != 2 || v.Routes[0].Pool == v.Routes[1].Pool ||
		strings.Contains(string(wire), "private-reader") || strings.Contains(string(wire), in.Binding) {
		t.Fatalf("bad preview %s", wire)
	}
	in.PreviewID = v.ID
	for _, change := range []func(*NewMission){
		func(r *NewMission) { r.Budget = 136 },
		func(r *NewMission) { r.Budget = 138 },
		func(r *NewMission) { r.PreviewID = "" },
		func(r *NewMission) { r.Goal += "." },
		func(r *NewMission) { r.AccountReadings = false },
		func(r *NewMission) { r.Measurement = nil },
		func(r *NewMission) { r.ChoiceBinding = Digest([]byte("other")) },
		func(r *NewMission) { r.EvaluationOffers[1].Description = "New scope" },
		func(r *NewMission) { slices.Reverse(r.EvaluationOffers) },
	} {
		n := in
		n.EvaluationOffers = slices.Clone(in.EvaluationOffers)
		change(&n)
		if err := s.Write(ctx, p, func(tx *Tx) error { _, err := tx.Create(n); return err }); err == nil {
			t.Fatal("changed preview accepted")
		}
	}
	in.PreviewID = ""
	low := in
	low.Budget = 136
	if err := s.View(ctx, p, func(tx *Tx) error { _, err := tx.PreviewLaunch(low); return err }); err == nil {
		t.Fatal("underfunded reading plan")
	}
	id := readerLaunch(t, s, p, in)
	if jobs, err := s.ClaimBatchFor(ctx, p.Scope, price, 1, OnDeviceTasks); !errors.Is(err, ErrIdle) || len(jobs) != 0 {
		t.Fatal("device picker found paid work", err)
	}
	var first string
	for i, provider := range []string{"openai/brief", "anthropic/review"} {
		j := readerClaim(t, s, p, price)
		m := j.Mission
		if !m.ChoosingOnAccount() || m.EvaluationChoice.Allocated != i+1 || m.DeviceTurns != 0 || m.PreviewID != v.ID ||
			m.Corpus != nil || j.Task.Provider != provider || j.Reservation != v.Routes[i].Price || m.Held != j.Reservation || m.Spent != int64(10*i) ||
			j.Snapshot.ID != "" || j.Checks != nil || j.Matrix != nil || j.Task.Grant.Read || j.Task.Grant.Forum {
			t.Fatal("unexpected reader state", i, j.Task.Provider, m.State, m.Result)
		}
		q, err := price(p.Scope, m, j.Task)
		if err != nil || !m.AcceptReaderQuote(j.Task, q) {
			t.Fatal("reader price", err)
		}
		q.Account = "other"
		if m.AcceptReaderQuote(j.Task, q) || executionQuoteAllowed(m, j.Task, q) || executionQuoteAllowed(m, j.Task, DeviceQuote()) {
			t.Fatal("unreviewed billing route")
		}
		wire, _ := json.Marshal(m)
		if strings.Contains(string(wire), "private-reader") {
			t.Fatal("quota account exposed")
		}
		if i == 0 {
			first = j.Task.Attempt
		} else if m.EvaluationChoice.First == nil || m.EvaluationChoice.First.Attempt != first {
			t.Fatal("lost reading")
		}
		chooseStart(t, s, j)
		out := decisionChoice(in.EvaluationOffers[1].Source)
		out.Charge = 10
		out.Reference = ID("call")
		if err := s.Complete(ctx, j, out); err != nil {
			t.Fatal(err)
		}
		if err := s.Complete(ctx, j, out); !errors.Is(err, ErrStale) {
			t.Fatal("duplicate return", err)
		}
	}
	m := inspect(t, s, p, id).Mission
	if m.Corpus == nil || m.Measurement == nil || m.EvaluationChoice.Selected != 2 || m.Spent != 20 || m.Held != 0 || m.Snapshot != in.EvaluationOffers[1].Source {
		t.Fatal("no selection", m.State, m.Result, m.EvaluationChoice, m.Spent, m.Held)
	}
	if err := s.View(ctx, p, func(tx *Tx) error {
		active, err := tx.PlannedActivity(m)
		if err != nil {
			return err
		}
		w := active.Summary.Window
		digest := m.EvaluationChoice.Digest
		if !m.MatchesChoice(digest, w) {
			t.Fatal("lost proof of reviewed accounts")
		}
		for _, change := range []func(*Mission){
			func(sub *Mission) { sub.PreviewID = Digest([]byte("other")) },
			func(sub *Mission) { sub.Budget++ },
			func(sub *Mission) { sub.EvaluationChoice.Readers[1].Price++ },
			func(sub *Mission) { sub.EvaluationChoice.Readers[0].Provider = "openai/alternate" },
			func(sub *Mission) { sub.EvaluationChoice.Allocated = 1 },
			func(sub *Mission) { sub.EvaluationChoice.Readers = nil },
		} {
			sub, choice := m, *m.EvaluationChoice
			choice.Readers = slices.Clone(choice.Readers)
			sub.EvaluationChoice = &choice
			change(&sub)
			if sub.MatchesChoice(digest, w) {
				t.Fatal("altered reading plan accepted")
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	jobs, grades := evaluationWorkers(t, s, p, 4)
	for _, j := range jobs {
		if j.Reservation != 0 || j.Mission.EvaluationChoice != nil {
			t.Fatal("reader metadata or cost leaked to checker")
		}
	}
	if err := s.CompleteGrades(ctx, jobs, grades); err != nil {
		t.Fatal(err)
	}
	evaluationLead(t, s, p, "reduce")
	m = inspect(t, s, p, id).Mission
	if m.State != "delivered" || m.Tally == nil || m.Tally.Cases != 16 || m.DeviceTurns != 0 || m.Spent != 20 || m.Held != 0 {
		t.Fatal("settlement", m.State, m.Tally, m.Spent, m.Held)
	}
}

func TestAccountReadingsStops(t *testing.T) {
	for _, scenario := range []string{"decline", "disagree", "invalid", "throttle", "missing", "expired", "paused", "unpriced", "full"} {
		t.Run(scenario, func(t *testing.T) {
			s, p, in, price := readerFixture(t)
			ctx := t.Context()
			id := readerLaunch(t, s, p, in)
			if scenario == "unpriced" {
				if _, err := s.Claim(ctx, p.Scope, evaluationPrice); !errors.Is(err, ErrIdle) {
					t.Fatal(err)
				}
				d := inspect(t, s, p, id)
				if d.Mission.State != "blocked" || d.Mission.Held != 0 || len(d.Expenses) != 0 {
					t.Fatal("route fallback")
				}
				return
			}
			command := func(action string) error {
				return s.Write(ctx, p, func(tx *Tx) error {
					m, err := tx.Mission(id)
					if err != nil {
						return err
					}
					_, err = tx.CommandMission(id, Control{Action: action, Revision: m.Revision, Generation: m.Generation})
					return err
				})
			}
			j := readerClaim(t, s, p, price)
			chooseStart(t, s, j)
			out := decisionChoice(in.EvaluationOffers[1].Source)
			out.Charge = 10
			out.Reference = ID("call")
			spent, held, state := int64(10), int64(0), "blocked"
			switch scenario {
			case "decline":
				out.Action.Selection = "none"
			case "disagree", "full":
				if scenario == "full" {
					out.Charge = 50
				}
				if err := s.Complete(ctx, j, out); err != nil {
					t.Fatal(err)
				}
				m := inspect(t, s, p, id).Mission
				if m.Corpus != nil || m.Snapshot != "" || m.EvaluationChoice.First == nil {
					t.Fatal("one vote started work")
				}
				j = readerClaim(t, s, p, price)
				chooseStart(t, s, j)
				out.Reference = ID("call")
				if scenario == "full" {
					out.Charge = 87
					spent = 137
					state = "running"
				} else {
					out.Action.Selection = in.EvaluationOffers[0].Source
					spent += 10
				}
			case "invalid":
				out.Failure = "Reader rejected the response"
				out.Action = Action{}
			case "throttle":
				out = Outcome{Failure: "billing", Throttle: &Throttle{Delay: time.Minute, Billing: true}}
				spent = 0
			case "missing", "expired":
				out = Outcome{Uncertain: true}
				state, spent, held = "paused", 0, 50
			case "paused":
				if err := command("pause"); err != nil {
					t.Fatal(err)
				}
				state = "paused"
			}
			if scenario == "expired" {
				mustWrite(t, s, p, func(tx *Tx) error {
					var x Task
					if !tx.get("tasks", j.Task.ID, &x) {
						t.Fatal("task")
					}
					x.Until = tx.Now.Add(-time.Millisecond)
					tx.putTask(&x)
					m, err := tx.Mission(id)
					if err != nil {
						return err
					}
					tx.expire(&m)
					return tx.failure
				})
			} else if err := s.Complete(ctx, j, out); scenario == "paused" && !errors.Is(err, ErrStale) || scenario != "paused" && err != nil {
				t.Fatal("return", err)
			}
			d := inspect(t, s, p, id)
			m := d.Mission
			if m.State != state || m.Spent != spent || m.Held != held || m.DeviceTurns != 0 {
				t.Fatal("unexpected state", m.State, m.Result, m.Spent, m.Held)
			}
			if scenario == "full" {
				if m.Corpus == nil {
					t.Fatal("missing corpus")
				}
				if err := command("pause"); err != nil {
					t.Fatal(err)
				}
				if err := command("resume"); err != nil {
					t.Fatal("free checker must still run after exact spend", err)
				}
				jobs, _ := evaluationWorkers(t, s, p, 4)
				if len(jobs) != 4 {
					t.Fatal("checker team missing")
				}
				return
			}
			if m.Corpus != nil || m.Snapshot != "" || m.Measurement != nil {
				t.Fatal("unexpected checker launch")
			}
			if scenario == "throttle" && len(readNotices(t, s, p)) != 1 {
				t.Fatal("missing account review")
			}
			if scenario == "disagree" && m.EvaluationChoice.Disagreement != 1 {
				t.Fatal("missing disagreement")
			}
			if err := command("resume"); err == nil {
				t.Fatal("a reservation was reused")
			}
			if _, err := s.Claim(ctx, p.Scope, price); !errors.Is(err, ErrIdle) {
				t.Fatal("extra reader", err)
			}
		})
	}
}
