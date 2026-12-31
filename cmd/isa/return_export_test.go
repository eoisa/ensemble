package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
)

func TestReturnExport(t *testing.T) {
	const id = "mission_whole"
	const n = core.ReturnPageSize + 7
	now := time.Unix(1710000000, 0).UTC()
	last := now.Add(time.Second)
	for _, trial := range []string{"complete", "none", "revoked", "short", "repeat", "another", "task", "header", "work", "open", "missing", "clock", "cursor", "unconfirmed", "too many", "liability", "malformed", "bad bill", "unreported", "unresolved", "resolution", "totals", "old stamp", "same stop", "negative"} {
		t.Run(trial, func(t *testing.T) {
			count := n
			if trial == "none" {
				count = 0
			}
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/v1/missions/"+id+"/recall" || r.URL.Query().Get("generation") != "2" || r.URL.Query().Get("export") != "returns" || r.Header.Get("Authorization") != "Bearer sample" {
					t.Error("wrong operation")
					w.WriteHeader(400)
					return
				}
				at := 0
				if after := r.URL.Query().Get("after"); after != "" {
					if after != fmt.Sprintf("attempt_%05d", core.ReturnPageSize-1) {
						t.Error("followed wrong marker")
						w.WriteHeader(400)
						return
					}
					if trial == "revoked" {
						w.WriteHeader(403)
						return
					}
					at = core.ReturnPageSize
				}
				receipt := core.Recall{Mission: id, Revision: 3, Generation: 2, Actor: "alex", State: "paused", StartedAt: now, LockedAt: now, FencedAt: now, Assigned: count, Returned: count, UnknownBills: 1, AtRisk: 12}
				if count != 0 {
					receipt.LastReturn = &last
					receipt.LastResolution = &last
					receipt.Maximum = 1
				}
				receipt.Work.Revision = 3
				for i := at; i < min(count, at+core.ReturnPageSize); i++ {
					a := core.RecalledWork{Task: fmt.Sprintf("task_%05d", i), Attempt: fmt.Sprintf("attempt_%05d", i), ReturnedAt: &last, Bill: "settled"}
					switch i {
					case 0:
						a.Resolution, a.ResolvedAt = "maximum", &last
					case 1:
						a.Bill = "unknown"
					}
					receipt.Work.Items = append(receipt.Work.Items, a)
				}
				if at+core.ReturnPageSize < count {
					receipt.Work.Next = receipt.Work.Items[core.ReturnPageSize-1].Attempt
				}
				if at == 0 && trial == "cursor" {
					receipt.Work.Next = "wrong"
				}
				if at > 0 {
					first := &receipt.Work.Items[0]
					switch trial {
					case "short":
						receipt.Work.Items = receipt.Work.Items[1:]
					case "repeat":
						first.Attempt = "attempt_00000"
					case "another":
						receipt.Mission = "mission_other"
					case "task":
						first.Task = "task_00000"
					case "header":
						receipt.Generation++
					case "work":
						receipt.Work.Revision++
					case "open":
						receipt.Returned--
					case "missing":
						first.Bill = "missing"
					case "clock":
						receipt.LastReturn = &now
					case "unconfirmed":
						first.ReturnedAt = nil
					case "too many":
						receipt.Assigned = 35001
					case "liability":
						receipt.AtRisk = 0
					case "bad bill":
						first.Bill = "held"
					case "unreported":
						first.Bill = "unknown"
					case "unresolved":
						first.Bill, first.Resolution, first.ResolvedAt = "unknown", "worker", &last
					case "resolution":
						first.Resolution = "worker"
					case "totals":
						first.Resolution, first.ResolvedAt = "maximum", &last
					case "old stamp":
						old := now.Add(-time.Second)
						first.Resolution, first.ResolvedAt = "worker", &old
					case "same stop":
						receipt.Previous = 2
					case "negative":
						receipt.UnknownEffects = -1
					case "malformed":
						fmt.Fprint(w, "[]")
						return
					}
				}
				if err := json.NewEncoder(w).Encode(receipt); err != nil {
					t.Error(err)
				}
			})
			server := httptest.NewServer(handler)
			defer server.Close()
			var out bytes.Buffer
			client := apiClient{origin: server.URL, token: "sample"}
			err := client.exportReturns(t.Context(), id, 2, &out)
			if trial == "complete" || trial == "none" {
				var got core.Recall
				if err != nil || json.Unmarshal(out.Bytes(), &got) != nil || got.AtRisk != 12 || got.UnknownBills != 1 || got.Work.Revision != 3 || len(got.Work.Items) != count || got.Work.Next != "" {
					t.Fatal("incomplete export", err, got.Assigned)
				}
			} else if err == nil || out.Len() != 0 {
				t.Fatal("partial output", err, out.Len())
			}
		})
	}
}
