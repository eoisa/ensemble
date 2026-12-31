package core

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

func readFleet(t *testing.T, s *Store, p Principal, age time.Duration, after string) Fleet {
	t.Helper()
	var f Fleet
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		tx.Now = tx.Now.Add(age)
		var err error
		f, err = tx.Fleet(after)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestWorkerCheckins(t *testing.T) {
	ctx := t.Context()
	s, d, e := database(t), deployment(), deployment()
	a := install(t, s, d, false)
	b := install(t, s, e, false)
	api := Principal{d.Scope, "admin"}
	ops := Principal{e.Scope, "security"}
	shared, err := database(t).Bind(ctx, []Deployment{d, e})
	if err != nil {
		t.Fatal(err)
	}
	head := func() int64 {
		var n int64
		if err := s.View(ctx, api, func(tx *Tx) error { n = tx.Head(); return tx.failure }); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := head()
	for _, err := range []error{s.ReportWorker(ctx, d.Scope, 1, 1), b.ReportWorker(ctx, d.Scope, 4, 0)} {
		if !errors.Is(err, ErrDenied) {
			t.Fatal("unbound check-in", err)
		}
	}
	for _, args := range [][2]int{{0, 0}, {513, 4}, {2, 3}, {1, -1}} {
		if !errors.Is(a.ReportWorker(ctx, d.Scope, args[0], args[1]), ErrInvalid) {
			t.Fatal("accepted", args)
		}
	}
	for _, err := range []error{a.ReportWorker(ctx, d.Scope, 512, 511), a.ReportWorker(ctx, d.Scope, 512, 7), shared.ReportWorker(ctx, d.Scope, 10, 2), shared.ReportWorker(ctx, e.Scope, 10, 5)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if n := head(); n != before {
		t.Fatal("check-in woke event consumers", before, n)
	}
	f := readFleet(t, s, api, 0, "")
	g := readFleet(t, s, ops, 0, "")
	if f.Recent != 2 || f.Quiet != 0 || f.SharedSlots != 10 || f.ExclusiveSlots != 512 || f.Assigned != 9 || len(f.Items) != 2 || g.Recent != 1 || g.SharedSlots != 10 || g.Assigned != 5 || g.ExclusiveSlots != 0 || len(g.Items) != 1 {
		t.Fatal(f, g)
	}
	for _, item := range f.Items {
		if item.PoolTag != "shared" || !item.Recent || !executorID.MatchString(item.Executor) || item.Executor == g.Items[0].Executor || item.Shared != (item.Slots == 10) {
			t.Fatal("identity leak", item, g)
		}
	}
	mid := makeMission(t, a, api, 2500, false)
	j := take(t, a, api, 1)
	covered := readFleet(t, s, api, 0, "")
	quiet := readFleet(t, s, api, 31*time.Second, "")
	neighbor := readFleet(t, s, ops, 31*time.Second, "")
	if !covered.CheckinSummaryValid() || covered.Demand.Running != 1 || covered.Demand.TaskGap ||
		!quiet.CheckinSummaryValid() || !quiet.Demand.TaskGap || quiet.Demand.PublisherGap ||
		!neighbor.CheckinSummaryValid() || neighbor.Demand.Running != 0 || neighbor.Demand.TaskGap {
		t.Fatal("wrong task or workspace demand", covered.Demand, quiet.Demand, neighbor.Demand)
	}
	i := executorInput(t, s, api, j)
	if i.Executor != a.executorFor(d.Scope) || i.Mission != mid {
		t.Fatal("attempt and worker differ")
	}
	if err = s.View(ctx, Principal{d.Scope, "member"}, func(tx *Tx) error { _, err := tx.Fleet(""); return err }); !errors.Is(err, ErrDenied) {
		t.Fatal("member saw process records", err)
	}
	if err = s.View(ctx, api, func(tx *Tx) error { _, err := tx.Fleet("mission_fake"); return err }); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	f = readFleet(t, s, api, 31*time.Second, "")
	if f.Recent != 0 || f.Quiet != 2 || f.ExclusiveSlots != 0 || f.SharedSlots != 0 || f.Assigned != 0 || f.Items[0].Recent || f.Items[1].Recent {
		t.Fatal("credited old report", f)
	}
	f = readFleet(t, s, api, 11*time.Minute, "")
	if len(f.Items) != 0 || f.Quiet != 0 {
		t.Fatal("stale worker", f)
	}
	changed := copyDeployment(d)
	updated := install(t, s, changed, true)
	if err = a.ReportWorker(ctx, d.Scope, 12, 10); !errors.Is(err, ErrConfiguration) {
		t.Fatal("stale check-in", err)
	}
	if f = readFleet(t, updated, api, 0, ""); f.Recent != 0 || len(f.Items) != 0 {
		t.Fatal("credited stale generation", f)
	}
	if err = updated.ReportWorker(ctx, d.Scope, 8, 2); err != nil {
		t.Fatal(err)
	}
	if f = readFleet(t, updated, api, 0, ""); f.Assigned != 2 || f.Recent != 1 || f.ExclusiveSlots != 8 {
		t.Fatal("new version", f)
	}
}

func TestFleetPages(t *testing.T) {
	s, d := database(t), deployment()
	db := install(t, s, d, false)
	p := Principal{d.Scope, "security"}
	// Seventy processes could declare 35,000 slots. These samples grant
	// no slots and create no assignments.
	const n = 70
	for i := range n {
		process := *db
		process.instance = fmt.Sprintf("fixture%d", i)
		if err := process.ReportWorker(t.Context(), p.Scope, 500, i); err != nil {
			t.Fatal(err)
		}
	}
	var after string
	seen := map[string]bool{}
	for {
		f := readFleet(t, s, p, 0, after)
		if len(f.Items) > ExecutorPageSize || f.ExclusiveSlots != 35000 || f.Recent != n || f.Assigned != n*(n-1)/2 {
			t.Fatal("changed totals", f)
		}
		for _, w := range f.Items {
			if seen[w.Executor] || w.Executor <= after {
				t.Fatal("bad cursor", w)
			}
			seen[w.Executor] = true
		}
		if f.Next == "" {
			break
		}
		after = f.Next
	}
	if len(seen) != n {
		t.Fatal("lost worker", len(seen))
	}
}

func TestCheckinDemandCounts(t *testing.T) {
	s, d := database(t), deployment()
	db := install(t, s, d, false)
	p := Principal{d.Scope, "admin"}
	id := makeMission(t, db, p, 2500, false)
	if err := db.system(t.Context(), p.Scope, func(tx *Tx) error {
		var m Mission
		if !tx.get("missions", id, &m) {
			return ErrMissing
		}
		// Leave one paused mission outside both counts.
		m.State = "paused"
		tx.putMission(&m)
		for i := 0; i < CheckinCountLimit+11; i++ {
			m.ID = ID("mission")
			m.State = "running"
			if i < 4 {
				m.State = "publishing"
			}
			tx.putMission(&m)
		}
		return tx.failure
	}); err != nil {
		t.Fatal(err)
	}
	f := readFleet(t, s, p, 0, "")
	if !f.CheckinSummaryValid() || f.Demand.Running != CheckinCountLimit || f.Demand.Publishing != 4 || !f.Demand.TaskGap || !f.Demand.PublisherGap {
		t.Fatal(f.Demand)
	}
	if err := db.ReportWorker(t.Context(), p.Scope, 1, 1); err != nil {
		t.Fatal(err)
	}
	f = readFleet(t, s, p, 0, "")
	// A busy combined worker is still reporting. This says nothing about
	// slot availability.
	if !f.CheckinSummaryValid() || f.Demand.TaskGap || f.Demand.PublisherGap {
		t.Fatal(f.Demand)
	}
	f.SeparatePublisher = true
	f.Demand.PublisherGap = true
	if !f.CheckinSummaryValid() {
		t.Fatal("missing publisher was masked by a task pool")
	}
	f.PublisherSlots, f.ExclusiveSlots = 2, 0
	f.Demand.PublisherGap = false
	f.Demand.TaskGap = true
	if !f.CheckinSummaryValid() {
		t.Fatal("missing task pool was masked by a publisher")
	}
}
