package main

import "testing"

func TestQuestionArguments(t *testing.T) {
	for _, tc := range []struct {
		args        []string
		since, text string
	}{
		{[]string{"What", "changed?"}, "", "What changed?"},
		{[]string{"--since", "last"}, "last", "Catch me up"},
		{[]string{"--since", "msg_example", "How", "much?"}, "msg_example", "How much?"},
		{[]string{"What changed --since yesterday?"}, "", "What changed --since yesterday?"},
		{nil, "", ""},
		{[]string{"--since"}, "", ""},
		{[]string{"--since", "mission_bad"}, "", ""},
		{[]string{"--since", "msg_example/path"}, "", ""},
		{[]string{"--since", "last", "   "}, "", ""},
	} {
		q, err := parseQuestion(tc.args)
		if (tc.text == "") != (err != nil) || err == nil && (q.Text != tc.text || q.Since != tc.since) {
			t.Fatal(tc.args, q, err)
		}
	}
}
