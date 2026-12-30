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

func TestReplySnapshot(t *testing.T) {
	for _, args := range [][]string{
		{"--audience", "models", "--snapshot", "src_a", "thread", "-"},
		{"--snapshot", "src_a", "--audience", "models", "thread", "--snapshot", "src_b"},
	} {
		id, p, err := parseReply(args, strings.NewReader("--snapshot src_b\n"))
		if err != nil || id != "thread" || !p.AllowAgents || p.Route != "models" || p.AgentSnapshot != "src_a" || p.Text != "--snapshot src_b" {
			t.Fatal(args, p, err)
		}
	}
	for _, args := range [][]string{
		{"--snapshot", "src_a", "thread", "counts"},
		{"--audience", "members", "--snapshot", "src_a", "thread", "counts"},
		{"--snapshot", "src_a", "--snapshot", "src_b", "--audience", "all", "thread", "counts"},
		{"--audience", "all", "--snapshot", "bad/id", "thread", "counts"},
	} {
		_, p, err := parseReply(args, strings.NewReader(""))
		if err == nil || p.AgentSnapshot != "" || p.AllowAgents {
			t.Fatal(args, p, err)
		}
	}
}
