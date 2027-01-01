package main

import (
	"strings"
	"testing"
)

func TestIncidentPaths(t *testing.T) {
	for cli, want := range map[string]string{
		"incidents":                                  "/v1/incidents",
		"incidents incident_4":                       "/v1/incidents?after=incident_4",
		"incidents --closed":                         "/v1/incidents?state=closed",
		"incidents --closed incident_3":              "/v1/incidents?after=incident_3&state=closed",
		"review-access":                              "/v1/reviews",
		"review-access review_a":                     "/v1/reviews?after=review_a",
		"incident a source":                          "/v1/incidents/a/source",
		"incident a affected":                        "/v1/incidents/a/missions",
		"incident a affected m":                      "/v1/incidents/a/missions?after=m",
		"incident a impact":                          "/v1/incidents/a/impact",
		"incident a impact m/7":                      "/v1/incidents/a/impact?after=m%2F7",
		"incident a deliveries m 7":                  "/v1/incidents/a/impact/m/7",
		"incident a deliveries m 2147483647 attempt": "/v1/incidents/a/impact/m/2147483647?after=attempt",
	} {
		got, err := inspectionPath(strings.Fields(cli))
		if err != nil || got != want {
			t.Errorf("%s: %q, %v", cli, got, err)
		}
	}
	for _, cli := range []string{"", "review", "incidents --open", "incidents --closed after extra", "review-access x/y", "incident", "incident a", "incident a resolve", "incident . source", "incident a source 1", "incident a affected m/7", "incident a? source", "incident a impact m", "incident a impact m/3/4", "incident a impact m/0", "incident a impact m/+1", "incident a deliveries m", "incident a deliveries m 00", "incident a deliveries m 2147483648", "incident a deliveries ../m 1", "incident a deliveries m 1 x/y", "incident a deliveries m 1 x y"} {
		if got, err := inspectionPath(strings.Fields(cli)); err == nil || got != "" {
			t.Error("accepted invalid inspection", cli, got)
		}
	}
}
