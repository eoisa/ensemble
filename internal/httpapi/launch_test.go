package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
)

func TestPreviewLaunchOnTwoServers(t *testing.T) {
	a := setup(t)
	const root = "/v1/workspaces/product/"
	const check = root + "mission-preview"
	const submit = root + "missions"
	server := func(binding string) http.Handler {
		cfg := &config.Config{Demo: true, Origin: origin, Workspaces: []config.Workspace{a.workspace}}
		h, err := (&Server{Config: cfg, Store: a.store, DeviceBinding: binding}).Handler(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	first, second, changed := server("checked-module"), server("checked-module"), server("other-module")
	q := core.NewMission{Mode: core.Local, LocalModel: core.DeviceModel, Goal: "Inspect our private feature", Deliverable: "report"}
	body := func() string {
		b, err := json.Marshal(q)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	expect(t, request(first, a.user, "POST", check, body()), 403)
	expect(t, request(first, a.admin, "POST", "/v1/workspaces/other/mission-preview", body()), 404)
	expect(t, request(first, a.admin, "POST", check, body(), "Origin", "https://invalid.test"), 403)
	expect(t, request(first, a.admin, "POST", check, body(), "X-Isa-View", "wrong"), 409)
	expect(t, request(a.first, a.admin, "POST", check, body()), 403)
	expect(t, request(first, a.admin, "POST", check, `{"mode":"local","goal":"unchecked"}`), 403)
	expect(t, request(first, a.admin, "POST", check, `{"mode":"local","balance":123}`), 400)
	var id string
	for _, h := range []http.Handler{first, second} {
		w := request(h, a.admin, "POST", check, body())
		expect(t, w, 200)
		var review core.LaunchPreview
		if err := json.Unmarshal(w.Body.Bytes(), &review); err != nil || review.ID == "" || (id != "" && id != review.ID) || review.LocalCalls != core.DeviceCalls || review.LeadReserve != 0 ||
			review.Files < 1 || review.Snapshot == "" || review.Publish || review.Deliverable != "report" || review.LeadStatus != "no_checkin" || review.RecentWorkers != 0 || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("unexpected preview %+v, %v, %s", review, err, w.Header().Get("Cache-Control"))
		}
		for _, s := range []string{"checked-module", q.Goal, a.admin.Value} {
			if bytes.Contains(w.Body.Bytes(), []byte(s)) {
				t.Fatal("sensitive value in preview")
			}
		}
		id = review.ID
	}
	q.PreviewID = id
	expect(t, request(second, a.admin, "POST", check, body()), 403)
	expect(t, request(changed, a.admin, "POST", submit, body()), 400)
	expect(t, request(first, a.user, "POST", submit, body()), 403)
	key := []string{"Idempotency-Key", "submit-preview"}
	receipt := expect(t, request(second, a.admin, "POST", submit, body(), key...), 200)
	if retry := expect(t, request(first, a.admin, "POST", submit, body(), key...), 200); receipt.ID == "" || receipt.ID != retry.ID {
		t.Fatal("duplicate start")
	}
	q.PreviewID = ""
	expect(t, request(first, a.admin, "POST", submit, body(), key...), 409)
	w := request(first, a.admin, "GET", "/v1/missions/"+receipt.ID, "")
	expect(t, w, 200)
	var d core.Detail
	if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil || d.Mission.PreviewID != id || d.Counts.Total != 1 {
		t.Fatal("missing launch match", err)
	}
}
