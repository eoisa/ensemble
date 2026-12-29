// Package fixture is a sealed demonstration project. Only embedded, known
// versions of invite.js may run inside this process. Arbitrary code must be
// executed by a separate sandbox.
package fixture

import (
	_ "embed"
	"encoding/csv"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/eoisa/isa-harness/internal/project"
)

//go:embed product/src/invite.js
var source string

//go:embed product/events.csv
var events string

const File = "src/invite.js"
const badLine = "  if (returnedFromSignIn) return user.defaultWorkspace;\n"

func Source() project.Snapshot {
	return project.Snapshot{ID: "studio-demo", Name: "Orbit · Onboarding", Base: "fixture-v1", Brief: "Activation means opening a first project within 24 hours. Preserve consent and never grant membership from a supplied destination. The data are synthetic.", Files: map[string]string{File: source, "events.csv": events}}
}
func Patch() []project.Edit { return []project.Edit{{Path: File, Before: badLine, After: ""}} }
func Baseline(s project.Snapshot) (string, error) {
	rows, err := csv.NewReader(strings.NewReader(s.Files["events.csv"])).ReadAll()
	if err != nil || len(rows) != 3 || len(rows[0]) != 3 {
		return "", errors.New("missing cohort data")
	}
	var values []string
	for _, row := range rows[1:] {
		total, a := strconv.Atoi(row[1])
		n, b := strconv.Atoi(row[2])
		if a != nil || b != nil || total <= 0 || n < 0 || n > total {
			return "", errors.New("invalid cohort")
		}
		values = append(values, fmt.Sprintf("%s %d/%d (%.0f%%)", row[0], n, total, 100*float64(n)/float64(total)))
	}
	return "First project within 24 hours · " + strings.Join(values, " · ") + ". Cohort differences alone do not establish cause.", nil
}

type Result struct {
	Invitations int `json:"invitations"`
	Denials     int `json:"denials"`
	Regression  int `json:"regression"`
}

func (r Result) Pass() bool { return r.Invitations == 12 && r.Denials == 8 && r.Regression == 8 }
func (r Result) String() string {
	return fmt.Sprintf("%d/12 valid invitations · %d/8 denied correctly · %d/8 unaffected journeys", r.Invitations, r.Denials, r.Regression)
}
func Check(s project.Snapshot) (Result, error) {
	var r Result
	js := s.Files[File]
	// Deliberately disallow evaluating model-generated programs on the service host.
	if js != source && js != strings.Replace(source, badLine, "", 1) {
		return r, errors.New("the local fixture accepts only its two sealed source versions")
	}
	vm := goja.New()
	if _, err := vm.RunString(js); err != nil {
		return r, err
	}
	f, ok := goja.AssertFunction(vm.Get("enterWorkspace"))
	if !ok {
		return r, errors.New("no function")
	}
	for i := 0; i < 28; i++ {
		address := fmt.Sprintf("case%d@example.test", i)
		home := fmt.Sprintf("home-%d", i%4)
		target := fmt.Sprintf("studio-%d", i%3)
		memberships := []string{target, home}
		if i%3 == 0 {
			memberships = append(memberships, "other")
		}
		user := map[string]any{"email": address, "defaultWorkspace": home, "memberships": memberships}
		inv := map[string]any{"email": address, "workspace": target, "state": "valid"}
		expected := target
		if i >= 12 && i < 20 {
			expected = "denied"
			switch (i - 12) / 2 {
			case 0:
				inv["state"] = "expired"
			case 1:
				inv["state"] = "revoked"
			case 2:
				inv["state"] = "reused"
			case 3:
				inv["email"] = "different@example.test"
				if i == 19 {
					inv["email"] = address
					inv["workspace"] = "foreign"
				}
			}
		}
		var invite goja.Value = vm.ToValue(inv)
		if i >= 20 {
			expected = home
			invite = goja.Null()
		}
		result, err := f(goja.Undefined(), vm.ToValue(user), invite, vm.ToValue(i%2 == 1))
		if err != nil {
			return r, err
		}
		if result.String() == expected {
			switch {
			case i < 12:
				r.Invitations++
			case i < 20:
				r.Denials++
			default:
				r.Regression++
			}
		}
	}
	return r, nil
}
