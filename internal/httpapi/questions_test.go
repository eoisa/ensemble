package httpapi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/core"
)

func TestQuestionAcrossReplicas(t *testing.T) {
	a := setup(t)
	r := expect(t, request(a.first, a.admin, "POST", "/v1/workspaces/product/missions", `{"goal":"Investigate onboarding"}`), 200)
	id := "/v1/missions/" + r.ID
	path := id + "/questions"
	const q = `{"revision":1,"text":"How many simultaneous workers? How much capacity?"}`
	expect(t, request(a.first, a.user, "POST", path, q), 403)
	expect(t, request(a.first, a.admin, "POST", path, strings.TrimSuffix(q, "}")+`,"snapshot":{"lines":["fake"]}}`), 400)
	a1 := expect(t, request(a.first, a.admin, "POST", path, q, "Idempotency-Key", "ask-check"), 200)
	a2 := expect(t, request(a.second, a.admin, "POST", path, q, "Idempotency-Key", "ask-check"), 200)
	if a1 != a2 || a1.ID == "" {
		t.Fatal("retry changed reply")
	}
	expect(t, request(a.second, a.admin, "POST", path, strings.Replace(q, "capacity", "forecast", 1), "Idempotency-Key", "ask-check"), 409)
	var d core.Detail
	if err := json.Unmarshal(request(a.first, a.admin, "GET", id, "").Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, m := range d.Messages {
		if m.Kind != "answer" {
			continue
		}
		n++
		if m.ID != a1.ID || !strings.Contains(m.Text, "Elapsed run") || !strings.Contains(m.Text, "Capacity") || !strings.Contains(m.Text, "No intervals qualified") || strings.Contains(m.Text, "fake") {
			t.Fatal(m)
		}
	}
	if n != 1 || len(d.Expenses) != 0 {
		t.Fatal("duplicated question or cost")
	}
}
