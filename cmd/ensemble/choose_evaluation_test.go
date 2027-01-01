package main

import (
	"github.com/eoisa/ensemble/internal/core"
	"strings"
	"testing"
)

func TestEvaluationOffersCLI(t *testing.T) {
	t.Setenv("ENSEMBLE_SNAPSHOT", "")
	a, b := "first@"+strings.Repeat("a", 64), "second@"+strings.Repeat("b", 64)
	flags := []string{"--offer-check", a + "=Check seats when used = total.", "--offer-check", b}
	req, err := missionRequest(append(flags, "--review-slots", "40", "Check seats"))
	if err != nil || len(req.EvaluationOffers) != 2 || req.Snapshot != "" || req.Goal != "Check seats" || req.Mode != core.Evaluation || req.ReviewSlots != 40 || req.ChoiceBinding != "" || req.EvaluationOffers[0].Description != "Check seats when used = total." || req.EvaluationOffers[1].Source != "second" {
		t.Fatal(req, err)
	}
	measured, err := missionRequest(append(flags, "--measure", "3", "--after", "2", "--seconds", "4", "Check seats"))
	if err != nil || measured.Measurement == nil || measured.Measurement.Target != 3 || measured.Measurement.After != 2 || measured.Measurement.Seconds != 4 || len(measured.EvaluationOffers) != 2 || measured.Snapshot != "" {
		t.Fatal(measured, err)
	}
	for _, extra := range [][]string{{"--device"}, {"--team-only"}, {"--wait-for-input"}, {"--measure", "3", "--seconds", "0"}, {"--corpus", "a"}, {"--change"}, {"--report"}, {"--offer-check", a}, {"--offer-check", "third@" + strings.Repeat("b", 64)}} {
		if _, err := missionRequest(append(append(flags, extra...), "Check seats")); err == nil {
			t.Fatal(extra)
		}
	}
	for _, bad := range []string{"", "single", a + "=", a + "=   ", a + "=Split\nline", a + "=" + strings.Repeat("a", 385), "src@garbage"} {
		if _, err := missionRequest([]string{"--offer-check", bad, "--offer-check", b, "Goal"}); err == nil {
			t.Fatal(bad)
		}
	}
	if _, err := missionRequest([]string{"--offer-check", a, "Goal"}); err == nil {
		t.Fatal("single option accepted")
	}
	if _, err := missionRequest(flags); err == nil {
		t.Fatal("missing goal accepted")
	}
	t.Setenv("ENSEMBLE_SNAPSHOT", "preexisting")
	if _, err := missionRequest(append(flags, "Goal")); err == nil {
		t.Fatal("mixed source accepted")
	}
}
