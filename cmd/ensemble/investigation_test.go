package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/eoisa/ensemble/internal/core"
)

func TestInvestigateInput(t *testing.T) {
	id := core.ID("mission")
	previous := core.Mission{ID: id, Mode: core.Local, LocalModel: core.DeviceModel, Revision: 2, Generation: 5, State: "delivered", BaseBudget: 200, Budget: 800, Snapshot: "latest", Forum: true, Publish: true, Goal: "An unrelated goal", Result: "Do not send this."}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/v1/missions/"+id {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		m := previous
		if r.Header.Get("Authorization") == "Bearer other" {
			m.Mode = core.Connected
		}
		if err := json.NewEncoder(w).Encode(core.Detail{Mission: m}); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	t.Setenv("ENSEMBLE_SNAPSHOT", "other")
	c := apiClient{origin: server.URL, space: "product", token: "local"}
	args := []string{id, "--device", "-"}
	q, err := c.investigation(t.Context(), args, strings.NewReader("Check the sign-in return.\r\n"))
	want := core.MissionRef{ID: id, Revision: 2, Generation: 5}
	if err != nil || q.InvestigationOf == nil || *q.InvestigationOf != want || q.Snapshot != previous.Snapshot || q.Budget != 200 || q.Mode != core.Local || q.LocalModel != core.DeviceModel ||
		q.Forum || q.Publish || q.Deliverable != "report" || q.Goal != "Check the sign-in return." {
		t.Fatal(err, q)
	}
	for _, bad := range [][]string{nil, {id, "text"}, {"../other", "--device", "text"}, {id, "--connected", "text"}, {id, "--device", " "}, args} {
		if _, err := c.investigation(t.Context(), bad, strings.NewReader(strings.Repeat("x", 4001))); err == nil {
			t.Fatal("invalid request", bad)
		}
	}
	c.token = "other"
	if _, err := c.investigation(t.Context(), args, strings.NewReader("Check.")); err == nil {
		t.Fatal("provider mode changed")
	}
}
