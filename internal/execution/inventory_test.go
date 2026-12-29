package execution

import (
	"fmt"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
)

func TestInventoryChecksCoverage(t *testing.T) {
	for _, n := range []int{1, 2, 25, 26, 70, 500} {
		src := project.Snapshot{Name: "Example", Files: map[string]string{}}
		for i := range n {
			src.Files[fmt.Sprintf("a%03d%s.ts", i, strings.Repeat("x", 178))] = "abc\nworld"
		}
		if err := src.Validate(); err != nil {
			t.Fatal(err)
		}
		workers := 0
		var walk func(core.Task) string
		walk = func(x core.Task) string {
			job := core.Job{Task: x, Snapshot: src}
			action := inventory(job).Action
			if x.Role == "analyst" {
				workers++
				if action.Kind != "report" || !strings.Contains(action.Text, "9 bytes · 2 lines") {
					t.Fatal(action)
				}
				return action.Text
			}
			if action.Kind != "fork" || len(action.Team) > 40 || len(action.Team) == 0 {
				t.Fatal("bad fanout", action)
			}
			for _, a := range action.Team {
				c := core.Task{Name: a.Name, Goal: a.Goal, Role: a.Role, State: "accepted"}
				if len(c.Name) > 96 {
					t.Fatal(c.Name)
				}
				c.Output = walk(c)
				job.Children = append(job.Children, c)
			}
			result := inventory(job).Action
			if len(result.Text) > 8000 || x.Role == "lead" && result.Kind != "deliver" || x.Role == "coordinator" && result.Kind != "report" {
				t.Fatal(result)
			}
			job.Children[0].Output = "incorrect digest"
			if inventory(job).Action.Kind != "block" {
				t.Fatal("false report accepted")
			}
			if len(job.Children) > 1 {
				job.Children[0] = job.Children[1]
				if inventory(job).Action.Kind != "block" {
					t.Fatal("duplicate coverage accepted")
				}
			}
			return result.Text
		}
		out := walk(core.Task{Role: "lead"})
		if workers != n || !strings.Contains(out, src.Hash()) || !strings.Contains(out, fmt.Sprintf("%d bytes · %d lines", n*9, n*2)) {
			t.Fatalf("incomplete coverage %d/%d", workers, n)
		}
	}
	for body, want := range map[string]int{"": 0, "\n": 1, "a\nb": 2, "a\n\n": 2, "a\r\nb\r\n": 2} {
		if lines(body) != want {
			t.Errorf("%q lines", body)
		}
	}
}
