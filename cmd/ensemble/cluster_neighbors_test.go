//go:build linux && clusterfixture

package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/eoisa/ensemble/internal/core"
)

// Only fixture pods receive this flag. No network target can be supplied
// except the two fixed test services and addresses in the kind pod range.
type clusterSite struct {
	tenant, ns, edge, other string
}

func (s clusterSite) service() string { return "ensemble-api." + s.ns + ".svc.cluster.local:7310" }
func (s clusterSite) peerService() string {
	return "ensemble-api." + s.other + ".svc.cluster.local:7310"
}

func testSite(t *testing.T) clusterSite {
	t.Helper()
	site := clusterSite{tenant: "acme", ns: "acme-staging", edge: "edge"}
	switch os.Getenv("ENSEMBLE_TEST_SITE") {
	case "":
	case "first":
		site.other = "north-staging"
	case "second":
		site = clusterSite{tenant: "north", ns: "north-staging", edge: "north-edge", other: "acme-staging"}
	default:
		t.Fatal("unknown cluster fixture site")
	}
	return site
}

func fixturePort(t *testing.T, name string) string {
	t.Helper()
	n, err := strconv.Atoi(os.Getenv(name))
	if err != nil || n < 1024 || n > 65535 {
		t.Fatal("expected disposable PostgreSQL port")
	}
	return strconv.Itoa(n)
}

// Transfer two public test identifiers and two port numbers through the
// disposable control plane. No session or login crosses this channel.
func peerMission(t *testing.T, id string, port int) string {
	t.Helper()
	stageFile(t, "/tmp/mission.new", []byte(fmt.Sprintf("%s %d", id, port)))
	if err := os.Rename("/tmp/mission.new", "/tmp/mission"); err != nil {
		t.Fatal("signal delivery")
	}
	clusterWait(t, "peer")
	matches, err := filepath.Glob("/tmp/peer-mission_*")
	if err != nil || len(matches) != 1 {
		t.Fatal("expected one peer mission")
	}
	foreign := strings.TrimPrefix(matches[0], "/tmp/peer-")
	if !core.ValidID(foreign) || foreign == id {
		t.Fatal("invalid peer mission")
	}
	return foreign
}

// Route this negative control through the operator's own gateway and session.
func missingPeerMission(t *testing.T, front *httptest.Server, client *http.Client, foreign string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, front.URL+"/v1/missions/"+foreign, nil)
	if err != nil {
		t.Fatal("construct missing mission request")
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal("missing mission lookup failed")
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 512))
	if err != nil || res.StatusCode != 404 || !bytes.Equal(bytes.TrimSpace(b), []byte(`{"error":"Not found"}`)) {
		t.Fatal("expected only generic missing mission")
	}
	t.Log("Neighbor mission hidden from the authenticated administrator")
}

func observeNeighborRestart(t *testing.T, original core.Detail, read func() core.Detail) {
	t.Helper()
	began := time.Now()
	var elapsed []time.Duration
	for {
		_, err := os.Stat("/tmp/finish-sampling")
		if err != nil && !os.IsNotExist(err) {
			t.Fatal("failed to read sample marker")
		}
		start := time.Now()
		current := read()
		elapsed = append(elapsed, time.Since(start))
		if current.Mission.ID != original.Mission.ID || current.Mission.Candidate != original.Mission.Candidate ||
			current.Mission.State != "delivered" || current.Counts.Accepted != 8 || len(current.Effects) != len(original.Effects) {
			t.Fatal("neighbor restart affected the delivery")
		}
		for i, e := range original.Effects {
			if current.Effects[i].ID != e.ID || current.Effects[i].State != e.State {
				t.Fatal("neighbor restart changed a receipt")
			}
		}
		if len(elapsed) == 1 {
			stageFile(t, "/tmp/sampling", []byte("ready"))
		}
		if err == nil {
			break
		}
		if time.Since(began) > 3*time.Minute {
			t.Fatal("neighbor restart took too long")
		}
		time.Sleep(250 * time.Millisecond)
	}
	if len(elapsed) < 2 {
		t.Fatal("not enough authenticated samples")
	}
	slices.Sort(elapsed)
	n := len(elapsed)
	t.Logf("Neighbor restart · %d authenticated delivery reads in %s · p95 %s · maximum %s", n, time.Since(began).Round(time.Millisecond), elapsed[(95*n-1)/100], elapsed[n-1])
	stageFile(t, "/tmp/sampled", []byte("complete"))
}
