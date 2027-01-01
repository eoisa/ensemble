//go:build !wasip1

package project

import (
	"strings"
	"testing"
)

func TestFollowUpPreservesGroupsAndFilter(t *testing.T) {
	const header = "step,period,reached,started,channel\n"
	m := Measurement{Name: "First open", Group: "step", Successes: "reached", Trials: "started", Filter: &Filter{"channel", "web"}, CSV: header + "Start,p1,2,7,web\nEnd,p2,4,8,web\nExtra,p3,8,10,app\n"}
	original, err := m.calculate()
	if err != nil {
		t.Fatal(err)
	}
	// Reorder, include a period previously excluded by the filter, and
	// include a repeated period only outside the selected population.
	const data = header + "End,p3,5,8,web\nStart,p3,6,9,web\nStart,p3,0,9,app\n"
	for _, period := range []string{"period", ""} {
		got, err := m.FollowUp(original, data, period)
		if err != nil || got.Selected != 2 || got.Rows != 3 || len(got.Rates) != 2 || got.Rates[0].Group != "Start" || got.Rates[0].Trials != 9 {
			t.Fatalf("%+v %v", got, err)
		}
	}
	for _, period := range []string{"missing", "reached", "started", "step", "channel", "Period"} {
		if _, err := m.FollowUp(original, data, period); err == nil {
			t.Errorf("accepted period column %q", period)
		}
	}
	for name, input := range map[string]string{
		"reused in another group": strings.Replace(data, "End,p3", "End,p1", 1),
		"repeated in same group":  data + "End,p3,2,8,web\n",
		"blank period":            strings.Replace(data, "p3", "", 1),
		"missing group":           strings.Replace(data, "5,8,web", "5,8,app", 1),
		"changed group":           strings.Replace(data, "End", "Other", 1),
		"extra group":             data + "Extra,p3,8,9,web\n",
		"different column":        strings.Replace(data, "period", "time", 1),
		"out of order":            strings.Replace(data, "step,period", "period,step", 1),
		"impossible":              data + "End,p4,10,9,web\n",
		"overflow":                data + "End,p4,1,9000000000000000,web\n",
		"malformed":               data + "Start\n",
		"no rows":                 header,
	} {
		if _, err := m.FollowUp(original, input, "period"); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
	m.CSV += "End,p2,1,4,web\n"
	repeated, err := m.calculate()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.FollowUp(repeated, data, "period"); err == nil {
		t.Fatal("accepted duplicate in baseline")
	}
	if _, err := m.FollowUp(original, data, ""); err == nil {
		t.Fatal("accepted different baseline")
	}
}
