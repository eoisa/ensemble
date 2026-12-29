package execution

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"testing"

	"github.com/dop251/goja"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/fixture"
)

// Only test code can install this workload. The two programs come from the
// exact embedded example and its sealed patch, never an uploaded snapshot.
type matrix struct {
	programs [2]*goja.Program
	source   string
}

const (
	profiles     = 35
	combinations = 40
	variations   = 25
	perProfile   = combinations * variations
	journeys     = profiles * perProfile
	teams        = 1 + profiles + profiles*combinations
)

func newMatrix(t *testing.T) matrix {
	t.Helper()
	snap := fixture.Source()
	fixed, _, err := snap.Apply(fixture.Patch())
	if err != nil {
		t.Fatal(err)
	}
	var m matrix
	m.source = snap.Hash()
	for i, program := range []string{snap.Files[fixture.File], fixed.Files[fixture.File]} {
		m.programs[i], err = goja.Compile(fixture.File, program, false)
		if err != nil {
			t.Fatal(err)
		}
	}
	return m
}

// Cross five invitation states, address equality, membership, sign-in,
// 35 invited accounts and 25 different membership lists. Exercise both
// product versions in fresh runtimes even when both should deny access.
func (m matrix) compare(n int) (string, error) {
	if n < 0 || n >= journeys {
		return "", core.ErrInvalid
	}
	profile, combination, variation := n/perProfile, n%perProfile/variations, n%variations
	email := fmt.Sprintf("person-%02d@example.test", profile)
	home := fmt.Sprintf("home-%02d", profile)
	target := fmt.Sprintf("team-%02d", profile)
	members := []string{home}
	for i := range variation {
		members = append(members, fmt.Sprintf("guest-%02d-%02d", profile, i))
	}
	if combination&2 == 0 {
		members = slices.Insert(members, (7*profile+variation)%(len(members)+1), target)
	}
	recipient := email
	if combination&4 != 0 {
		recipient = "another-" + email
	}
	state := []string{"valid", "revoked", "expired", "reused", "pending"}[combination/8]
	user := map[string]any{"email": email, "defaultWorkspace": home, "memberships": members}
	invite := map[string]any{"email": recipient, "workspace": target, "state": state}
	var destinations [2]string
	for i, program := range m.programs {
		vm := goja.New()
		if _, err := vm.RunProgram(program); err != nil {
			return "", err
		}
		enter, ok := goja.AssertFunction(vm.Get("enterWorkspace"))
		if !ok {
			return "", core.ErrInvalid
		}
		dst, err := enter(goja.Undefined(), vm.ToValue(user), vm.ToValue(invite), vm.ToValue(combination%2 == 1))
		if err != nil {
			return "", err
		}
		destinations[i] = dst.String()
	}
	return fmt.Sprintf("Journey %05d · %s → %s", n, destinations[0], destinations[1]), nil
}

// Independent oracle for the cross product. Only the first two cells per
// account have a valid address, state and membership. Of those only the
// second returns from sign-in. This never evaluates the JavaScript.
func expectation(n int) string {
	group, loc := n/perProfile, n%perProfile
	previous, correct := "denied", "denied"
	if loc < 2*variations {
		correct = fmt.Sprintf("team-%02d", group)
		previous = correct
		if loc >= variations {
			previous = fmt.Sprintf("home-%02d", group)
		}
	}
	return fmt.Sprintf("Journey %05d · %s → %s", n, previous, correct)
}

func caseGoal(first, count int) string {
	return fmt.Sprintf("Compare %05d through %05d", first, first+count-1)
}

func (m matrix) perform(ctx context.Context, j core.Job) core.Outcome {
	fail := func() core.Outcome {
		return step("block", "A journey or partition did not match the sealed baseline and expected result.")
	}
	x := j.Task
	if ctx.Err() != nil || j.Snapshot.Hash() != m.source || x.Depth < 1 || x.Depth > 4 {
		return fail()
	}
	span := [...]int{0, journeys, perProfile, variations, 1}[x.Depth]
	first, last := 0, journeys-1
	if x.Depth != 1 {
		if _, err := fmt.Sscanf(x.Goal, "Compare %d through %d", &first, &last); err != nil || first < 0 || first >= journeys || first%span != 0 || x.Goal != caseGoal(first, span) {
			return fail()
		}
	}
	if x.Depth == 4 {
		if x.Role != "analyst" {
			return fail()
		}
		report, err := m.compare(first)
		if err != nil {
			return fail()
		}
		return step("report", report)
	}
	if x.Depth == 1 && x.Role != "lead" || x.Depth > 1 && x.Role != "coordinator" {
		return fail()
	}
	size := [...]int{0, perProfile, variations, 1}[x.Depth]
	role := "coordinator"
	if size == 1 {
		role = "analyst"
	}
	if len(j.Children) == 0 {
		var team []core.Assignment
		for i := first; i <= last; i += size {
			team = append(team, core.Assignment{Name: fmt.Sprintf("Journeys %05d–%05d", i, i+size-1), Role: role, Goal: caseGoal(i, size)})
		}
		return fork("Check each assigned journey against both sealed versions. Compare exact results with the access and routing rules.", team...)
	}
	children := map[string]core.Task{}
	for _, child := range j.Children {
		if child.State != "accepted" || child.Parent != x.ID || child.Role != role || child.Output == "" || children[child.Goal].ID != "" {
			return fail()
		}
		children[child.Goal] = child
	}
	if len(children) != span/size {
		return fail()
	}
	// A parent consumes child outputs exactly once in logical range order.
	// Reject missing, overlapping, tampered or misdirected reports.
	h := sha256.New()
	for i := first; i <= last; i += size {
		child, ok := children[caseGoal(i, size)]
		if !ok || child.Output != partition(i, size) {
			return fail()
		}
		fmt.Fprintln(h, child.Output)
	}
	result := fmt.Sprintf("%05d–%05d · %x", first, last, h.Sum(nil))
	if x.Depth == 1 {
		return step("deliver", result)
	}
	return step("report", result)
}

func partition(first, span int) string {
	if span == 1 {
		return expectation(first)
	}
	width := 1
	if span == journeys {
		width = perProfile
	} else if span == perProfile {
		width = variations
	}
	h := sha256.New()
	for i := first; i < first+span; i += width {
		fmt.Fprintln(h, partition(i, width))
	}
	return fmt.Sprintf("%05d–%05d · %x", first, first+span-1, h.Sum(nil))
}

func TestJourneyPartitions(t *testing.T) {
	m := newMatrix(t)
	for _, profile := range []int{0, profiles - 1} {
		for combo := range combinations {
			for _, variation := range []int{0, 11, 24} {
				n := profile*perProfile + combo*variations + variation
				actual, err := m.compare(n)
				if err != nil || actual != expectation(n) {
					t.Fatal(n, actual, err)
				}
			}
		}
	}
	j := core.Job{Task: core.Task{ID: "lead", Role: "lead", Depth: 1}, Snapshot: fixture.Source()}
	for depth, width := range []int{perProfile, variations, 1} {
		plan := m.perform(t.Context(), j).Action
		if plan.Kind != "fork" || len(plan.Team) != []int{profiles, combinations, variations}[depth] {
			t.Fatal(plan)
		}
		for i, c := range plan.Team {
			j.Children = append(j.Children, core.Task{ID: fmt.Sprint("id", i), Parent: j.Task.ID, Goal: c.Goal, Role: c.Role, State: "accepted", Output: partition(i*width, width)})
		}
		slices.Reverse(j.Children)
		if got := m.perform(t.Context(), j).Action; got.Text != partition(0, width*len(j.Children)) {
			t.Fatal(got)
		}
		j.Children[0].Output = "incorrect"
		if got := m.perform(t.Context(), j).Action; got.Kind != "block" {
			t.Fatal("incorrect verdict accepted")
		}
		j.Children[0] = j.Children[1]
		if got := m.perform(t.Context(), j).Action; got.Kind != "block" {
			t.Fatal("duplicate accepted")
		}
		j.Task = core.Task{ID: "team", Role: "coordinator", Depth: depth + 2, Goal: plan.Team[0].Goal}
		j.Children = nil
	}
}
