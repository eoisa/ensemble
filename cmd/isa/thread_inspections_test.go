package main

import (
	"strings"
	"testing"
)

func TestThreadAccessInput(t *testing.T) {
	for _, c := range []struct {
		cmd     string
		input   string
		before  string
		purpose string
	}{
		{"thread-readers topic", "ignored", "", ""},
		{"thread-readers topic -", "check readers\n", "", "check readers"},
		{"thread-inspections topic -", "check earlier\r\n", "", "check earlier"},
		{"thread-inspections topic 123", "ignored", "123", ""},
		{"thread-inspections topic 456 -", "reason", "456", "reason"},
	} {
		q, err := parseThreadAccess(strings.Fields(c.cmd), strings.NewReader(c.input))
		if err != nil || q.Thread != "topic" || q.Purpose != c.purpose || q.Before != c.before {
			t.Fatal(q, err)
		}
	}
	for _, args := range []string{"", "thread-readers", "thread-inspections", "thread-inspections ../other", "thread-inspections t 0", "thread-inspections t +1", "thread-inspections t 01", "thread-inspections t 123 - -", "thread-readers topic some_reason", "thread-readers topic 3 -", "thread-inspections t 9223372036854775808"} {
		if _, err := parseThreadAccess(strings.Fields(args), strings.NewReader("text")); err == nil {
			t.Fatal(args)
		}
	}
	for _, reason := range []string{"", " \n", strings.Repeat("x", 181), strings.Repeat("é", 91)} {
		if _, err := parseThreadAccess([]string{"thread-inspections", "topic", "-"}, strings.NewReader(reason)); err == nil {
			t.Fatal("invalid purpose")
		}
	}
}
