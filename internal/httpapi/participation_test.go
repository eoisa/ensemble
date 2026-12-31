package httpapi

import (
	"net/http"
	"testing"
)

func TestAgentParticipationAcrossReplicas(t *testing.T) {
	a := setup(t)
	const create = "/v1/workspaces/product/threads"
	th := expect(t, request(a.first, a.user, "POST", create, `{"title":"Forum participation"}`), 200)
	private := expect(t, request(a.first, a.user, "POST", create, `{"title":"Private","private":true}`), 200)
	path := "/v1/threads/" + th.ID + "/agents"
	const pause = `{"action":"pause","revision":1,"reason":"Temporary review."}`
	expect(t, request(a.first, nil, "POST", path, pause), 401)
	expect(t, request(a.first, nil, "POST", path, pause, "Authorization", "Bearer "+a.service), 403)
	for _, c := range []*http.Cookie{a.user, a.reviewer} {
		expect(t, request(a.second, c, "POST", path, pause), 403)
	}
	expect(t, request(a.first, a.admin, "POST", "/v1/threads/"+private.ID+"/agents", pause), 404)
	expect(t, request(a.second, a.admin, "POST", path, `{"action":"pause","reason":"Missing revision"}`), 400)
	first := expect(t, request(a.first, a.admin, "POST", path, pause, "Idempotency-Key", "pause-agents"), 200)
	if second := expect(t, request(a.second, a.admin, "POST", path, pause, "Idempotency-Key", "pause-agents"), 200); first != second || first.State != "paused" || first.ID != th.ID {
		t.Fatal("inconsistent receipt")
	}
	posts := "/v1/threads/" + th.ID + "/posts"
	const shared = `{"text":"Seven users attempted the first step","intent":"finding","allowAgents":true}`
	expect(t, request(a.second, a.user, "POST", posts, shared), 409)
	expect(t, request(a.second, a.user, "POST", posts, `{"text":"We should repeat the measurement.","intent":"question"}`), 200)
	expect(t, request(a.first, a.admin, "POST", path, `{"action":"resume","revision":1,"reason":"Stale state."}`), 409)
	expect(t, request(a.second, a.admin, "POST", path, `{"action":"resume","revision":2,"reason":"Review complete."}`), 200)
	expect(t, request(a.first, a.user, "POST", posts, shared), 200)
}
