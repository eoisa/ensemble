package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestWatchBoundary(t *testing.T) {
	s := database(t)
	p, q := seed(t, s), seed(t, s)
	id := makeMission(t, s, p, Micro, false)
	other := makeMission(t, s, q, Micro, false)
	a := Watch{Mission: id, Revision: 1, Generation: 1}
	b, c, d, e := a, a, a, a
	b.Revision++
	c.Generation++
	d.Publishing = true
	e.Mission = other
	all := []Watch{a, b, c, d, e}
	assert := func(want ...Watch) {
		t.Helper()
		got, err := s.Revoked(t.Context(), p.Scope, all)
		if err != nil || len(got) != len(want) {
			t.Fatal(got, err, want)
		}
		for _, w := range want {
			if !slices.Contains(got, w) {
				t.Fatal(got, want)
			}
		}
	}
	assert(b, c, d, e)
	for _, keys := range [][]Watch{nil, {{}}, make([]Watch, 513)} {
		if _, err := s.Revoked(t.Context(), p.Scope, keys); !errors.Is(err, ErrInvalid) {
			t.Fatal("expected invalid watch", err)
		}
	}
	runCommand(t, s, p, id, Control{Action: "pause"})
	assert(all...)
	m := inspect(t, s, p, id).Mission
	runCommand(t, s, p, id, Control{Action: "resume", Revision: m.Revision, Generation: m.Generation})
	m = inspect(t, s, p, id).Mission
	fresh := Watch{Mission: id, Revision: m.Revision, Generation: m.Generation}
	all = append(all, fresh)
	assert(a, b, c, d, e)
	// Use a controlled publication state. Matching the generation of a
	// write must never keep a model request alive and vice versa.
	mustWrite(t, s, p, func(tx *Tx) error { m.State = "publishing"; tx.putMission(&m); return tx.failure })
	pub := fresh
	pub.Publishing = true
	all = append(all, pub)
	assert(a, b, c, d, e, fresh)
	// Exercise the workspace-level guard independently from the mission
	// state change that a normal emergency freeze performs.
	mustWrite(t, s, p, func(tx *Tx) error { tx.Workspace.Frozen = true; return nil })
	assert(all...)
	mustWrite(t, s, p, func(tx *Tx) error { tx.Workspace.Frozen = false; return nil })
	assert(a, b, c, d, e, fresh)
	mustWrite(t, s, p, func(tx *Tx) error { m.Expires = tx.Now; tx.putMission(&m); return tx.failure })
	assert(all...)
}

func TestInProgressStops(t *testing.T) {
	s := database(t)
	p, q := seed(t, s), seed(t, s)
	newWatch := func(p Principal) Watch {
		return Watch{Mission: makeMission(t, s, p, Micro, false), Revision: 1, Generation: 1}
	}
	one, two, peer := newWatch(p), newWatch(p), newWatch(q)
	sentinel := errors.New("roll back stop")
	test := func(actor Principal, watches []Watch, want ...Watch) error {
		got, err := s.Revoked(t.Context(), actor.Scope, watches)
		if err != nil || !slices.Equal(got, want) {
			return fmt.Errorf("revoked %v, want %v: %v", got, want, err)
		}
		return nil
	}
	both := []Watch{one, two}
	for _, action := range []string{"pause", "stop", "freeze"} {
		t.Run(action, func(t *testing.T) {
			err := s.Write(t.Context(), p, func(tx *Tx) error {
				var err error
				want := both[:1]
				if action == "freeze" {
					_, err = tx.Safety(SafetyChange{Action: action, Reason: "Check precommit cancellation"})
					want = both
				} else {
					_, err = tx.CommandMission(one.Mission, Control{Action: action})
				}
				if err != nil {
					return err
				}
				if err = test(p, both, want...); err != nil {
					return err
				}
				if err = test(q, []Watch{peer}); err != nil {
					return err
				}
				// A second connection still sees the durable state before the
				// transaction. Local interruption cannot approve a mutation.
				if err = s.View(t.Context(), p, func(view *Tx) error {
					m, e := view.Mission(one.Mission)
					if e != nil || m.State != "running" || m.LastRecall != 0 || m.Generation != 1 || view.Workspace.Frozen {
						return errors.New("cancellation published an uncommitted state")
					}
					return nil
				}); err != nil {
					return err
				}
				return sentinel
			})
			if !errors.Is(err, sentinel) {
				t.Fatal(err)
			}
			if err = test(p, both); err != nil {
				t.Fatal(err)
			}
			if m := inspect(t, s, p, one.Mission).Mission; m.State != "running" || m.LastRecall != 0 || m.Generation != 1 {
				t.Fatal("unexpected state after rollback")
			}
		})
	}
}

func TestStopHintQuery(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, Micro, false)
	const n = 512
	ids, states, versions, keys := make([]string, n), make([]string, n), make([]int32, n), make([]int64, n+1)
	keys[0] = p.stopKey("freeze")
	for i := range ids {
		ids[i] = fmt.Sprintf("trial_%d", i)
		if i == n-1 {
			ids[i] = id
		}
		states[i] = "running"
		versions[i] = 1
		keys[i+1] = p.stopKey("mission:" + ids[i])
	}
	type operation struct {
		Name  string `json:"Function Name"`
		Loops int    `json:"Actual Loops"`
		Plans []operation
	}
	check := func(want int) error {
		return s.View(t.Context(), p, func(tx *Tx) error {
			tx.exec("PREPARE stop_watch_probe AS " + checkWatches)
			defer tx.exec("DEALLOCATE stop_watch_probe")
			var probe string
			err := tx.db.QueryRow(tx.ctx, `SELECT format('EXPLAIN (ANALYZE, VERBOSE, FORMAT JSON)
              EXECUTE stop_watch_probe(%L,%L,%L,%L,%L,%L,%L,%L,%L)',
              $1::text[],$2::integer[],$2::integer[],$3::text[],$4::text,$5::text,$6::timestamptz,$7::bigint,$8::bigint[])`,
				ids, versions, states, p.Tenant, p.Space, tx.Now, p.stopKey("gate"), keys).Scan(&probe)
			if err != nil {
				return err
			}
			for _, plan := range []string{"force_custom_plan", "force_generic_plan"} {
				tx.exec("SET LOCAL plan_cache_mode=" + plan)
				var data []byte
				err := tx.db.QueryRow(tx.ctx, probe).Scan(&data)
				if err != nil {
					return err
				}
				var report []struct{ Plan operation }
				if err = json.Unmarshal(data, &report); err != nil {
					return err
				}
				count, loops := 0, 0
				var walk func(operation)
				walk = func(node operation) {
					if strings.HasSuffix(node.Name, "pg_lock_status") {
						count++
						loops += node.Loops
					}
					for _, child := range node.Plans {
						walk(child)
					}
				}
				walk(report[0].Plan)
				if count != 1 || loops != want {
					return fmt.Errorf("%s unexpected lock scans: %d nodes, %d executions, expected %d", plan, count, loops, want)
				}
				t.Logf("%s · %d watches · %d lock table scans", plan, n, loops)
			}
			return tx.failure
		})
	}
	if err := check(0); err != nil {
		t.Fatal(err)
	}
	sam := Principal{Scope: p.Scope, User: "sam"}
	if err := s.Write(t.Context(), sam, func(tx *Tx) error {
		if _, err := tx.CommandMission(id, Control{Action: "stop"}); !errors.Is(err, ErrDenied) {
			return errors.New("stop by peer was not rejected")
		}
		return check(0)
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Write(t.Context(), p, func(tx *Tx) error {
		if _, err := tx.CommandMission(id, Control{Action: "pause"}); err != nil {
			return err
		}
		return check(1)
	}); err != nil {
		t.Fatal(err)
	}
	if err := check(0); err != nil {
		t.Fatal(err)
	}
}

func TestStopOvertakesStalledWatcher(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, Micro, false)
	// Model an unresponsive reader which still holds its shared guard.
	// An optional hint must never become a prerequisite for closing admission.
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	err := s.View(ctx, p, func(read *Tx) error {
		read.exec("SELECT pg_advisory_xact_lock_shared($1::bigint)", p.stopKey("gate"))
		if read.failure != nil {
			return read.failure
		}
		return s.Write(ctx, p, func(writer *Tx) error {
			_, err := writer.CommandMission(id, Control{Action: "pause"})
			return err
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if r := stopRecord(t, s, p, id, 0, ""); r.State != "paused" || r.Generation != 2 || r.Actor != p.User {
		t.Fatal("missing durable stop", r)
	}
}

func TestNoLockIntrospection(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, Micro, false)
	s.stopHints = false
	one := []Watch{{Mission: id, Revision: 1, Generation: 1}}
	err := s.Write(t.Context(), p, func(tx *Tx) error {
		if _, err := tx.CommandMission(id, Control{Action: "pause"}); err != nil {
			return err
		}
		if stopped, err := s.Revoked(t.Context(), p.Scope, one); err != nil || len(stopped) != 0 {
			return errors.New("stop visible before commit")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if stopped, err := s.Revoked(t.Context(), p.Scope, one); err != nil || !slices.Equal(stopped, one) {
		t.Fatal("durable stop missing", stopped, err)
	}
}

func TestBoundWorkerStopSignal(t *testing.T) {
	// Serve and worker both use bound stores. An unbound store is used
	// during setup only. Check both kinds of database privilege after Bind.
	for _, hints := range []bool{true, false} {
		t.Run(fmt.Sprintf("lock_visibility_%t", hints), func(t *testing.T) {
			s := database(t)
			if hints && !s.stopHints {
				t.Skip("requires lock metadata")
			}
			d := deployment()
			api := install(t, s, d, false)
			s.stopHints = hints
			worker, err := s.Bind(t.Context(), []Deployment{d})
			if err != nil {
				t.Fatal(err)
			}
			p := Principal{d.Scope, "member"}
			id := makeMission(t, api, p, 3000, false)
			watch := []Watch{{Mission: id, Revision: 1, Generation: 1}}
			probe := func(want bool) error {
				got, err := worker.Revoked(t.Context(), d.Scope, watch)
				if err != nil {
					return err
				}
				if (want && !slices.Equal(got, watch)) || (!want && len(got) != 0) {
					return fmt.Errorf("bound worker observed %v, want revoked=%t", got, want)
				}
				return nil
			}
			if err = probe(false); err != nil {
				t.Fatal(err)
			}
			err = api.Write(t.Context(), p, func(tx *Tx) error {
				if _, e := tx.CommandMission(id, Control{Action: "pause"}); e != nil {
					return e
				}
				// On a separate connection, the stop is still uncommitted.
				return probe(hints)
			})
			if err != nil {
				t.Fatal(err)
			}
			if err = probe(true); err != nil {
				t.Fatal(err)
			}
		})
	}
}
