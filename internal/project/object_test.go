package project

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestObjectCheckContract(t *testing.T) {
	raw, err := os.ReadFile("../../examples/signup.json")
	if err != nil {
		t.Fatal(err)
	}
	var s Submission
	if err = json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{`{"objectFields":null}`, `{"objectFields":[]}`, `{"objectFields":"bad"}`} {
		var bad FunctionChecks
		if err = json.Unmarshal([]byte(invalid), &bad); err == nil {
			t.Fatal("ignored invalid object fields")
		}
	}
	checks := *s.Checks
	first, err := checks.Inspect(s.Snapshot)
	if err != nil || first.Count != 36 {
		t.Fatal(first, err)
	}
	for _, fields := range [][]string{{}, {"verified", "steps"}, {"verified", "steps", "steps"}, {"x", "y", "constructor"}, {"x", "y", "prototype"}, {"x", "y", "__proto__"}, {"x", "bad key", "y"}, {"a", "b", "c", "d", "e", "f", "g", "h", "i"}, {"a", "b", strings.Repeat("x", 65)}} {
		c := checks
		c.ObjectFields = fields
		if _, err = c.Inspect(s.Snapshot); err == nil {
			t.Errorf("accepted %+v", fields)
		}
	}
	for _, fields := range [][]string{nil, {"verified", "required", "completed"}} {
		c := checks
		c.ObjectFields = fields
		changed, err := c.Inspect(s.Snapshot)
		if err != nil || changed.Digest == first.Digest {
			t.Fatal("unbound input layout", err)
		}
	}
	b, err := json.Marshal(first)
	if err != nil || strings.Contains(string(b), "objectFields") || strings.Contains(string(b), "verified") {
		t.Fatal("check metadata revealed test shape")
	}
	checks.Cases[0].Args = checks.Cases[0].Args[:2]
	if err = checks.ValidateExamples(); err == nil {
		t.Fatal("accepted missing field")
	}
	if !reflect.DeepEqual(checks.ObjectFields, ObjectFields{"verified", "completed", "required"}) {
		t.Fatal("validation reordered fields")
	}
}
