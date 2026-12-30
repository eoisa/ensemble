package main

import (
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/core"
)

func TestStartOptions(t *testing.T) {
	t.Setenv("ISA_SNAPSHOT", "other")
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
