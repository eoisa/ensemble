package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestMeasure(t *testing.T) {
	header := "cohort,signups,first_project_24h\n"
	for _, tc := range []struct {
		rows   string
		result []int64
	}{
		{"direct,600,390\ninvitation,400,140\n", []int64{600, 210, 6500, 400, 260, 3500}},
		{"invitation,3,1\ndirect,2,0\n", []int64{2, 2, 0, 3, 2, 3333}},
		{"direct,0,0\ninvitation,2,1\n", nil},
		{"direct,1,1\ninvitation,1,2\n", nil},
		{"direct,2,1\ndirect,2,0\n", nil},
		{"direct,2,1\nmissing,2,0\n", nil},
		{"direct,2,1\ninvitation,99999999999,0\n", nil},
		{"direct,2,1\ninvitation,1,0\ninvitation,3,1\n", nil},
	} {
		b, _ := json.Marshal(map[string]string{"events.csv": header + tc.rows})
		got, err := measure(strings.NewReader(string(b)))
		if (err == nil) != (tc.result != nil) || !slices.Equal(got, tc.result) {
			t.Errorf("%q gave %v error %v", tc.rows, got, err)
		}
	}
}
