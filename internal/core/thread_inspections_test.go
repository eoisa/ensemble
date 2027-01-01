package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestThreadInspections(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	other := seed(t, s)
	if err := s.Provision(t.Context(), p.Scope, Workspace{ID: p.Space, Budget: 100, MaxWorkers: 10}, []Member{{ID: "second", Name: "Second", Role: "admin"}}); err != nil {
		t.Fatal(err)
	}
	when := time.Date(2031, 1, 1, 12, 0, 0, 0, time.UTC)
	var thread Thread
	var public, grant string
	mustWrite(t, s, p, func(tx *Tx) error {
		tx.Now = when
		a, err := tx.CreateThread(NewThread{Title: "unrelated-title"})
		if err != nil {
			return err
		}
		public = a.ID
		r, err := tx.CreateThread(NewThread{Title: "private-name", Private: true, Members: []string{"sam"}})
		if err != nil {
			return err
		}
		if !tx.get("threads", r.ID, &thread) {
			return ErrMissing
		}
		if _, err := tx.Post(r.ID, NewPost{Text: "private-body", Intent: "finding"}); err != nil {
			return err
		}
		// A legacy reason is untrusted. Never derive identity or a grant from its text.
		tx.record(Event{Kind: "private.inspected", Subject: r.ID, Private: true, Detail: "Case C-1 · legacy"})
		tx.record(Event{Kind: "private.inspected", Subject: "different", Private: true, Detail: "unrelated reason"})
		g, err := tx.GrantReview(r.ID, "zoe", "C-17")
		grant = g.ID
		return err
	})
	page := func(who Principal, id, before, purpose string, want error) InspectionPage {
		t.Helper()
		var got InspectionPage
		err := s.Write(t.Context(), who, func(tx *Tx) error {
			tx.Now = when.Add(50 * time.Minute)
			var e error
			got, e = tx.ThreadInspections(InspectionQuery{Thread: id, Purpose: purpose, Before: before})
			return e
		})
		if !errors.Is(err, want) || want != nil && (got.Thread != "" || len(got.Items) != 0 || got.Next != "") {
			t.Fatal(err, want, got)
		}
		return got
	}
	for _, u := range []string{"sam", "zoe", "bot"} {
		page(Principal{p.Scope, u}, thread.ID, "", "inspect", ErrDenied)
	}
	page(other, thread.ID, "", "inspect", ErrMissing)
	page(p, public, "", "inspect", ErrMissing)
	page(Principal{p.Scope, "second"}, thread.ID, "", "", ErrMissing)
	page(p, thread.ID, "", strings.Repeat("x", 181), ErrInvalid)
	for _, m := range []string{"-1", "0", "01", "200.1", " 5", "+7", "9223372036854775808"} {
		page(p, thread.ID, m, "inspect", ErrInvalid)
	}
	for _, u := range []string{"sam", "zoe"} {
		mustWrite(t, s, Principal{p.Scope, u}, func(tx *Tx) error {
			tx.Now = when.Add(time.Minute)
			if !tx.access(thread, "verify "+u) {
				return ErrDenied
			}
			return nil
		})
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		tx.Now = when.Add(2 * time.Minute)
		if _, err := tx.RevokeReview(grant, "case closed"); err != nil {
			return err
		}
		if !tx.access(thread, "Case C-17 · forged role") {
			return ErrDenied
		}
		return nil
	})
	mustWrite(t, s, Principal{p.Scope, "zoe"}, func(tx *Tx) error {
		tx.Now = when.Add(3 * time.Minute)
		if tx.access(thread, "expired") {
			t.Fatal("expired review")
		}
		return nil
	})
	q := page(p, thread.ID, "", "first inspection", nil)
	if q.Thread != thread.ID || q.Next != "" || len(q.Items) != 3 {
		t.Fatal(q)
	}
	encoded, _ := json.Marshal(q)
	for _, v := range []string{"private-name", "private-body", "unrelated reason", "verify sam", "first inspection", "expired"} {
		if strings.Contains(string(encoded), v) {
			t.Fatal(v, q)
		}
	}
	a, r, l := q.Items[0], q.Items[1], q.Items[2]
	if a.Actor != p.User || a.Inspection == nil || a.Inspection.Role != "admin" || a.Inspection.Grant != nil || !a.Inspection.Participant || a.Inspection.Action != "forum" || l.Inspection != nil {
		t.Fatal(a, l)
	}
	if r.Actor != "zoe" || r.Inspection == nil || r.Inspection.Role != "security" || r.Inspection.Participant || r.Inspection.Grant == nil {
		t.Fatal(r)
	}
	g := r.Inspection.Grant
	if g.ID != grant || g.Case != "C-17" || g.Approver != p.User || g.Reviewer != "zoe" || g.Thread != thread.ID || !g.Expires.Equal(when.Add(time.Hour)) {
		t.Fatal(g)
	}
	next := page(Principal{p.Scope, "second"}, thread.ID, "", "review history", nil)
	if len(next.Items) != 4 || next.Items[0].Inspection.Action != "history" || next.Items[0].Detail != "first inspection" {
		t.Fatal(next)
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		for i := 0; i < InspectionLimit*2; i++ {
			if !tx.access(thread, fmt.Sprintf("look %d", i)) {
				return ErrDenied
			}
		}
		return nil
	})
	seen := map[int64]bool{}
	var last int64
	marker := ""
	for i := 0; i < 3; i++ {
		v := page(p, thread.ID, marker, "walking pages", nil)
		if len(v.Items) == 0 || len(v.Items) > InspectionLimit || (i < 2) != (v.Next != "") {
			t.Fatal(i, v)
		}
		for _, e := range v.Items {
			if e.Subject != thread.ID || e.Detail == "walking pages" || seen[e.Seq] || last != 0 && e.Seq >= last {
				t.Fatal(e)
			}
			seen[e.Seq] = true
			last = e.Seq
		}
		marker = v.Next
	}
	if len(seen) != InspectionLimit*2+5 {
		t.Fatal(len(seen))
	}
}

func TestThreadInspectionBurst(t *testing.T) {
	if os.Getenv("ENSEMBLE_SCALE_TEST") != "yes" {
		t.Skip("use make inspection-drill")
	}
	s := database(t)
	p := seed(t, s)
	const count = 35000
	const target = "thread_exact"
	mustWrite(t, s, p, func(tx *Tx) error {
		first := tx.Head()
		tx.exec(`INSERT INTO ensemble.events(tenant,space,seq,mission,data)
   SELECT $1,$2,$3::bigint+i,'',jsonb_build_object(
   'kind','private.inspected','actor','alex','seq',$3::bigint+i,'private',true,
   'subject',CASE WHEN i=2 THEN $4::text ELSE 'thread_'||(i % 1024) END,
   'detail','inspection','at',now())
   FROM generate_series(1,$5::int) i`, p.Tenant, p.Space, first, target, count)
		tx.exec("UPDATE ensemble.workspaces SET cursor=cursor+$1", count)
		return tx.failure
	})
	check := func(tx *Tx) error {
		var result []struct {
			Plan struct {
				Rows  int `json:"Actual Rows"`
				Hits  int `json:"Shared Hit Blocks"`
				Reads int `json:"Shared Read Blocks"`
			} `json:"Plan"`
		}
		if err := tx.db.QueryRow(tx.ctx, "EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) "+inspectionRows, p.Tenant, p.Space, target, tx.Head()+1, InspectionLimit+1).Scan(&result); err != nil {
			return err
		}
		if len(result) != 1 {
			return errors.New("missing inspection plan")
		}
		v := result[0].Plan
		if v.Rows != 1 || v.Hits+v.Reads < 1 || v.Hits+v.Reads > 150 {
			return fmt.Errorf("inspection scan exceeded limit or lost old event %+v", v)
		}
		t.Logf("one early inspection among %d private events · %d page visits", count, v.Hits+v.Reads)
		for _, style := range []string{"force_custom_plan", "force_generic_plan"} {
			tx.exec("SET LOCAL plan_cache_mode = " + style)
			for _, kind := range []string{"private.inspected", "private.log_read"} {
				n := InspectionLimit + 1
				if kind == "private.log_read" {
					n = 0
				}
				if err := tx.db.QueryRow(tx.ctx, "EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) "+inspectionLogQuery(kind == "private.log_read"), p.Tenant, p.Space, tx.Head()-count/2, InspectionLimit+1).Scan(&result); err != nil {
					return err
				}
				if len(result) != 1 {
					return errors.New("missing inspection log plan")
				}
				v := result[0].Plan
				if v.Rows != n || v.Hits+v.Reads > 150 {
					return fmt.Errorf("inspection log scan %s %s %+v", style, kind, v)
				}
				t.Logf("workspace log %s %s · %d rows · %d page visits", style, kind, n, v.Hits+v.Reads)
			}
		}
		return tx.failure
	}
	ctx := t.Context()
	if err := s.View(ctx, p, check); err != nil {
		t.Fatal(err)
	}
	admin, err := pgx.Connect(ctx, os.Getenv("ENSEMBLE_ADMIN_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	if !strings.HasPrefix(admin.Config().Database, "ensemble_drill_") {
		t.Fatal("requires a fresh disposable database")
	}
	if _, err = admin.Exec(ctx, "ANALYZE ensemble.events"); err != nil {
		t.Fatal(err)
	}
	t.Log("After ANALYZE")
	if err := s.View(ctx, p, check); err != nil {
		t.Fatal(err)
	}
}
