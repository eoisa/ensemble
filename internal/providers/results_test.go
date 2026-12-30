package providers

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/eoisa/isa-harness/internal/evaluation"
	"github.com/eoisa/isa-harness/internal/strictjson"
)

// This test regrades local, redacted decision records. It makes no provider
// call and checks neither the origin of the trace nor the inference engine.
func TestPublishedDecisions(t *testing.T) {
	for _, test := range []struct {
		name, version string
		plan          func(bool) []evaluation.Trial
	}{
		{"decisions", evaluation.Version, evaluation.Schedule},
		{"measured", evaluation.MeasuredVersion, evaluation.MeasuredSchedule},
		{"visible-stop", evaluation.StopVersion, evaluation.StopSchedule},
		{"ranges", evaluation.RangeVersion, evaluation.RangeSchedule},
		{"assessment", evaluation.AssessmentVersion, evaluation.AssessmentSchedule},
		{"scope", evaluation.ScopeVersion, evaluation.ScopeSchedule},
	} {
		t.Run(test.name, func(t *testing.T) {
			f, err := os.Open("../../docs/results/" + test.name + ".ndjson")
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			data := bufio.NewScanner(f)
			calls := 0
			trials := test.plan(false)
			for i, trial := range trials {
				if !data.Scan() {
					t.Fatal("missing row", i+1, data.Err())
				}
				var row studyRow
				if err := strictjson.Decode(bytes.NewReader(data.Bytes()), &row, 4096); err != nil {
					t.Fatal(err)
				}
				encoded, err := json.Marshal(row)
				if err != nil || !bytes.Equal(encoded, data.Bytes()) {
					t.Fatal("unexpected or incomplete record", i+1)
				}
				if row.Version != test.version || row.Ordinal != i+1 || row.Case != trial.ID || row.Family != trial.Family ||
					row.Layout != trial.Layout || row.Repeat != trial.Repeat || row.Score != trial.Grade(row.Choice) {
					t.Fatalf("row %d does not match the fixed schedule and independent grader", i+1)
				}
				if row.Choice != "" && (row.Lead[1] != row.Choice || row.State == "blocked" && row.Choice != "STOP" || row.State == "delivered" && row.Choice == "STOP") {
					t.Fatal("wrong reported decision", i+1)
				}
				if (row.Assessment != nil) != trial.Assessment {
					t.Fatal("wrong assessment protocol", i+1)
				}
				if trial.Assessment {
					for turn, options := range row.Assessment {
						for _, label := range options {
							if row.Lead[turn] == "" && label != "" || row.Lead[turn] != "" && !slices.Contains(assessmentLabels, label) {
								t.Fatal("invalid option classification", i+1)
							}
						}
					}
				}
				if row.Input < 0 || row.Output < 0 || row.ElapsedMS < 0 || row.InferenceMS < 0 {
					t.Fatal("invalid usage", i+1)
				}
				calls += row.Calls
			}
			if data.Scan() || data.Err() != nil {
				t.Fatal("extra data or read failure", data.Err())
			}
			t.Logf("Regraded %d decisions from %d reported model calls", len(trials), calls)
		})
	}
}
