package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/terminal"
	"golang.org/x/oauth2"
)

func termJSON(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(data)
}
func link(a testAPI, control bool) terminal.Exchange {
	s := oauth2.GenerateVerifier()
	return terminal.Exchange{
		Request:  terminal.Request{Principal: core.Principal{Scope: a.workspace.Scope, User: "alex"}, Control: control, Port: 43921, State: oauth2.GenerateVerifier(), Challenge: oauth2.S256ChallengeFromVerifier(s)},
		Verifier: s}
}
func approve(t *testing.T, a testAPI, p terminal.Request) string {
	t.Helper()
	var rec terminal.Ticket
	w := request(a.first, a.admin, "POST", "/auth/terminal/approve", termJSON(terminal.Approval{Request: p, Match: p.Match(origin)}))
	expect(t, w, 200)
	if json.Unmarshal(w.Body.Bytes(), &rec) != nil || !terminal.Secret(rec.Code) {
		t.Fatal("missing ticket")
	}
	return rec.Code
}
func exchange(h http.Handler, p terminal.Exchange, code string) *httptest.ResponseRecorder {
	return request(h, nil, "POST", "/auth/terminal/exchange", termJSON(p), "Authorization", "Bearer "+code, "Origin", "")
}
func parseSession(t *testing.T, w *httptest.ResponseRecorder, p terminal.Request) terminal.Session {
	t.Helper()
	var rec terminal.Session
	expect(t, w, 200)
	if json.Unmarshal(w.Body.Bytes(), &rec) != nil {
		t.Fatal("bad token response")
	}
	who, control, ok := terminal.ParseToken(rec.Access)
	if !ok || who != p.Principal || control != p.Control || time.Until(rec.Expires) <= 0 || time.Until(rec.Expires) > time.Hour {
		t.Fatal("wrong session returned")
	}
	return rec
}

func TestTerminalApprovalProof(t *testing.T) {
	a := setup(t)
	p := link(a, false)
	approval := terminal.Approval{Request: p.Request, Match: p.Match(origin)}
	for _, c := range []*http.Cookie{nil, a.user, a.reviewer} {
		w := request(a.second, c, "POST", "/auth/terminal/approve", termJSON(approval))
		if w.Code != 401 && w.Code != 403 {
			t.Fatal("browser approval used wrong account")
		}
	}
	expect(t, request(a.first, nil, "POST", "/auth/terminal/approve", termJSON(approval), "Authorization", "Bearer "+a.service), 401)
	for _, bad := range []func(*terminal.Approval){
		func(a *terminal.Approval) { a.Match = "000000000" },
		func(a *terminal.Approval) { a.Port = 80; a.Match = a.Request.Match(origin) },
		func(a *terminal.Approval) { a.Port = 65536; a.Match = a.Request.Match(origin) },
		func(a *terminal.Approval) { a.Control = true },
		func(a *terminal.Approval) { a.State = "missing" },
		func(a *terminal.Approval) { a.Tenant = "other" },
		func(a *terminal.Approval) { a.Challenge = "plain" },
	} {
		c := approval
		bad(&c)
		expect(t, request(a.first, a.admin, "POST", "/auth/terminal/approve", termJSON(c)), 403)
	}
	code := approve(t, a, p.Request)
	expect(t, request(a.second, a.admin, "POST", "/auth/terminal/approve", termJSON(approval)), 409)
	expect(t, request(a.second, a.admin, "POST", "/auth/terminal/exchange", termJSON(p), "Authorization", "Bearer "+code), 401)
	expect(t, request(a.first, nil, "POST", "/auth/terminal/exchange", termJSON(p), "Authorization", "Bearer "+code), 401)
	expect(t, exchange(a.first, p, oauth2.GenerateVerifier()), 401)
	for _, bad := range []func(*terminal.Exchange){
		func(e *terminal.Exchange) { e.Verifier = oauth2.GenerateVerifier() },
		func(e *terminal.Exchange) { e.Verifier = e.Challenge },
		func(e *terminal.Exchange) { e.State = oauth2.GenerateVerifier() },
		func(e *terminal.Exchange) {
			e.Verifier = oauth2.GenerateVerifier()
			e.Challenge = oauth2.S256ChallengeFromVerifier(e.Verifier)
		},
		func(e *terminal.Exchange) { e.Port++ },
		func(e *terminal.Exchange) { e.Control = true },
		func(e *terminal.Exchange) { e.User = "sam" },
		func(e *terminal.Exchange) { e.Space = "elsewhere" },
	} {
		c := p
		bad(&c)
		expect(t, exchange(a.second, c, code), 401)
	}
	const races = 16
	ch := make(chan *httptest.ResponseRecorder, races)
	for i := range races {
		go func() { ch <- exchange([]http.Handler{a.first, a.second}[i%2], p, code) }()
	}
	var token string
	count := 0
	for range races {
		w := <-ch
		if w.Code == 200 {
			token = parseSession(t, w, p.Request).Access
			count++
		} else {
			expect(t, w, 401)
		}
	}
	if count != 1 {
		t.Fatal(count, "sessions created")
	}
	expect(t, exchange(a.first, p, code), 401)
	expect(t, request(a.first, nil, "GET", "/v1/overview", "", "Authorization", "Bearer "+token), 200)
	for _, tok := range []string{strings.Replace(token, "/read/", "/control/", 1), strings.Replace(token, "/alex/", "/sam/", 1), code, p.Verifier, p.Challenge, p.State} {
		expect(t, request(a.second, nil, "GET", "/v1/overview", "", "Authorization", "Bearer "+tok), 401)
	}
	expect(t, request(a.first, &http.Cookie{Name: "isa_session", Value: token}, "GET", "/v1/overview", ""), 401)
	expect(t, request(a.first, a.admin, "GET", "/v1/overview", "", "Authorization", "Bearer "+token), 401)
	audit := request(a.second, a.admin, "GET", "/v1/audit", "")
	expect(t, audit, 200)
	if !strings.Contains(audit.Body.String(), "terminal.connected") {
		t.Fatal("missing audit evidence")
	}
	for _, v := range []string{token, p.Verifier, p.Challenge, p.State, code, core.Digest([]byte(token)), p.Digest(origin)} {
		if strings.Contains(audit.Body.String(), v) {
			t.Fatal("audit leaked a credential or digest")
		}
	}
}

func TestTerminalRights(t *testing.T) {
	a := setup(t)
	for _, control := range []bool{false, true} {
		p := link(a, control)
		token := parseSession(t, exchange(a.second, p, approve(t, a, p.Request)), p.Request).Access
		call := func(method, path, data string, status int) core.Receipt {
			t.Helper()
			return expect(t, request(a.first, nil, method, path, data, "Authorization", "Bearer "+token), status)
		}
		call("GET", "/v1/overview", "", 200)
		call("GET", "/v1/attention", "", 200)
		call("GET", "/v1/outcomes", "", 200)
		call("GET", "/v1/outcomes?owner=sam", "", 400)
		call("GET", "/v1/workspace-outcomes", "", 200)
		call("GET", "/v1/workspace-outcomes?window=24h&until=2024-01-01T00:00:00Z", "", 200)
		for _, query := range []string{"owner=sam", "window=1h&window=5m", "window=bad", "until=", "window=24h;owner=alex"} {
			call("GET", "/v1/workspace-outcomes?"+query, "", 400)
		}
		call("GET", "/v1/attention?kind=paused", "", 200)
		call("GET", "/v1/attention?kind=other", "", 400)
		call("GET", "/v1/audit", "", 200)
		call("GET", "/auth/session", "", 401)
		call("GET", "/v1/terminals", "", 403)
		call("GET", "/v1/forum-review", "", 403)
		call("POST", "/v1/forum-review", `{"action":"draw"}`, 403)
		call("POST", "/v1/forum-review", `{"action":"repeated"}`, 403)
		call("GET", "/v1/missions/id/expense-review", "", 403)
		call("GET", "/v1/missions/id/pace", "", 404)
		call("GET", "/v1/missions/id/account-usage", "", 404)
		call("GET", "/v1/missions/id/github-record", "", 404)
		call("GET", "/v1/missions/id/pilot-record", "", 404)
		ws := "/v1/workspaces/" + a.workspace.Space
		call("POST", ws+"/model-response", `{"provider":"openai","responseSHA256":"`+strings.Repeat("a", 64)+`"}`, 404)
		for _, route := range []string{"/v1/decisions/id/responses", "/v1/missions/id/expense-review", "/v1/voice", "/v1/terminals/id/revoke", ws + "/freeze", ws + "/retirement", ws + "/snapshots", ws + "/provider-review", "/v1/releases/id/responses", "/v1/members/alex/access"} {
			call("POST", route, "{}", 403)
		}
		for _, args := range []string{`"mode":"connected"`, `"mode":"local","publish":true`, `"measurement":{"target":1,"durationSeconds":3}`, `"localModel":"device"`, `"reviewSlots":100`, `"reviewSlots":1500,"reviewLarge":true`} {
			call("POST", ws+"/missions", `{"goal":"Improve onboarding",`+args+"}", 403)
		}
		status := 403
		if control {
			status = 200
		}
		call("POST", ws+"/forum", "{}", 200)
		call("POST", "/v1/threads/id/posts", `{"text":"promote","allowAgents":true}`, 403)
		call("POST", "/v1/threads/id/agents", `{"action":"pause","revision":1,"reason":"review"}`, 403)
		call("POST", ws+"/threads", `{"title":"Public topic"}`, status)
		r := call("POST", ws+"/missions", `{"goal":"Make onboarding better."}`, status)
		if control {
			base := "/v1/missions/" + r.ID
			call("POST", base+"/commands", `{"action":"scale","proposed":100}`, 403)
			call("POST", base+"/commands", `{"action":"budget","proposed":100}`, 403)
			call("POST", base+"/commands", `{"action":"pause"}`, 200)
			call("POST", base+"/commands", `{"action":"resume","revision":1,"generation":2}`, 200)
			call("POST", base+"/commands", `{"action":"stop"}`, 200)

			for _, in := range []core.NewMission{
				{Mode: core.Local, Goal: "Observe onboarding", LocalModel: core.DeviceModel, Binding: "device"},
				{Mode: core.Connected, Goal: "Observe onboarding", Binding: a.workspace.Binding()},
			} {
				var protected core.Receipt
				if err := a.store.Write(t.Context(), p.Principal, func(tx *core.Tx) error {
					var err error
					protected, err = tx.Create(in)
					return err
				}); err != nil {
					t.Fatal(err)
				}
				endpoint := "/v1/missions/" + protected.ID + "/commands"
				call("POST", endpoint, `{"action":"pause"}`, 200)
				call("POST", endpoint, `{"action":"resume","revision":1,"generation":2}`, 403)
				call("POST", endpoint, `{"action":"steer","revision":1,"generation":2,"text":"Change course"}`, 403)
				call("POST", endpoint, `{"action":"clarify","revision":1,"generation":2,"text":"June"}`, 403)
				call("POST", endpoint, `{"action":"stop"}`, 200)
			}
		}
		call("POST", "/auth/terminal/logout", "{}", 200)
		call("GET", "/v1/overview", "", 401)
		expect(t, request(a.second, a.admin, "GET", "/v1/overview", ""), 200)
	}
}

func TestTerminalRevocation(t *testing.T) {
	a := setup(t)
	list := func(c *http.Cookie) []core.Terminal {
		t.Helper()
		w := request(a.second, c, "GET", "/v1/terminals", "")
		expect(t, w, 200)
		var rows []core.Terminal
		if json.Unmarshal(w.Body.Bytes(), &rows) != nil {
			t.Fatal("bad projection")
		}
		return rows
	}
	p := link(a, true)
	code := approve(t, a, p.Request)
	pending := list(a.admin)
	if len(pending) != 1 || pending[0].Active || !pending[0].Control || len(list(a.user)) > 0 {
		t.Fatal("bad pending grant")
	}
	path := "/v1/terminals/" + pending[0].ID + "/revoke"
	expect(t, request(a.first, a.user, "POST", path, "{}"), 404)
	expect(t, request(a.first, a.admin, "POST", path, "{}"), 200)
	expect(t, exchange(a.second, p, code), 401)
	for _, kind := range []string{"explicit", "renew", "logout", "suspend"} {
		p = link(a, false)
		access := parseSession(t, exchange(a.first, p, approve(t, a, p.Request)), p.Request).Access
		live := list(a.admin)
		if len(live) != 1 || !live[0].Active {
			t.Fatal("grant is not visible to owner", live)
		}
		pendingNext := link(a, false)
		key := approve(t, a, pendingNext.Request)
		switch kind {
		case "explicit":
			for _, row := range list(a.admin) {
				expect(t, request(a.second, a.admin, "POST", "/v1/terminals/"+row.ID+"/revoke", "{}"), 200)
			}
		case "renew":
			w := request(a.second, a.admin, "POST", "/auth/confirm", "{}")
			expect(t, w, 200)
			a.admin = w.Result().Cookies()[0]
		case "logout":
			expect(t, request(a.first, a.admin, "POST", "/auth/logout", "{}"), 200)
			a.admin = a.login(t, "alex", 200)
		case "suspend":
			// Suspending a non-admin whose terminal was separately approved
			// cannot revoke another member's grants.
			separate := link(a, false)
			separate.User = "sam"
			c := a
			c.admin = a.user
			other := parseSession(t, exchange(a.second, separate, approve(t, c, separate.Request)), separate.Request)
			expect(t, request(a.second, a.admin, "POST", "/v1/members/sam/access", `{"action":"suspend","reason":"incident","revision":0}`), 200)
			expect(t, request(a.first, nil, "GET", "/v1/overview", "", "Authorization", "Bearer "+other.Access), 403)
			expect(t, request(a.first, nil, "GET", "/v1/overview", "", "Authorization", "Bearer "+access), 200)
			expect(t, request(a.second, a.admin, "POST", "/auth/logout", "{}"), 200)
			return
		}
		expect(t, exchange(a.second, pendingNext, key), 401)
		expect(t, request(a.first, nil, "GET", "/v1/overview", "", "Authorization", "Bearer "+access), 401)
		if len(list(a.admin)) != 0 {
			t.Fatal("revocation incomplete")
		}
	}
}

func TestTerminalCaseAccess(t *testing.T) {
	a := setup(t)
	const marker = "private-case-content"
	th := expect(t, request(a.first, a.user, "POST", "/v1/workspaces/product/threads", `{"title":"Test","private":true}`), 200)
	path := "/v1/threads/" + th.ID
	post := expect(t, request(a.first, a.user, "POST", path+"/posts", termJSON(core.NewPost{Text: marker, Intent: "finding"})), 200)
	expect(t, request(a.first, a.user, "POST", "/v1/posts/"+post.ID+"/report", `{"category":"accuracy"}`), 200)
	token := func(name string, c *http.Cookie, control bool) string {
		t.Helper()
		p := link(a, control)
		p.User = name
		session := a
		session.admin = c
		return parseSession(t, exchange(a.second, p, approve(t, session, p.Request)), p.Request).Access
	}
	admin, reviewer, member := token("alex", a.admin, false), token("jo", a.reviewer, false), token("sam", a.user, true)
	get := func(token, path string, want int) string {
		t.Helper()
		res := request(a.first, nil, "GET", path, "", "Authorization", "Bearer "+token)
		expect(t, res, want)
		return res.Body.String()
	}
	inbox := func(tok string, n int) string {
		t.Helper()
		s := get(tok, "/v1/incidents", 200)
		var queue core.IncidentPage
		if strings.Contains(s, marker) || json.Unmarshal([]byte(s), &queue) != nil || queue.Open != n || queue.Items == nil || len(queue.Items) != n {
			t.Fatal("unscoped inbox", n)
		}
		if n == 0 {
			return ""
		}
		return queue.Items[0].ID
	}
	id := inbox(admin, 1)
	item := "/v1/incidents/" + id
	get(member, "/v1/incidents", 403)
	get(member, item+"/source", 403)
	if !strings.Contains(get(admin, item+"/source", 200), marker) {
		t.Fatal("missing administrator inspection")
	}
	check := func(visible bool) {
		t.Helper()
		want, n := 404, 0
		if visible {
			want, n = 200, 1
		}
		if visibleID := inbox(reviewer, n); visible && visibleID != id {
			t.Fatal("wrong case")
		}
		for _, suffix := range []string{"/source", "/missions", "/impact"} {
			data := get(reviewer, item+suffix, want)
			if strings.Contains(data, marker) != (visible && suffix == "/source") {
				t.Fatal("wrong disclosure", suffix, visible)
			}
		}
		var grants core.ReviewPage
		if json.Unmarshal([]byte(get(reviewer, "/v1/reviews", 200)), &grants) != nil || grants.Active != n {
			t.Fatal("incorrect live grants")
		}
	}
	check(false)
	grant := expect(t, request(a.first, a.admin, "POST", path+"/reviews", termJSON(map[string]string{"reviewer": "jo", "case": id})), 200)
	check(true)
	readerList := func(bearer, purpose string, want int) string {
		t.Helper()
		res := request(a.first, nil, "POST", "/v1/workspaces/product/thread-readers", termJSON(core.ReaderQuery{Thread: th.ID, Purpose: purpose}), "Authorization", "Bearer "+bearer)
		expect(t, res, want)
		if strings.Contains(res.Body.String(), marker) {
			t.Fatal("reported post text in a reader list")
		}
		return res.Body.String()
	}
	readerList(member, "inspect", 403)
	readerList(reviewer, "inspect", 403)
	readerList(admin, "", 404)
	if !strings.Contains(readerList(admin, "monitor a grant", 200), grant.ID) {
		t.Fatal("active grant absent")
	}
	for _, route := range []string{item + "/resolve", path + "/reviews", "/v1/reviews/" + grant.ID + "/revoke", "/v1/posts/" + post.ID + "/promote"} {
		for _, bearer := range []string{admin, reviewer, member} {
			expect(t, request(a.first, nil, "POST", route, `{"reason":"reviewed"}`, "Authorization", "Bearer "+bearer), 403)
		}
	}
	expect(t, request(a.second, a.admin, "POST", "/v1/reviews/"+grant.ID+"/revoke", `{"reason":"Investigation ended"}`), 200)
	check(false)
	if strings.Contains(readerList(admin, "confirm revocation", 200), grant.ID) {
		t.Fatal("revoked grant in list")
	}
	get(reviewer, item+"/impact/mission/1", 404)
	inspections := func(bearer, purpose string, want int) core.InspectionPage {
		t.Helper()
		res := request(a.first, nil, "POST", "/v1/workspaces/product/thread-inspections",
			termJSON(core.InspectionQuery{Thread: th.ID, Purpose: purpose}), "Authorization", "Bearer "+bearer)
		expect(t, res, want)
		var page core.InspectionPage
		if strings.Contains(res.Body.String(), marker) || want == 200 && json.Unmarshal(res.Body.Bytes(), &page) != nil {
			t.Fatal("wrong inspection projection")
		}
		return page
	}
	inspections(reviewer, "review closed case", 403)
	inspections(member, "review own thread", 403)
	inspections(admin, "", 404)
	prior := inspections(admin, "confirm past use", 200)
	found := false
	for _, e := range prior.Items {
		if e.Actor == "jo" && e.Inspection != nil && e.Inspection.Grant != nil && e.Inspection.Grant.ID == grant.ID && e.Inspection.Grant.Case == id && e.Inspection.Action == "incident" {
			found = true
		}
	}
	if !found {
		t.Fatal("missing historic grant after revocation", prior)
	}
	const logURL = "/v1/workspaces/product/inspection-log"
	const logged = `{"purpose":"Review access summary"}`
	for _, bearer := range []string{member, reviewer} {
		expect(t, request(a.first, nil, "POST", logURL, logged, "Authorization", "Bearer "+bearer), 403)
	}
	expect(t, request(a.second, a.admin, "POST", logURL, `{}`), 400)
	expect(t, request(a.second, a.admin, "POST", logURL+"?before=1", logged), 400)
	res := request(a.first, nil, "POST", logURL, logged, "Authorization", "Bearer "+admin)
	expect(t, res, 200)
	var log core.InspectionLogPage
	if json.Unmarshal(res.Body.Bytes(), &log) != nil || log.Viewers || len(log.Items) == 0 {
		t.Fatal("missing administrative log")
	}
	found = false
	var accessID string
	for _, e := range log.Items {
		if e.Actor == "jo" && e.Thread == th.ID && e.Access == "case" {
			accessID = e.Record
			found = true
		}
	}
	if !found {
		t.Fatal("missing case inspection after revocation", log)
	}
	for _, text := range []string{marker, grant.ID, id, "confirm past use", "Review access summary", "detail", "grant"} {
		if strings.Contains(res.Body.String(), text) {
			t.Fatal("log showed restricted data", text)
		}
	}
	views := request(a.second, a.admin, "POST", logURL, `{"viewers":true,"purpose":"Check audit procedure"}`)
	expect(t, views, 200)
	if strings.Contains(views.Body.String(), th.ID) || strings.Contains(views.Body.String(), "Review access summary") ||
		strings.Contains(views.Body.String(), "thread") {
		t.Fatal("workspace log leaked a thread or purpose")
	}
	// Decode a new response into a new target. Optional fields on a previous
	// slice element survive decoding when its backing array is reused.
	log = core.InspectionLogPage{}
	if json.Unmarshal(views.Body.Bytes(), &log) != nil || !log.Viewers || len(log.Items) != 1 || log.Items[0].Actor != "alex" || log.Items[0].Action != "log" || log.Items[0].Thread != "" {
		t.Fatal("wrong workspace log access history", log)
	}
	readRecord := func(token, record string, want int) core.InspectionRecord {
		t.Helper()
		r := request(a.first, nil, "POST", "/v1/workspaces/product/inspection-record", termJSON(core.InspectionRecordQuery{
			Record: record, Purpose: "Review one receipt",
		}), "Authorization", "Bearer "+token)
		expect(t, r, want)
		var v core.InspectionRecord
		if want == 200 && (json.Unmarshal(r.Body.Bytes(), &v) != nil || v.Record != record || !v.Entry.Private || v.AsOf.IsZero()) {
			t.Fatal("missing record")
		}
		return v
	}
	for _, bearer := range []string{member, reviewer} {
		readRecord(bearer, accessID, 403)
	}
	readRecord(admin, "07", 400)
	readRecord(admin, "9223372036854775807", 404)
	if v := readRecord(admin, accessID, 200); v.Entry.Subject != th.ID || v.Entry.Inspection == nil || v.Entry.Inspection.Grant == nil || v.Entry.Inspection.Grant.ID != grant.ID {
		t.Fatal("wrong historical authorization")
	}
	if v := readRecord(admin, log.Items[0].Record, 200); v.Entry.Detail != "Review access summary" || v.Entry.Kind != "private.log_read" {
		t.Fatal("wrong reason")
	}
	for _, suffix := range []string{"", "?latest=true"} {
		body := get(admin, "/v1/audit"+suffix, 200)
		for _, raw := range []string{"confirm past use", "Investigation ended", "Review one receipt", "Check audit procedure", "Review access summary", grant.ID, `"inspection":`} {
			if strings.Contains(body, raw) {
				t.Fatal("automatic audit exposed inspection details", raw)
			}
		}
		var events []core.AuditItem
		if json.Unmarshal([]byte(body), &events) != nil {
			t.Fatal("unreadable audit")
		}
		var revoked string
		for _, row := range events {
			if row.Kind == "private.review_revoked" {
				revoked = row.Record
			}
		}
		if revoked == "" || !strings.Contains(readRecord(admin, revoked, 200).Entry.Detail, "Investigation ended") {
			t.Fatal("revocation is no longer reviewable")
		}
	}
	history := inspections(admin, "Verify record access", 200)
	seenReceipt := false
	for _, e := range history.Items {
		if e.Inspection != nil && e.Inspection.Action == "receipt" && e.Detail == "Review one receipt" {
			if e.Subject != th.ID || e.Inspection.ReviewedRecord != accessID {
				t.Fatal("receipt lost the thread or original inspection")
			}
			seenReceipt = true
		}
	}
	if !seenReceipt {
		t.Fatal("receipt access missing from thread history")
	}
	if !strings.Contains(get(admin, item+"/source", 200), marker) {
		t.Fatal("admin authority changed")
	}
}

func TestClarifyThroughTwoAPIs(t *testing.T) {
	a := setup(t)
	const path = "/v1/workspaces/product/missions"
	created := expect(t, request(a.first, a.admin, "POST", path, `{"goal":"Compare onboarding over a month."}`), 200)
	base := "/v1/missions/" + created.ID
	route := base + "/commands"
	claim := func() core.Job {
		j, err := a.store.Claim(t.Context(), a.workspace.Scope, func(core.Scope, core.Mission, core.Task) (core.Quote, error) {
			return core.Quote{Provider: "local/test"}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return j
	}
	const body = `{"action":"clarify","revision":1,"generation":2,"text":"Use the June cohort."}`
	expect(t, request(a.second, a.admin, "POST", route, `{"action":"clarify","revision":1,"generation":1,"text":"Use June."}`), 409)
	if err := a.store.Complete(t.Context(), claim(), core.Outcome{Action: core.Action{Kind: "block", Text: "Which month?", Category: "missing_input"}}); err != nil {
		t.Fatal(err)
	}
	expect(t, request(a.second, a.user, "POST", route, body), 403)
	expect(t, request(a.second, a.reviewer, "POST", route, body), 403)
	auth := func(control bool) string {
		p := link(a, control)
		token := parseSession(t, exchange(a.second, p, approve(t, a, p.Request)), p.Request).Access
		return "Bearer " + token
	}
	expect(t, request(a.second, nil, "POST", route, body, "Authorization", auth(false)), 403)
	key := core.ID("reply")
	h := []string{"Authorization", auth(true), "Idempotency-Key", key}
	reply := expect(t, request(a.second, nil, "POST", route, body, h...), 200)
	if reply.ID != created.ID || reply.State != "running" {
		t.Fatal(reply)
	}
	if got := expect(t, request(a.first, nil, "POST", route, body, h...), 200); got.ID != reply.ID || got.State != reply.State {
		t.Fatal(got)
	}
	expect(t, request(a.second, nil, "POST", route, strings.Replace(body, "June", "July", 1), h...), 409)
	expect(t, request(a.first, a.admin, "POST", route, body), 409)
	next := claim()
	if next.Task.Role != "lead" || next.Mission.Revision != 2 || next.Mission.Generation != 3 ||
		next.Mission.Goal != "Compare onboarding over a month.\n\nOwner clarification\nUse the June cohort." {
		t.Fatal(next.Mission)
	}
	if err := a.store.Complete(t.Context(), next, core.Outcome{Action: core.Action{Kind: "block", Text: "Which plans?", Category: "missing_input"}}); err != nil {
		t.Fatal(err)
	}
	expect(t, request(a.first, a.admin, "POST", route, body), 409)
	expect(t, request(a.second, a.admin, "POST", route, `{"action":"clarify","revision":2,"generation":4,"text":"Free plans only."}`), 200)
	j := claim()
	if j.Mission.Revision != 3 || !strings.HasSuffix(j.Mission.Goal, "Free plans only.") {
		t.Fatal(j.Mission)
	}
}

func TestWorkspaceOutcomesTerminalRoute(t *testing.T) {
	r := httptest.NewRequest("GET", "/v1/workspace-outcomes", nil)
	r.Pattern = "GET /v1/workspace-outcomes"
	for _, role := range []string{"", "member", "security", "service", "admin"} {
		for _, control := range []bool{false, true} {
			if (viewer{role: role, control: control}).terminalRoute(r) != (role == "admin") {
				t.Fatal("unexpected access for", role, control)
			}
		}
	}
}

func TestPilotRecordTerminalRoute(t *testing.T) {
	r := httptest.NewRequest("GET", "/v1/missions/id/pilot-record", nil)
	r.Pattern = "GET /v1/missions/{id}/{collection}"
	r.SetPathValue("collection", "pilot-record")
	for _, role := range []string{"", "member", "security", "admin"} {
		if (viewer{role: role}).terminalRoute(r) != (role == "admin") {
			t.Fatal("unexpected access for", role)
		}
	}
}
