package providers

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/workset"
)

func evaluationInput(t *testing.T) core.Job {
	t.Helper()
	c := &core.EvaluationChoice{Model: core.DeviceModel, Binding: core.Digest([]byte("device"))}
	for _, name := range []string{"Seat availability", "Waitlist"} {
		c.Options = append(c.Options, core.EvaluationOption{
			Source: "source-do-not-send-" + core.ID("ref"), Name: name, Description: "Summarize how many customers can join.",
			Profile: workset.Profile{Checker: "never-include-checker", Manifest: workset.Manifest{
				Digest: "never-include-digest", Program: "never-include-program", Function: "seats", Path: "never-include-path", Matrix: "never-include-matrix",
				Provenance: "never-include-provenance", Jobs: 10, Cases: 1234,
			}},
		})
	}
	m := core.Mission{Mode: core.Evaluation, Goal: "Inspect seat usage", Revision: 1, EvaluationChoice: c}
	raw, err := json.Marshal([]any{"evaluation-choice-v2", m.Owner, m.Goal, m.Binding, c.Model, c.Binding, c.Options})
	if err != nil {
		t.Fatal(err)
	}
	c.Digest = core.Digest(raw)
	return core.Job{Mission: m, Task: core.Task{Role: "lead", Depth: 1, Grant: core.Grant{Plan: true}, Provider: core.DeviceQuote().Provider}}
}

func TestEvaluationRequestAndResponse(t *testing.T) {
	j := evaluationInput(t)
	b, opts, err := devicePrompt(j)
	if err != nil || len(opts) != 1 {
		t.Fatal("no approved menu", err)
	}
	for _, s := range []string{"never-include", "source-do-not-send", j.Mission.EvaluationChoice.Binding, j.Mission.EvaluationChoice.Digest} {
		if bytes.Contains(b, []byte(s)) {
			t.Fatal("request exposed a protected value")
		}
	}
	for _, s := range []string{"Seat availability", "Waitlist", "Inspect seat usage", "1234", "Summarize how many customers can join.", core.NoEvaluation} {
		if !bytes.Contains(b, []byte(s)) {
			t.Fatal("request missing", s)
		}
	}
	decode := func(text string) core.Outcome {
		ch := deviceChoice{Reason: "stop"}
		ch.Message.Content = text
		return deviceResult(j, deviceReply{Model: core.DeviceModel, ID: "reply", Usage: deviceUsage{200, 28, 228}, Choices: []deviceChoice{ch}}, opts)
	}
	for name, want := range map[string]string{"Seat availability": j.Mission.EvaluationChoice.Options[0].Source, "Waitlist": j.Mission.EvaluationChoice.Options[1].Source, core.NoEvaluation: "none"} {
		out := decode(`{"kind":"select_evaluation","selection":"` + name + `","text":"Check capacity."}`)
		if out.Failure != "" || out.Action.Selection != want || out.Action.Text != "Check capacity." {
			t.Fatal(name, out.Failure, out.Action)
		}
	}
	for _, text := range []string{
		`{"kind":"select_evaluation","selection":"Unknown","text":"Try this."}`,
		`{"kind":"select_evaluation","selection":"Waitlist","text":" "}`,
		`{"kind":"select_evaluation","selection":"Waitlist","text":"x","option":1}`,
		`{"kind":"select_evaluation","selection":"Waitlist","selection":"Seat availability","text":"x"}`,
		`{"kind":"select_evaluation","selection":"Waitlist","text":"` + strings.Repeat("x", 241) + `"}`,
		`{"kind":"select_evaluation","option":1,"text":"x"}`,
		`{"kind":"select_evaluation","selection":"` + j.Mission.EvaluationChoice.Options[0].Source + `","text":"x"}`,
		`{"kind":"patch","text":"x","selection":"Waitlist"}`,
	} {
		if out := decode(text); out.Failure == "" || out.Action.Selection != "" {
			t.Fatal("unexpected action accepted", text)
		}
	}
	for _, change := range []func(*core.Job){
		func(j *core.Job) { j.Mission.EvaluationChoice.Options[0].Description = "Altered" },
		func(j *core.Job) { j.Task.Grant.Read = true },
		func(j *core.Job) { j.Task.Grant.Edit = true },
		func(j *core.Job) { j.Task.Grant.Verify = true },
		func(j *core.Job) { j.Snapshot.Files = map[string]string{"bad": "bad"} },
		func(j *core.Job) { j.Reservation = 1 },
	} {
		changed := evaluationInput(t)
		change(&changed)
		if _, _, err := devicePrompt(changed); err == nil {
			t.Fatal("invalid selector accepted")
		}
	}
}

func TestEvaluationRequestAndResponseSecondReading(t *testing.T) {
	j := evaluationInput(t)
	stamp := time.Date(2026, 1, 1, 1, 1, 1, 0, time.UTC)
	j.Mission.EvaluationChoice.First = &core.EvaluationReading{Attempt: core.ID("secret"), Option: 2, Reason: "unique-first-answer", At: stamp}
	b, opts, err := devicePrompt(j)
	if err != nil || len(opts) != 2 || bytes.Contains(b, []byte("unique-first-answer")) || bytes.Contains(b, []byte(j.Mission.EvaluationChoice.First.Attempt)) {
		t.Fatal("answer disclosure", err)
	}
	j.Mission.EvaluationChoice.First.Option = 1
	j.Mission.EvaluationChoice.First.Reason = "Different claim."
	changed, _, err := devicePrompt(j)
	if err != nil || !bytes.Equal(b, changed) {
		t.Fatal("first answer affected the second request", err)
	}
	test := func(text string, want string) {
		t.Helper()
		ch := deviceChoice{Reason: "stop"}
		ch.Message.Content = text
		out := deviceResult(j, deviceReply{Model: core.DeviceModel, ID: "reply", Usage: deviceUsage{200, 28, 228}, Choices: []deviceChoice{ch}}, opts)
		if (out.Failure != "") != (want == "") || out.Action.Selection != want {
			t.Fatal("unexpected response", out.Failure, out.Action)
		}
	}
	test(`{"kind":"decline","text":"Needs an edit."}`, "none")
	test(`{"kind":"select_evaluation","selection":"Waitlist","text":"Look at the priority."}`, j.Mission.EvaluationChoice.Options[1].Source)
	test(`{"kind":"decline","selection":"Waitlist","text":"Not a match."}`, "")
	test(`{"kind":"select_evaluation","text":"Run the check."}`, "")
	test(`{"kind":"select_evaluation","selection":"No matching evaluation","text":"Needs changes."}`, "")
	test(`{"kind":"decline","text":""}`, "")
}

func TestReaderRejectsMixedActions(t *testing.T) {
	j := evaluationInput(t)
	valid := core.Outcome{Reference: "response", Charge: 12, Input: 200, Output: 40, Action: core.Action{Kind: "select_evaluation", Selection: "Waitlist", Text: "This checks the queue."}}
	got := readerResult(j, valid)
	if got.Action.Selection != j.Mission.EvaluationChoice.Options[1].Source || got.Charge != 12 || got.Failure != "" {
		t.Fatal(got)
	}
	for _, change := range []func(*core.Outcome){
		func(o *core.Outcome) { o.Action.Kind = "decline" },
		func(o *core.Outcome) { o.Action.Selection = j.Mission.EvaluationChoice.Options[0].Source },
		func(o *core.Outcome) { o.Action.Kind = "fork" },
		func(o *core.Outcome) { o.Action.Tool = "unexpected" },
		func(o *core.Outcome) { o.Action.Text = "" },
		func(o *core.Outcome) { o.Failure = "refused"; o.Retryable = true },
	} {
		bad := valid
		change(&bad)
		result := readerResult(j, bad)
		if result.Retryable || result.Failure == "" || result.Charge != 12 || result.Reference != "response" {
			t.Fatal("invalid reading lost the receipt or triggered retry", result)
		}
	}
	j.Mission.EvaluationChoice.First = &core.EvaluationReading{Option: 2}
	valid.Action.Kind = "decline"
	valid.Action.Selection = ""
	if got := readerResult(j, valid); got.Action.Selection != "none" || got.Charge != 12 || got.Failure != "" {
		t.Fatal(got)
	}
}
