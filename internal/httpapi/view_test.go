package httpapi

import (
	"net/http/httptest"
	"strings"
	"testing"
)

type unreadViewBody struct{ t *testing.T }

func (b unreadViewBody) Read([]byte) (int, error) {
	b.t.Fatal("read an upload under a different account")
	return 0, nil
}

func TestRenderedViewDoesNotGrantOrSwitchAuthority(t *testing.T) {
	a := setup(t)
	const key = "X-Ensemble-View"
	tenant := a.workspace.Tenant
	view := tenant + "/product/alex/admin"
	const path = "/v1/workspaces/product/snapshots"
	expect(t, request(a.first, nil, "GET", "/v1/overview", "", key, view), 401)
	expect(t, request(a.first, a.admin, "GET", "/v1/overview", "", key, view), 200)
	expect(t, request(a.second, a.admin, "GET", "/v1/overview", ""), 200)
	for _, values := range [][]string{
		{"another/product/alex/admin"}, {tenant + "/finance/alex/admin"},
		{tenant + "/product/sam/admin"}, {tenant + "/product/alex/member"},
		{view, view}, {""}, {"unbound"}, {view + ", " + view},
	} {
		r := httptest.NewRequest("POST", origin+path, unreadViewBody{t})
		r.AddCookie(a.admin)
		r.RemoteAddr = "127.0.0.1:7777"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", origin)
		r.Header.Set("Idempotency-Key", "view-guard-request")
		for _, v := range values {
			r.Header.Add(key, v)
		}
		w := httptest.NewRecorder()
		a.second.ServeHTTP(w, r)
		expect(t, w, 409)
		if !strings.Contains(w.Body.String(), `"code":"view_changed"`) || strings.Contains(w.Body.String(), tenant) {
			t.Fatalf("unexpected scope response %s", w.Body)
		}
	}
	const sub = `{"name":"proof","files":{"x.go":"package proof"}}`
	expect(t, request(a.first, a.user, "POST", path, sub, key, view), 409)
	expect(t, request(a.first, a.user, "POST", path, sub, key, tenant+"/product/sam/member"), 403)
	expect(t, request(a.second, a.admin, "POST", path, sub, key, view), 200)
	expect(t, request(a.second, a.admin, "POST", "/auth/logout", "{}", key, tenant+"/product/sam/member"), 409)
	expect(t, request(a.first, a.admin, "POST", "/auth/logout", "{}", key, view), 200)
	expect(t, request(a.first, a.admin, "GET", "/v1/overview", "", key, "unbound"), 401)
	expect(t, request(a.first, a.admin, "POST", path, sub, key, view), 401)
}
