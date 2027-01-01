package main

import (
	"strings"
	"testing"
)

func TestInspectionLogCLI(t *testing.T) {
	for _, tc := range []struct {
		args, before string
		views        bool
	}{
		{"inspection-log -", "", false},
		{"inspection-log 123 -", "123", false},
		{"inspection-log --viewers -", "", true},
		{"inspection-log --viewers 33 -", "33", true},
	} {
		got, err := parseInspectionLog(strings.Fields(tc.args), strings.NewReader("  investigate\r\n"))
		if err != nil || got.Before != tc.before || got.Viewers != tc.views || got.Purpose != "investigate" {
			t.Fatal(tc.args, got, err)
		}
	}
	for _, args := range []string{"", "wrong -", "inspection-log", "inspection-log 0 -", "inspection-log ++ -", "inspection-log 07 -",
		"inspection-log --viewers review", "inspection-log 1 2 -", "inspection-log -2 -", "inspection-log --admin -", "inspection-log --viewers --viewers -"} {
		if _, err := parseInspectionLog(strings.Fields(args), strings.NewReader("valid purpose")); err == nil {
			t.Fatal(args)
		}
	}
	for _, s := range []string{"", "   ", strings.Repeat("ø", 91), strings.Repeat("a", 181)} {
		if _, err := parseInspectionLog([]string{"inspection-log", "-"}, strings.NewReader(s)); err == nil {
			t.Fatal("bad purpose")
		}
	}
}

func TestInspectionRecordCLI(t *testing.T) {
	got, err := parseInspectionRecord([]string{"inspection-record", "9007199254740993", "-"}, strings.NewReader(" verify access\n"))
	if err != nil || got.Record != "9007199254740993" || got.Purpose != "verify access" {
		t.Fatal(got, err)
	}
	for _, line := range []string{"", "inspection-record 0 -", "inspection-record 99", "inspection-record 001 -", "inspection-record +1 -", "wrong 22 -", "inspection-record -1 -", "inspection-record 2 purpose", "inspection-record 2 - extra"} {
		if _, err := parseInspectionRecord(strings.Fields(line), strings.NewReader("test")); err == nil {
			t.Fatal(line)
		}
	}
	if _, err := parseInspectionRecord([]string{"inspection-record", "12", "-"}, strings.NewReader(" ")); err == nil {
		t.Fatal("blank purpose")
	}
}
