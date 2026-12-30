package main

import (
	"strings"
	"testing"
)

func TestReplyAudience(t *testing.T) {
	for _, test := range []struct {
		args    []string
		route   string
		enabled bool
		text    string
	}{
		{[]string{"thread", "observe", "here"}, "", false, "observe here"},
		{[]string{"thread", "--audience", "all"}, "", false, "--audience all"},
		{[]string{"--audience", "members", "thread", "-"}, "", false, "--audience all"},
		{[]string{"--audience", "models", "thread", "-"}, "models", true, "--audience all"},
		{[]string{"--audience", "local", "thread", "counts"}, "local", true, "counts"},
		{[]string{"--audience", "openai", "thread", "counts"}, "openai", true, "counts"},
		{[]string{"--audience", "anthropic", "thread", "counts"}, "anthropic", true, "counts"},
		{[]string{"--audience", "all", "thread", "counts"}, "", true, "counts"},
	} {
		id, p, err := parseReply(test.args, strings.NewReader("--audience all\r\n"))
		if err != nil || id != "thread" || p.AllowAgents != test.enabled || p.Route != test.route || p.Text != test.text || p.Intent != "finding" {
			t.Fatal(test, p, err)
		}
	}
	for _, args := range [][]string{{}, {"thread"}, {"thread", " "}, {"--audience", "local", "--audience", "all", "thread", "counts"}, {"--audience", "public", "thread", "counts"}, {"bad/id", "counts"}, {"thread", "-"}} {
		if _, p, err := parseReply(args, strings.NewReader(strings.Repeat("x", 3001))); err == nil || p.AllowAgents || p.Text != "" {
			t.Fatal(args, "accepted malformed reply")
		}
	}
}
