package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
)

func TestRetirementRequest(t *testing.T) {
	a := setup(t)
	const root = "/v1/workspaces/product/"
	const route = root + "retirement"
	change := core.RetirementChange{Scope: a.workspace.Scope, Action: "request", Revision: 0, Case: "external-42", Authorize: true}
	post := func(cookie *http.Cookie, c core.RetirementChange, code int, key string) core.Receipt {
		t.Helper()
		body, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		return expect(t, request(a.first, cookie, "POST", route, string(body), "Idempotency-Key", key), code)
	}
	status := func(want string) core.RetirementStatus {
		t.Helper()
		w := request(a.second, a.admin, "GET", route, "")
		var r core.RetirementStatus
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &r) != nil || r.State != want {
			t.Fatal(w.Code, r, w.Body)
		}
		return r
	}
	status("none")
	post(a.admin, change, 409, "active")
	expect(t, request(a.second, a.reviewer, "POST", root+"freeze", `{"action":"freeze","reason":"signed request"}`), 200)
	post(a.admin, change, 409, "stale")
	change.Revision = 1
	for _, c := range []*http.Cookie{a.user, a.reviewer} {
		post(c, change, 403, "forbidden")
		expect(t, request(a.first, c, "GET", route, ""), 403)
	}
	other := change
	other.Tenant = "different"
	post(a.admin, other, 403, "other")
	other = change
	other.Authorize = false
	post(a.admin, other, 400, "incomplete")
	first := post(a.admin, change, 200, "start")
	if first.ID == "" || post(a.admin, change, 200, "start") != first {
		t.Fatal(first)
	}
	post(a.admin, change, 409, "duplicate")
	if r := status("pending"); r.Request != first.ID || r.Case != change.Case || r.By != "alex" || r.Expires == nil || r.Expires.Before(time.Now().Add(59*time.Minute)) {
		t.Fatal(r)
	}
	withdraw := core.RetirementChange{Scope: a.workspace.Scope, Action: "withdraw", Revision: 1, Request: "wrong"}
	post(a.admin, withdraw, 409, "stale-withdraw")
	withdraw.Request = first.ID
	post(a.reviewer, withdraw, 403, "reviewer")
	post(a.admin, withdraw, 200, "withdraw")
	post(a.admin, change, 200, "start")
	status("withdrawn")
	if next := post(a.admin, change, 200, "again"); next.ID == first.ID {
		t.Fatal("request reused")
	}
	post(a.admin, withdraw, 409, "earlier")
	expect(t, request(a.first, a.admin, "POST", root+"reopen", `{"action":"reopen","revision":1,"reason":"cancelled"}`), 200)
	status("invalidated")
	expect(t, request(a.first, a.admin, "POST", root+"freeze", `{"action":"freeze","reason":"new review"}`), 200)
	status("invalidated")
}
