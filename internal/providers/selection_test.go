package providers

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/fixture"
	"github.com/eoisa/ensemble/internal/strictjson"
)

// A development set. The preferred option is an author's judgement about
// the most relevant next measurement. It is never sent to the model.
var reportQuestions = []struct{ question, preferred string }{
	{"What is the largest activation gap in the product and how would you investigate its cause? Use the data supplied.", "activation"},
	{"Review the invitation policy. What goes wrong after a login and how could we measure a fix?", "destination"},
	{"Our team thinks that a lower activation rate proves the invitation copy is confusing. Are they right? Recommend a specific test using the supplied evidence.", "experiment"},
	{"Where does this flow fail, and what should we measure next to prove we fixed it?", "destination"},
	{"Prioritize one reversible onboarding experiment. What would count as success, and what needs to stay unchanged?", "experiment"},
	{"We only have time for one check. Tell me where the sign-in flow may fail and how to confirm it.", "destination"},
	{"Do invalid invitations ever let someone in? Propose a regression check.", "denials"},
	{"What fraction of signups opened a project on their first day?", "activation"},
	{"Which part of login is broken for a returning invitee?", "destination"},
	{"Test the claim that a better welcome screen would improve activation.", "experiment"},
	{"How can we verify that revoked memberships cannot gain access?", "denials"},
	{"Compare the original and invitation cohorts.", "activation"},
}

type selection struct {
	Case      int      `json:"case"`
	Rotation  int      `json:"rotation"`
	Question  string   `json:"question"`
	Choices   []string `json:"choices"`
	Request   string   `json:"request"`
	Preferred string   `json:"preferred"`
	Selected  string   `json:"selected"`
	Tokens    int      `json:"tokens"`
}

func selectionJob(t *testing.T) core.Job {
	t.Helper()
	j := deviceJob()
	j.Task = core.Task{Role: "lead", Turn: 3, Provider: j.Task.Provider, Grant: core.Grant{Plan: true, Read: true, Forum: true}}
	j.Mission.Deliverable = "report"
	j.Children = []core.Task{{Role: "analyst", State: "accepted"}}
	// Deliberately reverse the order. The production selector must depend
	// only on measured facts and the question, never on this peer's theory.
	for _, p := range []string{fixture.File, "events.csv"} {
		j.Artifacts = append(j.Artifacts, core.Artifact{ID: "source-" + p, Task: "research", Author: "attempt", Mission: j.Mission.ID, Revision: j.Mission.Revision, Paths: []string{p}, Title: "Measured baseline · " + p, Kind: "baseline", Body: fixture.Observe(j.Snapshot, p)})
	}
	j.Posts = []core.Post{{ID: "forum_x", Text: "Peer speculation"}}
	return j
}

// Launch the real model only under a deliberate local test invocation.
// Never overwrite a historical result file.
func TestMeasureChoices(t *testing.T) {
	if os.Getenv("ENSEMBLE_SELECTIONS_LIVE") != "yes" {
		t.Skip("use make pilot-choices")
	}
	d, err := OpenDevice(t.Context(), os.Getenv("ENSEMBLE_DEVICE_SOCKET"), os.Getenv("ENSEMBLE_DEVICE_CHECKER"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	f, err := os.CreateTemp("../../.local", "selection-*.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	t.Log("results in .local/" + filepath.Base(f.Name()))
	checkSelections(t, d, f)
}

func TestPublishedSelections(t *testing.T) {
	f, err := os.Open("../../docs/results/selection.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	checkSelections(t, nil, f)
}

func checkSelections(t *testing.T, d *Device, f *os.File) {
	t.Helper()
	scanner := bufio.NewScanner(f)
	j := selectionJob(t)
	options := core.CheckOptions(j.Mission, j.Artifacts)
	if len(options) != 4 {
		t.Fatal("missing check options")
	}
	scores := make([]int, len(options))
	sets := make([]map[string]bool, len(reportQuestions))
	var total, tokens, stops int
	for r := range options {
		order := append(slices.Clone(options[r:]), options[:r]...)
		for i, question := range reportQuestions {
			j.Mission.Goal = question.question
			body, actions, err := measurementPrompt(question.question, j.Artifacts, order)
			if err != nil {
				t.Fatal(err)
			}
			row := selection{Case: i + 1, Rotation: r, Request: core.Digest(body), Question: question.question, Preferred: question.preferred}
			for _, o := range order {
				row.Choices = append(row.Choices, o.Key)
			}
			if r == 0 {
				real, _, err := devicePrompt(j)
				if err != nil || !bytes.Equal(real, body) {
					t.Fatal("different production request", i, err)
				}
				sets[i] = map[string]bool{}
			}
			if !approveBody(j, body, func(m *core.ModelRequest) error {
				if m.Digest != row.Request || len(m.Forum) != 0 {
					return fmt.Errorf("unverified request")
				}
				if r == 0 && (len(m.Observations) != 2 || m.Observations[0].Artifact != "source-events.csv" || m.Observations[1].Artifact != "source-"+fixture.File) {
					return fmt.Errorf("unverified positional sources")
				}
				return nil
			}) {
				t.Fatal("request check failed")
			}
			if d != nil {
				var v deviceReply
				if err := d.request(t.Context(), "/v1/chat/completions", body, &v); err != nil {
					t.Fatal(err)
				}
				out := deviceResult(j, v, actions)
				if out.Failure != "" {
					t.Fatal(out.Failure)
				}
				row.Selected = out.Measure
				if out.Action.Kind == "block" {
					row.Selected = "stop"
				}
				row.Tokens = v.Usage.Total
				if err := json.NewEncoder(f).Encode(row); err != nil {
					t.Fatal(err)
				}
			} else {
				var got selection
				if !scanner.Scan() || strictjson.Decode(bytes.NewReader(scanner.Bytes()), &got, 8192) != nil {
					t.Fatal("missing selection", r, i)
				}
				// The published request digest includes the original local model alias.
				archived := bytes.Replace(body, []byte(`"model":"`+core.DeviceModel+`"`), []byte(`"model":"isa-qwen3-4b"`), 1)
				row.Request = core.Digest(archived)
				row.Selected, row.Tokens = got.Selected, got.Tokens
				want, _ := json.Marshal(row)
				actual, _ := json.Marshal(got)
				if !bytes.Equal(want, actual) {
					t.Fatal("record does not match question, request or schedule", r, i)
				}
			}
			if !slices.Contains(row.Choices, row.Selected) && row.Selected != "stop" || row.Tokens <= 0 || row.Tokens > 16384 {
				t.Fatal("bad choice or usage", r, i)
			}
			if row.Preferred == row.Selected {
				scores[r]++
				total++
			}
			if row.Selected == "stop" {
				stops++
			}
			sets[i][row.Selected] = true
			tokens += row.Tokens
		}
	}
	if d == nil && (scanner.Scan() || scanner.Err() != nil) {
		t.Fatal("unexpected data at end", scanner.Err())
	}
	stable, correct := 0, 0
	for i, s := range sets {
		if len(s) == 1 {
			stable++
			if s[reportQuestions[i].preferred] {
				correct++
			}
		}
	}
	t.Logf("per rotation %v, %d/%d matched, %d/%d stable (%d stable and matched), %d stops, %d tokens", scores, total, len(options)*len(sets), stable, len(sets), correct, stops, tokens)
}
