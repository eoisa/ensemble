package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/eoisa/isa-harness/internal/core"
)

func TestResponseCLI(t *testing.T) {
	raw := "resp_Receipt-C.D"
	want := core.ResponseQuery{Provider: "openai", SHA256: core.Digest([]byte(raw))}
	var sent atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := sent.Add(1)
		data, _ := io.ReadAll(r.Body)
		var q core.ResponseQuery
		if r.Method != "POST" || r.URL.String() != "/v1/workspaces/studio/model-response" || r.Header.Get("Authorization") != "Bearer test" || json.Unmarshal(data, &q) != nil || q != want || bytes.Contains(data, []byte(raw)) {
			t.Error("wrong request")
		}
		if n == 3 {
			http.Error(w, raw, 404)
			return
		}
		if n == 2 {
			q.SHA256 = core.Digest(nil)
		}
		_ = json.NewEncoder(w).Encode(core.ResponseTrace{Scope: core.Scope{Tenant: "t", Space: "studio"}, ResponseQuery: q, Matches: []core.ResponseMatch{{Attempt: "attempt_1"}}})
	}))
	defer server.Close()
	c := apiClient{server.URL, "studio", "test"}
	var out bytes.Buffer
	run := func(id string, args ...string) error {
		out.Reset()
		return c.modelResponse(t.Context(), args, strings.NewReader(id), &out)
	}
	for _, args := range [][]string{nil, {"openai"}, {"openai", raw}, {"azure", "-"}, {"openai", "-", "extra"}} {
		if err := run(raw, args...); err == nil || strings.Contains(err.Error(), raw) {
			t.Fatal("bad arguments")
		}
	}
	for _, id := range []string{"", "../private", raw + "\nextra", strings.Repeat("a", 97)} {
		if run(id, "openai", "-") == nil {
			t.Fatal("bad ID")
		}
	}
	if sent.Load() != 0 {
		t.Fatal("sent invalid request")
	}
	if err := run(raw+"\r\n", "openai", "-"); err != nil || !strings.Contains(out.String(), "attempt_1") || strings.Contains(out.String(), raw) {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := run(raw, "openai", "-"); err == nil || out.Len() != 0 || strings.Contains(err.Error(), raw) {
			t.Fatal("invalid reply", err)
		}
	}
}
