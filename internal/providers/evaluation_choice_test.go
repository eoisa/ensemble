package providers

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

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
	raw, err := json.Marshal([]any{"evaluation-choice-v1", m.Owner, m.Goal, m.Binding, c.Model, c.Binding, c.Options})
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
