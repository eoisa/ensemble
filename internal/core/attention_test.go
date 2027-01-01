package core

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"
)

func attentionFor(t *testing.T, s *Store, p Principal, kind, after string, offset time.Duration) AttentionPage {
	t.Helper()
	var a AttentionPage
	err := s.View(t.Context(), p, func(tx *Tx) error {
		tx.Now = tx.Now.Add(offset)
		var err error
		a, err = tx.Attention(kind, after)
		if err == nil && kind != "paused" && after == "" && tx.NeedsAttention() != (len(a.Items) > 0) {
			t.Fatal("inconsistent alert", a)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}
func TestAttentionOwnership(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	q := seed(t, s)
	user := Principal{p.Scope, "sam"}
	id := makeMission(t, s, user, 5*Micro, false)
	runCommand(t, s, p, id, Control{Action: "pause"})
	if len(attentionFor(t, s, user, "paused", "", 0).Items) != 1 || len(attentionFor(t, s, user, "required", "", 0).Items) != 0 {
		t.Fatal("ordinary pause must be separate")
	}
	// An administrator can propose an increase, only Sam can accept it.
	for i := range 2 {
		runCommand(t, s, p, id, Control{Action: "budget", Proposed: int64(6+i) * Micro, Text: "private explanation"})
	}
	out := attentionFor(t, s, user, "", "", 0)
	if len(out.Items) != 1 || out.Items[0].Mission != id || out.Items[0].Kind != "approval" || out.Items[0].Due == nil || out.Items[0].Goal != "Test execution" || out.Next != "" {
		t.Fatal(out)
	}
	if len(attentionFor(t, s, user, "paused", "", 0).Items) != 0 {
		t.Fatal("double listed")
	}
	for _, other := range []Principal{p, {p.Scope, "zoe"}, q, {q.Scope, "sam"}} {
		if len(attentionFor(t, s, other, "", "", 0).Items) != 0 {
			t.Fatal("cross owner alert", other)
		}
		if err := s.View(t.Context(), other, func(tx *Tx) error { _, e := tx.Attention("", id); return e }); !errors.Is(err, ErrMissing) {
			t.Fatal(err)
		}
	}
	for _, u := range []string{"", "bot"} {
		if err := s.View(t.Context(), Principal{p.Scope, u}, func(tx *Tx) error { _, e := tx.Attention("", ""); return e }); !errors.Is(err, ErrDenied) {
			t.Fatal(err)
		}
	}
	if len(attentionFor(t, s, user, "required", "", 16*time.Minute).Items) != 0 || len(attentionFor(t, s, user, "paused", "", 16*time.Minute).Items) != 1 {
		t.Fatal("request expired without a write")
	}
	for i, d := range inspect(t, s, user, id).Decisions {
		mustWrite(t, s, user, func(tx *Tx) error { _, err := tx.Respond(d.ID, Response{Accept: i == 1, Digest: d.Digest}); return err })
		if len(attentionFor(t, s, user, "required", "", 0).Items) != 1-i {
			t.Fatal("unreviewed or stale request")
		}
	}
	if len(attentionFor(t, s, user, "paused", "", 0).Items) != 1 {
		t.Fatal("approval silently unpaused")
	}
	runCommand(t, s, user, id, Control{Action: "budget", Proposed: 9 * Micro, Text: "new request"})
	runCommand(t, s, user, id, Control{Action: "resume"})
	if len(attentionFor(t, s, user, "", "", 0).Items) != 0 {
		t.Fatal("request survived generation")
	}
}

func TestAttentionOutstanding(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, 200, false)
	j := take(t, s, p, 90)
	if err := s.Complete(t.Context(), j, Outcome{Uncertain: true}); err != nil {
		t.Fatal(err)
	}
	check := func(charges int, res int64, writes int, state string) {
		t.Helper()
		a := attentionFor(t, s, p, "", "", 0)
		if len(a.Items) != 1 {
			t.Fatal(a)
		}
		r := a.Items[0]
		if r.Mission != id || r.Kind != "receipt" || r.Charges != charges || r.Reserved != res || r.Writes != writes || r.State != state {
			t.Fatal(r)
		}
	}
	check(1, 90, 0, "paused")
	e := Effect{ID: "git", Mission: id, State: "unknown", Target: "1-change", Detail: "private response"}
	mustWrite(t, s, p, func(tx *Tx) error { tx.save("effects", e.ID, e, id); tx.save("effects", e.ID, e, id); return nil })
	runCommand(t, s, p, id, Control{Action: "stop"})
	check(1, 90, 1, "cancelled")
	mustWrite(t, s, p, func(tx *Tx) error {
		_, err := tx.ReconcileExpense(j.Task.Attempt, "accept reserved maximum")
		return err
	})
	check(0, 0, 1, "cancelled")
	mustWrite(t, s, p, func(tx *Tx) error { e.State = "confirmed"; tx.save("effects", e.ID, e, id); return nil })
	if len(attentionFor(t, s, p, "", "", 0).Items) != 0 {
		t.Fatal("resolved receipt persisted")
	}
}

func attentionHistory(tx *Tx, n int) {
	tx.exec(`INSERT INTO ensemble.missions(tenant,space,id,data)
 SELECT $1,$2,'job_'||n,jsonb_build_object(
 'id','job_'||n,'owner',CASE WHEN n%100=0 THEN 'sam' ELSE 'alex' END,
 'created',$3::timestamptz+n*interval '1 second','updated',$3::timestamptz+n*interval '1 second',
 'expires',$3::timestamptz+interval '2 days','revision',1,'generation',1,
 'withheldThrough',CASE WHEN n=1 THEN 1 ELSE 0 END,'goal',repeat('x',250),
 'state',CASE WHEN n<=30 OR n%100=0 THEN 'blocked' WHEN n<=52 THEN 'paused' ELSE 'delivered' END)
 FROM generate_series(1,$4::int) n`, tx.Tenant, tx.Space, tx.Now.Add(-10*time.Hour), n)
	tx.exec(`INSERT INTO ensemble.decisions(tenant,space,id,mission,data)
 SELECT $1,$2,'approval_'||n,'job_'||n,jsonb_build_object('id','approval_'||n,'mission','job_'||n,
 'state','pending','generation',1,'revision',1,'expires',$3::timestamptz+(60-n)*interval '1 minute')
 FROM generate_series(31,43) n`, tx.Tenant, tx.Space, tx.Now)
	tx.exec(`INSERT INTO ensemble.effects(tenant,space,id,mission,data)
 SELECT $1,$2,'remote_'||n,'job_'||n,jsonb_build_object('id','remote_'||n,'mission','job_'||n,
 'target','1-change','state','unknown') FROM generate_series(1,14) n`, tx.Tenant, tx.Space)
}
func TestAttentionHistory(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	mustWrite(t, s, p, func(tx *Tx) error { attentionHistory(tx, 260); return nil })
	var rows []AttentionRow
	after := ""
	for i := range 4 {
		a := attentionFor(t, s, p, "required", after, 0)
		rows = append(rows, a.Items...)
		after = a.Next
		if (after == "") != (i == 3) {
			t.Fatal(i, len(rows), a.Next)
		}
	}
	if len(rows) != 43 || !rows[0].Withheld || rows[0].Goal != "" || len(rows[1].Goal) != 160 {
		t.Fatal("wrong size or title", len(rows), rows[0])
	}
	for i, r := range rows {
		want, kind := i+1, "receipt"
		if i >= 27 {
			want, kind = i-12, "blocked"
		} else if i >= 14 {
			want, kind = 57-i, "approval"
		}
		if r.Kind != kind || r.Mission != fmt.Sprint("job_", want) {
			t.Fatal(i, r)
		}
	}
	if a := attentionFor(t, s, p, "paused", "", 0); len(a.Items) != 9 || a.Items[0].Mission != "job_44" {
		t.Fatal(a)
	}
	for _, x := range []struct {
		kind, after string
		err         error
	}{{"paused", "job_39", ErrMissing}, {"", "job_60", ErrMissing}, {"team", "", ErrInvalid}, {"", "../", ErrInvalid}} {
		err := s.View(t.Context(), p, func(tx *Tx) error { _, e := tx.Attention(x.kind, x.after); return e })
		if !errors.Is(err, x.err) {
			t.Fatal(err, x)
		}
	}
}

func TestAttentionBurst(t *testing.T) {
	if os.Getenv("ENSEMBLE_SCALE_TEST") != "yes" {
		t.Skip("make scale")
	}
	s := database(t)
	p := seed(t, s)
	rollback := errors.New("end review queue drill")
	err := s.Write(t.Context(), p, func(tx *Tx) error {
		tx.exec("SET LOCAL plan_cache_mode=force_generic_plan")
		attentionHistory(tx, 35000)
		if tx.failure != nil {
			return tx.failure
		}
		reads := func() int64 {
			var n int64
			tx.read(`SELECT sum(coalesce(idx_tup_fetch,0)+seq_tup_read)::bigint FROM pg_stat_xact_user_tables WHERE schemaname='ensemble' AND relname IN ('missions','owner_attention','expenses','decisions','effects')`, &n)
			return n
		}
		for _, q := range []struct {
			kind, marker string
			size         int
		}{{"", "", 12}, {"", "job_13", 12}, {"", "job_32", 12}, {"", "job_26", 4}, {"paused", "", 9}} {
			before := reads()
			a, err := tx.Attention(q.kind, q.marker)
			if err != nil {
				return err
			}
			if len(a.Items) != q.size || !tx.NeedsAttention() {
				t.Fatal(q, len(a.Items))
			}
			n := reads() - before
			t.Logf("35,000 missions, %s after %s returned %d in %d row reads including badge", q.kind, q.marker, len(a.Items), n)
			if n > 300 {
				t.Fatal("history scan", n)
			}
		}
		// The check-in card is visible for as long as a reviewer keeps
		// the workspace open. An idle fleet must skip old missions entirely.
		observe := func(running, publishing int) {
			before := reads()
			fleet, err := tx.Fleet("")
			if err != nil || !fleet.CheckinSummaryValid() || fleet.Demand.Running != running ||
				fleet.Demand.Publishing != publishing || fleet.Demand.TaskGap != (running > 0) || fleet.Demand.PublisherGap != (publishing > 0) {
				t.Fatal("wrong process demand", fleet.Demand, err)
			}
			n := reads() - before
			t.Logf("35,000 missions, stage counts %d / %d in %d mission and review row reads", running, publishing, n)
			if n > int64(running+publishing+12) {
				t.Fatal("check-in history scan", n)
			}
		}
		poll := func(running, publishing int) {
			before := reads()
			a := list[Mission](tx, runningMissions)
			afterClaims := reads()
			var pending bool
			tx.read(publishingExists, &pending)
			afterPeek := reads()
			b := list[Mission](tx, publishingMissions)
			end := reads()
			t.Logf("35,000 missions, scheduler %d, publication peek %d, publication queue %d row reads", afterClaims-before, afterPeek-afterClaims, end-afterPeek)
			if tx.failure != nil || len(a) != running || len(b) != publishing || pending != (publishing > 0) {
				t.Fatal("wrong worker queue", len(a), len(b), pending, tx.failure)
			}
			if end-before > int64(running+publishing+24) {
				t.Error("idle worker scanned prior missions")
			}
		}
		poll(0, 0)
		observe(0, 0)
		tx.exec(`UPDATE ensemble.missions SET data=jsonb_set(data,'{state}',to_jsonb(
		 CASE WHEN id='job_101' THEN 'publishing'::text ELSE 'running' END))
		 WHERE tenant=$1 AND space=$2 AND id IN (
		   SELECT 'job_'||n FROM generate_series(101,601) n)`, tx.Tenant, tx.Space)
		poll(500, 1)
		observe(CheckinCountLimit, 1)
		tx.Actor.ID = "zoe"
		before := reads()
		a, err := tx.Attention("", "")
		if err != nil {
			return err
		}
		if len(a.Items) != 0 || tx.NeedsAttention() || reads()-before > 150 {
			t.Fatal("empty owner scanned history")
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}
