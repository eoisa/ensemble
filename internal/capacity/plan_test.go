package capacity

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestDeclaredOrigin(t *testing.T) {
	w := sample(2)
	p, err := Declare(w.Owner, Request{Target: 1, After: 3, Seconds: 2}, time.Date(2026, 1, 1, 0, 0, 0, 99, time.FixedZone("site", 120*60)), 1, 1, strings.Repeat("a", 64), time.Second)
	if err != nil || p.Created != "2025-12-31T22:00:00.000000099Z" {
		t.Fatal(p, err)
	}
	w.Plan = p
	for _, gap := range []int64{0, 1, 27} {
		var data bytes.Buffer
		enc := json.NewEncoder(&data)
		ledger, err := New(w)
		if err != nil {
			t.Fatal(err)
		}
		if err = enc.Encode(w); err != nil {
			t.Fatal(err)
		}
		for _, e := range []struct {
			id         string
			start, end int64
		}{{"a", second, 4 * second}, {"b", 4*second + gap, 6 * second}} {
			v := grant(e.id, span(e.start, e.end))
			v.GrantedNS = e.start - 1
			v.UntilNS = e.end + 1
			a := Assignment{Owner: w.Owner, ID: e.id, Attempts: []Attempt{v}}
			a.Shift(p)
			if a.PlanID != p.ID || a.Attempts[0].GrantedNS != e.start-1-3*second || a.Attempts[0].UntilNS != e.end+1-3*second {
				t.Fatal(a)
			}
			if err = ledger.Add(a); err != nil {
				t.Fatal(err)
			}
			if err = enc.Encode(a); err != nil {
				t.Fatal(err)
			}
		}
		got, err := ledger.Summarize(true)
		if err != nil || got.Peak != 1 || got.Population != 2 || got.BelowNS != gap || got.MeetsOverlap != (gap == 0) {
			t.Fatal(got, err)
		}
		again, err := Recount(&data, true)
		if err != nil || !reflect.DeepEqual(got, again) {
			t.Fatal(again, err)
		}
	}
	for i, corrupt := range []func(*Window){
		func(w *Window) { w.Plan.Target++ }, func(w *Window) { w.Target++ },
		func(w *Window) { w.Plan.After++ }, func(w *Window) { w.Plan.Seconds++ },
		func(w *Window) { w.DurationNS-- }, func(w *Window) { w.Plan.ID = "" },
		func(w *Window) { w.MaxGapNS-- }, func(w *Window) { w.Plan.Created = "2026-02-01T10:00:00Z" },
		func(w *Window) { w.Plan.Context = strings.Repeat("0", 64) }, func(w *Window) { w.Plan.Revision++ },
		func(w *Window) { w.Plan.Generation++ }, func(w *Window) { w.Mission = "changed" }, func(w *Window) { w.Principal = "another" },
	} {
		bad := w
		corrupt(&bad)
		if _, err := New(bad); err == nil {
			t.Fatal("altered declaration", i)
		}
	}
	l, _ := New(w)
	for _, other := range []string{"", "wrong"} {
		if err := l.Add(Assignment{Owner: w.Owner, ID: "z", PlanID: other}); err == nil {
			t.Fatal("accepted assignment from another plan")
		}
	}
}
func TestDeclaredLimits(t *testing.T) {
	for _, r := range []Request{{1, 0, 1}, {25000, 3600, 1800}} {
		if r.Validate() != nil {
			t.Fatal(r)
		}
	}
	for _, r := range []Request{{0, 1, 1}, {25001, 11, 1}, {1, -1, 1}, {1, 3601, 1}, {1, 0, 0}, {1, 1, 1801}} {
		if r.Validate() == nil {
			t.Fatal(r)
		}
	}
}
