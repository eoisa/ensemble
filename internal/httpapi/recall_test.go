package httpapi

import (
	"encoding/json"
	"testing"

	"github.com/eoisa/isa-harness/internal/core"
)

func TestRecallAcrossReplicas(t *testing.T) {
	a := setup(t)
	r := expect(t, request(a.first, a.admin, "POST", "/v1/workspaces/product/missions", `{"goal":"Investigate onboarding"}`), 200)
	id := "/v1/missions/" + r.ID
	path := id + "/recall"
	expect(t, request(a.second, a.admin, "GET", path, ""), 404)
	expect(t, request(a.first, a.admin, "POST", id+"/commands", `{"action":"pause"}`, "Idempotency-Key", "pause-once"), 200)
	expect(t, request(a.second, a.admin, "POST", id+"/commands", `{"action":"pause"}`, "Idempotency-Key", "pause-once"), 200)
	expect(t, request(a.second, a.user, "GET", path, ""), 403)
	expect(t, request(a.first, a.reviewer, "GET", path, ""), 200)
	var got core.Recall
	res := request(a.second, a.admin, "GET", path+"?generation=2", "")
	expect(t, res, 200)
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil || got.Generation != 2 || got.Assigned != 0 || got.State != "paused" || got.Mission != r.ID || got.Previous != 0 || got.Returned != 0 || got.Work.Items == nil || got.LastReturn != nil {
		t.Fatal(got, err)
	}
	export := path + "?generation=2&export=returns"
	expect(t, request(a.first, a.reviewer, "GET", export, ""), 200)
	expect(t, request(a.second, a.user, "GET", export, ""), 403)
	expect(t, request(a.second, a.admin, "GET", export, ""), 200)
	for _, q := range []string{"?export=returns", "?generation=2&export=returns&export=returns", "?generation=2&export=all", "?generation=2&generation=2", "?generation=-1", "?generation=02", "?generation=0", "?after=abc", "?after=", "?generation=2&after=abc&after=abcd", "?generation=2147483648", "?when=2"} {
		expect(t, request(a.second, a.admin, "GET", path+q, ""), 400)
	}
	expect(t, request(a.second, a.admin, "GET", path+"?generation=1", ""), 404)
	expect(t, request(a.first, a.admin, "POST", id+"/commands", `{"action":"stop"}`, "Idempotency-Key", "end-it"), 200)
	res = request(a.second, a.admin, "GET", path, "")
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil || got.Generation != 3 || got.Previous != 2 || got.State != "cancelled" {
		t.Fatal(got, err)
	}
}
