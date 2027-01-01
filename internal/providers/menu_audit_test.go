package providers

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eoisa/ensemble/internal/project"
)

// TestFrozenMenus is an offline measurement of one menu in one controlled
// state. No protected inputs, expected values, previous patches or model
// outputs are available to this generator.
func TestFrozenMenus(t *testing.T) {
	root := os.Getenv("ENSEMBLE_MENU_TRIAL")
	if root == "" {
		t.Skip("use make menu-audit")
	}
	type prompt struct {
		Path     string
		Code     string
		Brief    string
		Function string
		Pair     bool
	}
	var samples []prompt
	raw, err := os.ReadFile(filepath.Join(root, "public.json"))
	if err != nil || len(raw) > 200<<10 || json.Unmarshal(raw, &samples) != nil || len(samples) != 32 {
		t.Fatal("missing menu inputs")
	}
	type change struct {
		Options []int  `json:"options"`
		Patch   string `json:"patch"`
	}
	var out [][]change
	for _, v := range samples {
		j := deviceJob()
		j.Snapshot.ID, j.Mission.Snapshot = "trial", "trial"
		j.Mission.Editable = []string{v.Path}
		j.Mission.Checks = &project.CheckInfo{Count: 1, Digest: "opaque", Path: v.Path, Function: v.Function, PairStatements: v.Pair}
		j.Task.Parent = "lead"
		j.Snapshot.Files = map[string]string{v.Path: v.Code}
		j.Snapshot.Brief = v.Brief
		supplyRead(&j, v.Path, v.Code)
		j.Task.Failures = 2
		if _, ok := j.Mission.BuilderCheck(j.Task); !ok || j.Mission.PairStatements() != v.Pair {
			t.Fatal("unexpected grant", v.Path)
		}
		lines := strings.SplitAfter(v.Code, "\n")
		var changes []project.Edit
		result := []change{}
		record := func(e project.Edit, indices ...int) {
			_, diff, err := j.Snapshot.Apply([]project.Edit{e})
			if err != nil {
				t.Fatal(err)
			}
			result = append(result, change{indices, diff})
		}
		for _, option := range repairOptions(j) {
			line := lines[option.Line-1]
			edit := project.Edit{Path: v.Path, Before: line, After: styleFunctionLine(line, option.Replacement)}
			if !j.Mission.Checks.Allows(j.Snapshot, []project.Edit{edit}) || option.Option != len(changes)+1 {
				t.Fatal("unexpected menu edit", v.Path)
			}
			changes = append(changes, edit)
			record(edit, option.Option)
		}
		for b, right := range changes {
			for a, left := range changes[:b] {
				if pair, ok := j.Mission.Checks.Pair(j.Snapshot, left, right); ok {
					record(pair, a+1, b+1)
				}
			}
		}
		out = append(out, result)
	}
	f, err := os.OpenFile(filepath.Join(root, "menus.json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = json.NewEncoder(f).Encode(out); err != nil {
		t.Fatal(err)
	}
}
