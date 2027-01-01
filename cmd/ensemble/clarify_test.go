package main

import (
	"strings"
	"testing"
)

func TestClarifyInput(t *testing.T) {
	a := []string{"--revision", "2", "--generation", "7", "-"}
	item, err := parseClarification(a, strings.NewReader("Use the June cohort.\r\n"))
	if err != nil || item.Action != "clarify" || item.Revision != 2 || item.Generation != 7 || item.Text != "Use the June cohort." {
		t.Fatal(item, err)
	}
	for _, bad := range [][]string{a[:4], {"--revision", "0", "--generation", "7", "reply"}, {"--revision", "2", "--generation", "-1", "reply"}, {"--revision", "2", "--generation", "7", " "}, a} {
		if _, err := parseClarification(bad, strings.NewReader(strings.Repeat("x", 2001))); err == nil {
			t.Fatal(bad)
		}
	}
}
