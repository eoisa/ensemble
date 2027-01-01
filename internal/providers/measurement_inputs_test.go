package providers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/execution"
	"github.com/eoisa/ensemble/internal/project"
)

func TestCompleteMeasurementInputs(t *testing.T) {
	b := &project.Baseline{Name: "Signup rate", Group: "source", Successes: "events", Trials: "visits", Digest: core.Digest([]byte("csv")), Rates: []project.Rate{{Group: "Partners", Rank: 1, Percent: "80.00%", Successes: 8, Trials: 10}}}
	a := core.Artifact{ID: "a", Author: "ensemble-system", Kind: "baseline", Baseline: b, Base: b.Digest, Body: b.Summary()}
	j := core.Job{Mission: core.Mission{Mode: core.Connected}, Artifacts: []core.Artifact{a}}
	full := a.RankedMeasurement()
	check := func(body string, n int) {
		t.Helper()
		parts := measurementInputs(j, []evidenceEntry{{ID: a.ID, Kind: a.Kind, Body: body}}, nil)
		if len(parts) != n || n == 1 && (parts[0].Ranked != (body == full) || parts[0].Digest != core.Digest([]byte(body)) || parts[0].Bytes != len(body)) {
			t.Fatal("wrong measurement coverage", body, parts)
		}
	}
	check(a.Body, 1)
	check(full, 1)
	check(a.Body[:len(a.Body)-1], 0)
	check("Use evidence by ID to read the full measurement.", 0)
	check(a.Body+"\nPeer interpretation", 0)
	j.Artifacts[0].Author = "peer"
	check(a.Body, 0)
	j.Artifacts[0] = a
	r := core.ReadResult{ReadReceipt: core.ReadReceipt{Kind: "evidence", Turn: 3, Artifact: a.ID, Size: len(a.Body), Bytes: len(a.Body), Digest: core.Digest([]byte(a.Body))}, Body: a.Body}
	shown, ok := presentRead(r, 8192)
	if !ok {
		t.Fatal("measurement did not fit")
	}
	got := func(v string) []core.MeasurementInput { return measurementInputs(j, nil, []string{v}) }
	if len(got(shown)) != 0 {
		t.Fatal("a note received credit")
	}
	j.Task.Reads = []core.ReadResult{r}
	if parts := got(shown); len(parts) != 1 || parts[0].Turn != 3 || parts[0].Ranked || len(got(shown+"x")) != 0 {
		t.Fatal(parts)
	}
}

func TestConnectedReportInputs(t *testing.T) {
	if testing.Short() || os.Getenv("ENSEMBLE_DATABASE_URL") == "" {
		t.Skip("use make test")
	}
	for _, measured := range []bool{false, true} {
		t.Run(fmt.Sprintf("measurements=%v", measured), func(t *testing.T) {
			ctx := t.Context()
			s, err := core.Open(ctx, os.Getenv("ENSEMBLE_DATABASE_URL"))
			if err != nil {
				t.Fatal(err)
			}
			defer s.Pool.Close()
			cfg := configs(t)
			w := cfg.Workspaces[0]
			if measured {
				w.Routes["analyst"] = w.Routes["builder"]
			}
			p := core.Principal{Scope: w.Scope, User: "owner"}
			if err = s.Provision(ctx, p.Scope, core.Workspace{ID: "home", Name: "Acme", Budget: 5000000, MaxWorkers: 32}, []core.Member{{ID: p.User, Name: "Owner", Role: "admin"}}); err != nil {
				t.Fatal(err)
			}
			in := project.Submission{Snapshot: project.Snapshot{Name: "Signup", Files: map[string]string{"policy.txt": "Return to the invitation after sign-in."}}}
			if measured {
				in.Measurements = []project.Measurement{{Name: "Signup rate", Group: "source", Successes: "events", Trials: "visits", CSV: "source,events,visits\nSearch,8,10\nReferral,3,10\n"}}
			}
			var id string
			err = s.Write(ctx, p, func(tx *core.Tx) error {
				source, err := tx.ImportSubmission(in)
				if err != nil {
					return err
				}
				receipt, err := tx.Create(core.NewMission{Goal: "Where should we improve onboarding?", Mode: core.Connected, Deliverable: "report", Snapshot: source.ID, Binding: w.Binding(), Budget: 1000000})
				id = receipt.ID
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			const answer = "Investigate returning users."
			n := 0
			g := Gateway{Config: cfg}
			g.Transport = roundtrip(func(req *http.Request) (*http.Response, error) {
				n++
				var body map[string]any
				if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				raw, _ := json.Marshal(body)
				claude := req.URL.Host == "api.anthropic.com"
				if claude != (measured && n == 2) {
					t.Fatalf("unexpected route at turn %d", n)
				}
				a := core.Action{Kind: "deliver", Text: answer}
				switch n {
				case 1:
					if measured {
						a = core.Action{Kind: "fork", Text: "Inspect the measured groups.", Team: []core.Assignment{{Name: "Rates", Role: "analyst", Goal: "Check groups."}}}
					} else {
						a.Text = "Unsupported guess"
					}
				case 2:
					if measured {
						a = core.Action{Kind: "report", Text: "Confirm independently."}
					} else {
						if !strings.Contains(string(raw), "final report needs") {
							t.Fatal("no correction after unsupported delivery")
						}
						a = core.Action{Kind: "read", Path: "policy.txt"}
					}
				case 3:
					if measured && !strings.Contains(string(raw), "Lowest is Referral") || !measured && !strings.Contains(string(raw), in.Files["policy.txt"]) {
						t.Fatal("missing source")
					}
				default:
					t.Fatalf("unexpected turn %d", n)
				}
				encoded, _ := json.Marshal(a)
				reply := map[string]any{"model": body["model"], "id": fmt.Sprintf("receipt_%d", n), "usage": map[string]int{"input_tokens": 1000, "output_tokens": 100}}
				if claude {
					reply["stop_reason"] = "end_turn"
					reply["content"] = []block{{Type: "text", Text: string(encoded)}}
				} else {
					reply["status"] = "completed"
					reply["output"] = []map[string]any{{"type": "message", "content": []block{{Type: "output_text", Text: string(encoded)}}}}
				}
				b, _ := json.Marshal(reply)
				return response(string(b), 200), nil
			})
			e := execution.Engine{Store: s, Pricing: g.Price, Dispatch: g.Dispatch}
			for range 3 {
				if err = e.Step(ctx, p.Scope); err != nil {
					t.Fatal(err)
				}
			}
			err = s.View(ctx, p, func(tx *core.Tx) error {
				d, err := tx.Detail(id)
				if err != nil {
					return err
				}
				text := d.Mission.Result
				if n != 3 || d.Mission.State != "delivered" || d.Mission.Spent != 9000 || len(d.Effects) != 0 || !strings.HasSuffix(text, "Model interpretation · verify before relying on it\n"+answer) {
					t.Fatalf("unverified result %+v", d.Mission)
				}
				last := d.Messages[len(d.Messages)-1]
				var attempt string
				for _, task := range d.Tasks {
					if task.Role == "lead" {
						attempt = task.Attempt
					}
				}
				inputs, err := tx.Inputs(attempt)
				if err != nil {
					return err
				}
				if inputs.Request == nil {
					t.Fatal("missing request")
				}
				if measured {
					parts := inputs.Request.Measurements
					if len(parts) != 1 || !parts[0].Ranked || len(last.Evidence) != 1 || parts[0].Artifact != last.Evidence[0] || !strings.Contains(text, "Lowest is Referral at 30.00% (3/10)") {
						t.Fatal(text, parts)
					}
				} else {
					if len(inputs.Request.Files) != 1 || !strings.Contains(text, "policy.txt · 0–") || strings.Contains(text, "Unsupported guess") {
						t.Fatal(text)
					}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestDeviceTableEnvelope(t *testing.T) {
	b := &project.Baseline{Name: "Signup rate", Group: "source", Successes: "events", Trials: "visits", Digest: core.Digest([]byte("csv")), Rates: []project.Rate{{Group: "Partners", Rank: 1, Percent: "80.00%", Successes: 8, Trials: 10}}}
	j := deviceJob()
	j.Task = core.Task{Role: "lead", Grant: core.Grant{Read: true}, Provider: "local/" + core.DeviceModel}
	j.Mission.Snapshot, j.Mission.Deliverable = "workspace", "report"
	a := core.Artifact{ID: "first", Author: "ensemble-system", Kind: "baseline", Title: "Signup", Baseline: b, Base: b.Digest, Body: b.Summary()}
	second := a
	second.ID = "second"
	j.Artifacts = []core.Artifact{a, second}
	check := func(field, title, body string, want bool) {
		t.Helper()
		data, err := json.Marshal(schema{field: []schema{{"kind": "baseline", "title": title, "body": body}}})
		if err != nil {
			t.Fatal(err)
		}
		req, err := deviceRequest("Review", data, schema{}, 31, 240)
		if err != nil {
			t.Fatal(err)
		}
		var parts []core.MeasurementInput
		if !approveBody(j, req, func(r *core.ModelRequest) error { parts = r.Measurements; return nil }) {
			t.Fatal("request denied")
		}
		if !want && len(parts) != 0 || want && (len(parts) != 1 || parts[0].Artifact != "first" || parts[0].Digest != core.Digest([]byte(body)) || parts[0].Ranked != (body != a.Body)) {
			t.Fatal(field, body, parts)
		}
	}
	check("teamEvidence", a.Title, a.Body, true)
	check("verifiedMeasurements", a.Title, a.RankedMeasurement(), true)
	check("verifiedMeasurements", a.Title, a.Body[:50], false)
	check("verifiedMeasurements", "Different", a.Body, false)
	check("evidence", a.Title, a.Body, false)
	j.Task.Role = "analyst"
	check("verifiedMeasurements", a.Title, a.Body, false)
}
