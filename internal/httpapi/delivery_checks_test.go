package httpapi

import (
	"encoding/json"
	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"net/http"
	"strings"
	"testing"
)

func TestDeliveryCheckAuthorization(t *testing.T) {
	a := setup(t)
	guest := core.Digest([]byte("checker"))
	device := core.DeviceBinding(guest)
	server := func(checker string) http.Handler {
		cfg := &config.Config{Demo: true, Origin: origin, Workspaces: []config.Workspace{a.workspace}}
		h, err := (&Server{Config: cfg, Store: a.store, Evaluators: map[core.Scope]string{a.workspace.Scope: checker}, DeviceBinding: device}).Handler(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	h := server(guest)
	different := server(strings.Repeat("b", 64))
	for _, test := range []struct {
		h       http.Handler
		user    *http.Cookie
		allowed bool
	}{
		{h, a.admin, true}, {h, a.user, false}, {h, a.reviewer, false}, {different, a.admin, false},
	} {
		d := request(test.h, test.user, "GET", "/v1/overview", "")
		var got struct {
			Allowed bool `json:"deliveryChecks"`
			Limits  *struct {
				Cases int `json:"cases"`
			} `json:"deliveryMatrixLimits"`
		}
		if d.Code != 200 || json.Unmarshal(d.Body.Bytes(), &got) != nil || got.Allowed != test.allowed || (got.Limits != nil) != test.allowed || got.Limits != nil && got.Limits.Cases != 2000000 {
			t.Fatal("incorrect offer", d.Code, got)
		}
	}
	view := a.workspace.Scope.Tenant + "/product/alex/admin"
	endpoint := "/v1/missions/" + core.ID("mission") + "/delivery-checks"
	pin := strings.Repeat("a", 64) + "/" + strings.Repeat("b", 64)
	headers := []string{"Content-Type", "application/x-ndjson", "X-Ensemble-View", view, "X-Ensemble-Device", device, "X-Ensemble-Delivery", pin}
	send := func(handler http.Handler, who *http.Cookie, want int, pins ...string) {
		t.Helper()
		// A malformed body would return 400 if an unauthorized request
		// were allowed through to the upload parser.
		resp := request(handler, who, "POST", endpoint, "unreadable-private-data", pins...)
		expect(t, resp, want)
		if strings.Contains(resp.Body.String(), "unreadable-private-data") {
			t.Fatal("echoed upload")
		}
	}
	send(h, a.admin, 404, headers...)
	send(h, a.admin, 404, append(headers[:6:6], "X-Ensemble-Delivery", pin+"/"+strings.Repeat("d", 64))...)
	for _, suffix := range []string{"/", "/bad", "/" + pin} {
		send(h, a.admin, 403, append(headers[:6:6], "X-Ensemble-Delivery", pin+suffix)...)
	}
	send(h, a.admin, 403, headers[:2]...)
	send(h, a.admin, 403, headers[:4]...)
	send(h, a.admin, 403, headers[:6]...)
	send(h, a.admin, 403, append(headers[:6:6], "X-Ensemble-Delivery", "invalid")...)
	send(h, a.user, 409, headers...)
	send(h, a.user, 403, "Content-Type", "application/x-ndjson", "X-Ensemble-View", a.workspace.Scope.Tenant+"/product/sam/member", "X-Ensemble-Device", device, "X-Ensemble-Delivery", pin)
	send(different, a.admin, 403, headers...)
	send(a.first, a.admin, 403, headers...)
	expect(t, request(h, a.admin, "POST", "/v1/workspaces/product/corpora", "placeholder", headers...), 400)
}
