package main

import (
	"strings"
	"testing"

	"github.com/eoisa/ensemble/internal/core"
)

func TestStartOptions(t *testing.T) {
	t.Setenv("ENSEMBLE_SNAPSHOT", "other")
	for _, text := range []string{"--seconds 3 Goal", "--measure 1 --after -1 Goal", "--measure 0 Goal", "--measure 25001 Goal", "--measure 1 --seconds 0 Goal", "--measure 2", "--report --change Goal", "--other Goal"} {
		if _, err := missionRequest(strings.Fields(text)); err == nil {
			t.Fatal(text)
		}
	}
	in, err := missionRequest([]string{"--device", "--forum", "--change", "--measure", "25000", "--after", "600", "Make", "onboarding better."})
	if err != nil || in.Goal != "Make onboarding better." || in.Measurement == nil || in.Measurement.Seconds != 1800 || in.Measurement.After != 600 || in.Measurement.Target != 25000 || in.LocalModel != core.DeviceModel || in.Snapshot != "other" || !in.Forum || in.Deliverable != "change" {
		t.Fatal(in, err)
	}
	in, err = missionRequest([]string{"--forum", "Ordinary local example"})
	if err != nil || in.Measurement != nil || in.LocalModel != "" || !in.Forum {
		t.Fatal(in, err)
	}
}

func TestTopicOptions(t *testing.T) {
	for _, input := range []string{"--team-only --follow a Work", "--follow a --follow a Work", "--follow a --follow b --follow c --follow d --follow e Work", "--follow a --corpus corpus1 Work", "--team-only --corpus corpus1 Work"} {
		if _, err := missionRequest(strings.Fields(input)); err == nil {
			t.Fatal(input)
		}
	}
	got, err := missionRequest(strings.Fields("--follow a --follow b Investigate"))
	if err != nil || !got.Forum || got.TeamOnly || strings.Join(got.Follow, ",") != "a,b" {
		t.Fatal(got, err)
	}
	got, err = missionRequest(strings.Fields("--team-only Investigate"))
	if err != nil || !got.Forum || !got.TeamOnly || len(got.Follow) != 0 {
		t.Fatal(got, err)
	}
}
