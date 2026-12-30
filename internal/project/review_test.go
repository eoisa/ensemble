package project

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestReviewHash(t *testing.T) {
	data, err := os.ReadFile("../../examples/setup.json")
	if err != nil {
		t.Fatal(err)
	}
	sample := func() Submission {
		var v Submission
		if err := json.Unmarshal(data, &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	digest := func(v Submission) string {
		b, err := v.Prepare()
		if err != nil {
			t.Fatal(err)
		}
		c, err := v.Checks.Inspect(v.Snapshot)
		if err != nil {
			t.Fatal(err)
		}
		return ReviewHash(v.Snapshot, c, b)
	}
	v := sample()
	want := digest(v)
	v.ID = "server_generated"
	if digest(v) != want {
		t.Fatal("server-generated identity changed review")
	}
	for _, mutate := range []func(*Submission){
		func(v *Submission) { v.Brief += " changed" },
		func(v *Submission) { v.Name += " changed" },
		func(v *Submission) { v.Base += " changed" },
		func(v *Submission) { v.Files[v.Checks.Path] += "\n" },
		func(v *Submission) { v.Checks.Cases[0].Expect.Value = "new expected value" },
		func(v *Submission) { v.Measurements[0].CSV = strings.ReplaceAll(v.Measurements[0].CSV, "\n", "\r\n") },
		func(v *Submission) { v.Measurements = nil },
	} {
		v := sample()
		mutate(&v)
		if digest(v) == want {
			t.Fatal("an altered review had the original identity")
		}
	}
	v = sample()
	c, _ := v.Checks.Inspect(v.Snapshot)
	if ReviewHash(v.Snapshot, c, nil) != ReviewHash(v.Snapshot, c, []Baseline{}) {
		t.Fatal("empty set did not round-trip")
	}
}
