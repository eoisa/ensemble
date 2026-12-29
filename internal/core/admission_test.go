package core

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
)

func forkMany(t *testing.T, s *Store, p Principal, budget int64, roles ...string) string {
	t.Helper()
	id := makeMission(t, s, p, budget, false)
	lead := take(t, s, p, 0)
	var team []Assignment
	for i, r := range roles {
		team = append(team, Assignment{Role: r, Name: fmt.Sprintf("worker-%d", i), Goal: "Inspect supplied inputs"})
	}
	complete(t, s, lead, Action{Kind: "fork", Team: team}, 0)
	return id
}

func TestBatchLimitsRace(t *testing.T) {
	for _, test := range []struct {
		name                   string
		budget                 int64
		req, tok, active, want int
	}{
		{"five charges", 55, 100, 10000, 100, 5},
		{"request count", 600, 7, 10000, 100, 7},
		{"token limit", 600, 100, 425, 100, 4},
		{"account slots", 600, 100, 10000, 6, 6},
		{"owner slots", 600, 100, 10000, 100, 16},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := database(t)
			p := seed(t, s)
			roles := make([]string, 40)
			for i := range roles {
				roles[i] = "analyst"
			}
			id := forkMany(t, s, p, test.budget, roles...)
			price := func(Scope, Mission, Task) (Quote, error) {
				return Quote{Provider: "mock/check", Account: "alias", MaxCost: 10, Tokens: 100, RequestsPerMinute: test.req, TokensPerMinute: test.tok, Concurrent: test.active}, nil
			}
			var wg sync.WaitGroup
			out := make(chan []Job, 6)
			for range 6 {
				wg.Go(func() {
					jobs, err := s.ClaimBatch(t.Context(), p.Scope, price, MaxBatch)
					if err != nil && !errors.Is(err, ErrIdle) {
						t.Error(err)
					}
					out <- jobs
				})
			}
			wg.Wait()
			close(out)
			seen := map[string]bool{}
			var issued []Job
			for group := range out {
				for _, j := range group {
					if seen[j.Task.ID] || j.Task.Attempt == "" {
						t.Fatal("duplicate or empty attempt", j.Task.ID)
					}
					seen[j.Task.ID] = true
					issued = append(issued, j)
				}
			}
			if len(issued) != test.want {
				t.Fatalf("got %d, want %d", len(issued), test.want)
			}
			d := inspect(t, s, p, id)
			if d.Mission.Held != int64(10*test.want) || len(d.Expenses) != 1+test.want {
				t.Fatal("holds", d.Mission.Held, len(d.Expenses))
			}
			mustWrite(t, s, p, func(tx *Tx) error {
				for _, j := range issued {
					e, err := tx.Inputs(j.Task.Attempt)
					if err != nil || e.InputDigest != j.digest() || !tx.inputMatch(j, j.digest()) {
						t.Fatal("missing or wrong manifest", err)
					}
					if !slices.ContainsFunc(d.Events, func(e Event) bool {
						return e.Kind == "task.started" && e.Actor == j.Task.Attempt && e.Subject == j.Task.ID
					}) {
						t.Fatal("missing start event")
					}
				}
				if tx.Workspace.Held != d.Mission.Held || tx.usage("alias").Active != int64(len(issued)) {
					t.Fatal("incorrect reservation total")
				}
				_, err := tx.CommandMission(id, Control{Action: "pause"})
				return err
			})
			for _, j := range issued {
				if err := s.Renew(t.Context(), j); !errors.Is(err, ErrStale) {
					t.Fatal("stale worker", err)
				}
				if err := s.Complete(t.Context(), j, Outcome{Charge: 6, Action: Action{Kind: "report", Text: "late"}}); !errors.Is(err, ErrStale) {
					t.Fatal("late result", err)
				}
			}
			d = inspect(t, s, p, id)
			if d.Mission.Held != 0 || d.Mission.Spent != int64(6*len(issued)) || d.Mission.State != "paused" || len(d.Artifacts) != 0 {
				t.Fatal("bad stale settlement", d.Mission)
			}
		})
	}
}

func TestBatchIncompleteRouteAndContextSeparation(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := forkMany(t, s, p, 100, "analyst", "researcher", "builder")
	order := 0
	price := func(Scope, Mission, Task) (Quote, error) {
		order++
		if order == 3 {
			return Quote{}, ErrDenied
		}
		return Quote{Provider: "demo", MaxCost: 10}, nil
	}
	if jobs, err := s.ClaimBatch(t.Context(), p.Scope, price, 5); !errors.Is(err, ErrIdle) || len(jobs) > 0 {
		t.Fatal("partially issued", err)
	}
	d := inspect(t, s, p, id)
	if d.Mission.State != "blocked" || d.Mission.Held != 0 || len(d.Expenses) != 1 {
		t.Fatal("orphaned reservation", d.Mission)
	}
	for _, x := range d.Tasks {
		if x.State == "running" {
			t.Fatal("orphaned task")
		}
	}
	runCommand(t, s, p, id, Control{Action: "resume"})
	jobs, err := s.ClaimBatch(t.Context(), p.Scope, quote(1), 5)
	if err != nil || len(jobs) != 3 {
		t.Fatal(err)
	}
	jobs[0].Snapshot.Files["injected"] = "not supplied"
	if err := s.Renew(t.Context(), jobs[0]); !errors.Is(err, ErrStale) {
		t.Fatal("tampered snapshot", err)
	}
	if err := s.Renew(t.Context(), jobs[1]); err != nil {
		t.Fatal("sibling input mutated", err)
	}
	if _, err := s.ClaimBatch(t.Context(), p.Scope, price, MaxBatch+1); !errors.Is(err, ErrInvalid) {
		t.Fatal("unbounded batch allowed", err)
	}
}

func TestAtomicTeam(t *testing.T) {
	s := database(t)
	for _, last := range []string{"valid", "repeated", "unapproved", "empty"} {
		t.Run(last, func(t *testing.T) {
			p := seed(t, s)
			id := makeMission(t, s, p, 100, false)
			root := take(t, s, p, 1)
			var team []Assignment
			for i := range 40 {
				team = append(team, Assignment{Role: "analyst", Name: fmt.Sprintf("Analyst %d", i), Goal: "Inspect supplied inputs"})
			}
			switch last {
			case "repeated":
				team[39].Name = team[0].Name
			case "unapproved":
				team[39].Role = "verifier"
			case "empty":
				team[39].Goal = ""
			}
			complete(t, s, root, Action{Kind: "fork", Team: team}, 1)
			d := inspect(t, s, p, id)
			events := slices.DeleteFunc(d.Events, func(e Event) bool { return e.Kind != "task.created" })
			if d.Mission.Spent != 1 || d.Mission.Held != 0 || len(events) == 0 || events[0].Actor != p.User {
				t.Fatal("missing parent receipt")
			}
			if last != "valid" {
				if d.Counts.Total != 1 || len(events) != 1 || len(d.Tasks) != 1 {
					t.Fatal("children survived rejected team", d.Counts)
				}
				return
			}
			if d.Counts.Total != 41 || d.Counts.Ready != 40 || len(events) != 41 {
				t.Fatal("incomplete team", d.Counts)
			}
			for i, e := range events[1:] {
				index := slices.IndexFunc(d.Tasks, func(x Task) bool { return x.ID == e.Subject })
				if index < 0 || d.Tasks[index].Parent != root.Task.ID || d.Tasks[index].Name != team[i].Name || e.Actor != root.Task.ID || e.Detail != team[i].Name || i > 0 && e.Seq != events[i].Seq+1 {
					t.Fatal("invalid audit order", i, e)
				}
			}
		})
	}
}
