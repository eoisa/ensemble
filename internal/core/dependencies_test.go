package core

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/fixture"
)

// Cross-check cycle rejection against transitive closure on every loop-free
// directed four-node graph. The oracle does not call the runtime traversal.
func TestFourAssignmentGraphs(t *testing.T) {
	valid := 0
	for mask := range 1 << 12 {
		team := []Task{{Name: "A", ID: "one"}, {Name: "B", ID: "two"}, {Name: "C", ID: "three"}, {Name: "D", ID: "four"}}
		edges := map[string][]string{}
		var reachable [4][4]bool
		bit := 1
		for i, x := range team {
			for k, y := range team {
				if i == k {
					continue
				}
				if bit&mask != 0 {
					reachable[i][k] = true
					edges[x.Name] = append(edges[x.Name], y.Name)
				}
				bit <<= 1
			}
		}
		for k := range team {
			for i := range team {
				for j := range team {
					reachable[i][j] = reachable[i][j] || (reachable[i][k] && reachable[k][j])
				}
			}
		}
		cycle := false
		for i := range team {
			cycle = cycle || reachable[i][i]
		}
		err := linkTeam(team, edges)
		if (err == nil) == cycle {
			t.Fatal(mask, edges, err)
		}
		if !cycle {
			valid++
		}
		for _, x := range team {
			if cycle && (len(x.Needs) > 0 || len(x.Enables) > 0) {
				t.Fatal("partially linked rejected team")
			}
			if !cycle && len(x.Needs) != len(edges[x.Name]) {
				t.Fatal("lost edge")
			}
		}
	}
	if valid != 543 {
		t.Fatal("unanticipated count", valid)
	}
}

func TestRejectInvalidOrderBeforeSpawning(t *testing.T) {
	s := database(t)
	for i, edges := range []map[string][]string{{"a": {"absent"}}, {"absent": {"b"}}, {"a": {"a"}}, {"a": {"b", "b"}}, {"a": {"b"}, "b": {"c"}, "c": {"a"}}, {"a": {}}} {
		p := seed(t, s)
		id := makeMission(t, s, p, 100, false)
		complete(t, s, take(t, s, p, 1), Action{Kind: "fork", Team: []Assignment{{"a", "analyst", "Inspect"}, {"b", "analyst", "Compare"}, {"c", "coordinator", "Assemble"}}, After: edges}, 1)
		d := inspect(t, s, p, id)
		if d.Counts.Total != 1 || d.Mission.Spent != 1 || d.Counts.Ready != 1 {
			t.Fatal("partial order accepted", i, d.Counts)
		}
	}
}

func TestOrderedTeams(t *testing.T) {
	s := database(t)
	for _, batch := range []bool{false, true} {
		t.Run(fmt.Sprintf("batch=%t", batch), func(t *testing.T) {
			p := seed(t, s)
			var id string
			mustWrite(t, s, p, func(tx *Tx) error {
				r, err := tx.Create(NewMission{Mode: Connected, Deliverable: "report", Goal: "Check access across the entire journey."})
				id = r.ID
				return err
			})
			root := take(t, s, p, 0)
			complete(t, s, root, Action{Kind: "fork", Team: []Assignment{
				{"Join", "coordinator", "Compare both teams"},
				{"Independent check", "reviewer", "Review the original data independently"},
				{"Inspect", "analyst", "Check addresses"},
				{"Deliver", "analyst", "Summarize accepted findings"},
			}, After: map[string][]string{"Join": {"Independent check", "Inspect"}, "Deliver": {"Join", "Inspect"}}}, 0)
			initial := inspect(t, s, p, id)
			if initial.Counts != (Counts{Total: 5, Ready: 2}) {
				t.Fatal(initial.Counts)
			}
			jobs, err := s.ClaimBatch(t.Context(), p.Scope, quote(1), 32)
			if err != nil || len(jobs) != 2 {
				t.Fatal(err, len(jobs))
			}
			out := []Outcome{{Action: Action{Kind: "report", Text: "first"}, Charge: 1}, {Action: Action{Kind: "report", Text: "second"}, Charge: 1}}
			if batch {
				if err := s.CompleteReports(t.Context(), jobs, out); err != nil {
					t.Fatal(err)
				}
				if err := s.CompleteReports(t.Context(), jobs, out); !errors.Is(err, ErrStale) {
					t.Fatal("replayed reports")
				}
			} else {
				complete(t, s, jobs[0], out[0].Action, 1)
				if admission(t, s, p, 0) {
					t.Fatal("joined early")
				}
				complete(t, s, jobs[1], out[1].Action, 1)
			}
			join := take(t, s, p, 1)
			if join.Task.Name != "Join" || len(join.Task.Needs) != 2 || join.Task.Needs[0].Name != "Independent check" || join.Task.Needs[1].Name != "Inspect" {
				t.Fatal(join.Task)
			}
			if admission(t, s, p, 0) {
				t.Fatal("ran past join")
			}
			forged := join
			forged.Task.Needs = slices.Clone(join.Task.Needs)
			forged.Task.Needs[0].Evidence = "other"
			if err = s.Renew(t.Context(), forged); !errors.Is(err, ErrStale) {
				t.Fatal("changed predecessor accepted", err)
			}
			if err = s.View(t.Context(), p, func(tx *Tx) error {
				e, err := tx.Inputs(join.Task.Attempt)
				if err != nil || !slices.Equal(e.Prerequisites, join.Task.Needs) {
					return errors.New("incomplete input record")
				}
				page, err := tx.Tasks(join.Mission, "", "pending")
				if err != nil || len(page.Items) != 1 || page.Items[0].Name != "Deliver" {
					return errors.New("incorrect pending work")
				}
				for _, edge := range join.Task.Needs {
					item, err := tx.ArtifactFor(join.Mission, edge.Evidence)
					if err != nil || item.Task != edge.ID || item.Title != edge.Name {
						return errors.New("missing named evidence")
					}
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			complete(t, s, join, Action{Kind: "prerequisites"}, 1)
			listed := take(t, s, p, 0)
			if len(listed.Task.Reads) != 1 || !strings.Contains(listed.Task.Reads[0].Body, join.Task.Needs[1].Evidence) {
				t.Fatal("evidence was inaccessible")
			}
			complete(t, s, listed, Action{Kind: "fork", Team: []Assignment{{"Inspect", "analyst", "Analyze a different property"}}}, 0)
			child := take(t, s, p, 0)
			if child.Task.Parent != join.Task.ID || len(child.Task.Needs) != 0 || len(child.Task.Enables) != 0 {
				t.Fatal("edges crossed team or grant")
			}
			complete(t, s, child, Action{Kind: "report", Text: "nested result"}, 0)
			back := take(t, s, p, 0)
			if back.Task.ID != join.Task.ID {
				t.Fatal("incorrect parent")
			}
			complete(t, s, back, Action{Kind: "report", Text: "joined"}, 0)
			last := take(t, s, p, 0)
			if last.Task.Name != "Deliver" || last.Task.Parent != root.Task.ID || len(last.Task.Needs) != 2 || last.Task.Needs[0].Evidence == "" {
				t.Fatal("lost final evidence")
			}
			complete(t, s, last, Action{Kind: "report", Text: "complete"}, 0)
			lead := take(t, s, p, 0)
			if lead.Task.ID != root.Task.ID || len(lead.Children) != 4 {
				t.Fatal("wrong hierarchy")
			}
			complete(t, s, lead, Action{Kind: "deliver", Text: "Verified results"}, 0)
			d := inspect(t, s, p, id)
			unlocked := 0
			for _, e := range d.Events {
				if e.Kind == "task.unlocked" {
					unlocked++
				}
			}
			if d.Mission.State != "delivered" || d.Counts.Accepted != 6 || unlocked != 2 {
				t.Fatal(d.Mission.State, d.Counts, unlocked)
			}
		})
	}
}

func TestOrderRequiresProtectedVerdict(t *testing.T) {
	s := database(t)
	for _, passed := range []bool{true, false} {
		p := seed(t, s)
		id := makeMission(t, s, p, 100, false)
		root := take(t, s, p, 0)
		complete(t, s, root, Action{Kind: "fork", Team: []Assignment{{"Change", "builder", "Fix invitations"}, {"Read check", "analyst", "Assess the protected result"}}, After: map[string][]string{"Read check": {"Change"}}}, 0)
		builder := take(t, s, p, 0)
		complete(t, s, builder, Action{Kind: "patch", Edits: fixture.Patch(), Text: "Candidate"}, 0)
		verifier := take(t, s, p, 0)
		if verifier.Task.Role != "verifier" || admission(t, s, p, 0) {
			t.Fatal("patch acted as protected verdict")
		}
		if err := s.Complete(t.Context(), verifier, Outcome{Action: Action{Kind: "verdict", Text: "Measured result"}, Verified: passed}); err != nil {
			t.Fatal(err)
		}
		next := take(t, s, p, 0)
		if len(next.Task.Needs) != 1 || next.Task.Role != "analyst" {
			t.Fatal("missing blocked successor")
		}
		edge := next.Task.Needs[0]
		if edge.Evidence != verifier.Artifacts[0].ID || edge.Check == "" {
			t.Fatal("wrong evidence", edge)
		}
		if err := s.View(t.Context(), p, func(tx *Tx) error {
			proof, err := tx.ArtifactFor(next.Mission, edge.Check)
			if err != nil || proof.Verifies != edge.Evidence || proof.Passed != passed {
				return errors.New("lost verdict")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		complete(t, s, next, Action{Kind: "report", Text: "Reviewed verdict"}, 0)
		complete(t, s, take(t, s, p, 0), Action{Kind: "deliver", Artifact: edge.Evidence, Text: "Selected"}, 0)
		if published := len(inspect(t, s, p, id).Effects) == 4; published != passed {
			t.Fatal("dependency was confused with publication authority")
		}
	}
}

func TestOrderCannotSurviveRevision(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, 100, false)
	complete(t, s, take(t, s, p, 0), Action{Kind: "fork", Team: []Assignment{{"A", "analyst", "one"}, {"B", "analyst", "two"}}, After: map[string][]string{"B": {"A"}}}, 0)
	j := take(t, s, p, 1)
	runCommand(t, s, p, id, Control{Action: "steer", Text: "Reassess the problem."})
	if err := s.Complete(t.Context(), j, Outcome{Action: Action{Kind: "report", Text: "old answer"}, Charge: 1}); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	next := take(t, s, p, 0)
	if next.Task.Role != "lead" || next.Task.Revision != 2 || admission(t, s, p, 0) {
		t.Fatal("revived superseded order")
	}
}
