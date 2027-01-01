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

	"github.com/eoisa/ensemble/internal/capacity"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/workset"
)

func TestDeliveryClient(t *testing.T) {
	var saved reviewReceipt
	if json.Unmarshal(deliveryArchive(t, "accepted.json"), &saved) != nil || saved.Fleet == nil {
		t.Fatal("missing proof")
	}
	result := *saved.Fleet
	body := deliveryArchive(t, "additional.ndjson")
	template, err := workset.Parse(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	run := &deliveryRun{raw: body, template: template, approval: deliveryApproval{Manifest: template.Manifest()}, diagnostics: io.Discard}
	scope := solvePreview{Actor: "alex", Tenant: "pilot-northstar", Workspace: "product", Checker: saved.Checker, Approval: core.Digest([]byte("mission scope"))}
	patch := core.PatchExport{Mission: saved.Mission, Revision: 1, Candidate: saved.Candidate, Verdict: saved.Verdict, Digest: saved.PatchSHA256}
	m := core.Mission{ID: result.Mission, Owner: scope.Actor, Mode: core.Evaluation, Snapshot: saved.Snapshot, State: "delivered", Revision: 1, Corpus: &result.Profile, Tally: &result.Grades, Verifies: &result.Delivery}
	control := core.Intervals{Revision: 1}
	var rows []capacity.Assignment
	trace := json.NewDecoder(bytes.NewReader(deliveryArchive(t, "accepted-trace.ndjson")))
	if err := trace.Decode(&control.Window); err != nil {
		t.Fatal(err)
	}
	for {
		var item capacity.Assignment
		if err := trace.Decode(&item); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, item)
	}
	set, err := workset.Parse(bytes.NewReader(deliveryArchive(t, "accepted.ndjson")))
	if err != nil {
		t.Fatal(err)
	}
	var failure atomic.Value
	failure.Store("lost")
	var first atomic.Value
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fail := failure.Load().(string)
		enc := json.NewEncoder(w)
		if r.Header.Get("Authorization") != "Bearer app" {
			t.Error("wrong role")
			http.NotFound(w, r)
			return
		}
		switch r.URL.Path {
		case "/v1/missions/" + patch.Mission + "/delivery-checks":
			raw, err := io.ReadAll(r.Body)
			key := r.Header.Get("Idempotency-Key")
			if err != nil || r.Method != "POST" || !bytes.Equal(raw, body) ||
				!strings.HasPrefix(key, "check-") || r.Header.Get("X-Ensemble-View") != "pilot-northstar/product/alex/admin" ||
				r.Header.Get("X-Ensemble-Device") != core.DeviceBinding(saved.Checker) || r.Header.Get("X-Ensemble-Delivery") != patch.Pin()+"/"+set.Manifest().Digest {
				t.Error("incorrect request pins")
			}
			if fail == "lost" {
				first.Store(key)
				http.Error(w, "lost receipt", 503)
				return
			}
			if first.Load() != key {
				t.Error("unstable command key")
			}
			manifest := set.Manifest()
			if fail == "wrong file" {
				manifest.Program = template.Manifest().Program
			}
			_ = enc.Encode(map[string]any{"id": result.Mission, "manifest": manifest})
		case "/v1/missions/" + m.ID:
			copy := m
			link := *copy.Verifies
			copy.Verifies = &link
			switch fail {
			case "withdrawn":
				copy.Withheld = 1
			case "new verdict":
				copy.Verifies.Verdict = core.ID("artifact")
			case "other owner":
				copy.Owner = "other"
			case "new revision":
				copy.Revision++
			case "action":
				copy.Publish = true
			case "payment":
				copy.Held = 1
			case "missing result":
				copy.Tally = nil
			case "pending":
				copy.State = "running"
			}
			_ = enc.Encode(map[string]any{"mission": copy})
		case "/v1/missions/" + m.ID + "/intervals":
			next := control
			switch r.URL.Query().Get("after") {
			case "":
				next.Items = rows[:10]
				next.Next = rows[9].ID
				if fail == "short" {
					next.Next = ""
				}
				if fail == "cursor" {
					next.Next = rows[10].ID
				}
			case rows[9].ID:
				next.Items = rows[10:]
				if fail == "rewrite" {
					next.Window.Final.Passed--
				}
				if fail == "revision" {
					next.Revision++
				}
				if fail == "disconnect" {
					http.Error(w, "incomplete", 503)
					return
				}
			default:
				t.Error("wrong cursor")
				http.NotFound(w, r)
				return
			}
			_ = enc.Encode(next)
		default:
			t.Error("unexpected request")
			http.NotFound(w, r)
		}
	})
	server := httptest.NewServer(handler)
	defer server.Close()
	c := apiClient{origin: server.URL, space: "product", token: "app"}
	for _, f := range []string{"lost", "wrong file", ""} {
		failure.Store(f)
		if id, err := c.startDelivery(t.Context(), scope, patch, run, set.Manifest()); (err == nil) != (f == "") || err == nil && id != result.Mission {
			t.Fatal(f, id, err)
		}
	}
	for _, f := range []string{"withdrawn", "new verdict", "other owner", "new revision", "action", "payment", "missing result", "pending", ""} {
		failure.Store(f)
		if grades, err := c.waitDelivery(t.Context(), scope, result, false); (err == nil) != (f == "") || err == nil && grades != result.Grades {
			t.Fatal(f, err)
		}
	}
	for _, f := range []string{"short", "cursor", "rewrite", "revision", "disconnect", ""} {
		failure.Store(f)
		summary, grades, err := c.deliveryGrades(t.Context(), result.Mission, set)
		if (err == nil) != (f == "") || err == nil && (len(grades) != 48 || summary.Window.Final != result.Grades) {
			t.Fatal(f, err)
		}
	}
}
