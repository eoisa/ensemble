package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eoisa/ensemble/internal/capacity"
	"github.com/eoisa/ensemble/internal/workset"
)

const latencyMission = "mission_sample"
const latencyOverview = `{"tenant":"tenant_private","workspace":{"id":"space_private"},"actor":{"id":"person_private","role":"admin","revision":2}}`
const latencyDetail = `{"mission":{"id":"mission_sample","goal":"sensitive test goal","generation":1,"revision":1,"state":"delivered"},"messages":[{"text":"private body"}]}`

func timingStub(t *testing.T, fault string) (apiClient, *atomic.Int32) {
	t.Helper()
	var reads, overviews atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer secret-token" || r.URL.RawQuery != "" {
			t.Error("unexpected request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "private, no-store")
		switch r.URL.Path {
		case "/v1/overview":
			reply := latencyOverview
			if n := overviews.Add(1); fault == "identity" && n > 1 {
				reply = strings.Replace(reply, "person_private", "someone_else", 1)
			}
			if fault == "space" {
				reply = strings.Replace(reply, "space_private", "another", 1)
			}
			if fault == "suspended" {
				reply = strings.Replace(reply, `"role":`, `"suspended":true,"role":`, 1)
			}
			io.WriteString(w, reply)
		case "/v1/missions/" + latencyMission:
			count := reads.Add(1)
			reply := latencyDetail
			switch fault {
			case "change":
				if count == 3 {
					reply = strings.Replace(reply, "private body", "another", 1)
				}
			case "403":
				http.Error(w, "secret-token private body", http.StatusForbidden)
				return
			case "redirect":
				http.Redirect(w, r, "/private", http.StatusTemporaryRedirect)
				return
			case "cached":
				w.Header().Set("Cache-Control", "public")
			case "html":
				w.Header().Set("Content-Type", "text/html")
			case "large":
				reply += strings.Repeat(" ", 512<<10)
			case "hidden":
				reply = strings.Replace(reply, `"state":`, `"withheldThrough":1,"state":`, 1)
			case "duplicate":
				reply = strings.Replace(reply, `"state":`, `"STATE":"blocked","state":`, 1)
			case "wrong":
				reply = strings.Replace(reply, latencyMission, "mission_different", 1)
			case "live":
				reply = strings.Replace(reply, "delivered", "running", 1)
			}
			io.WriteString(w, reply)
		default:
			t.Error("followed a redirect or used a different endpoint")
		}
	}))
	t.Cleanup(server.Close)
	return apiClient{origin: server.URL, space: "space_private", token: "secret-token"}, &reads
}

func instantReadClock() timingClock {
	at := time.Unix(1700000000, 0)
	return timingClock{
		now: func() time.Time { at = at.Add(time.Millisecond); return at },
		gap: func(ctx context.Context) error { at = at.Add(responseGap); return ctx.Err() },
	}
}

func TestResponsivenessSample(t *testing.T) {
	c, reads := timingStub(t, "")
	s, err := c.timeMission(t.Context(), latencyMission, instantReadClock())
	if err != nil || s.P95 != int64(time.Millisecond) || s.check() != nil || reads.Load() != responseCount {
		t.Fatalf("got %d reads and %d ns, %v", reads.Load(), s.P95, err)
	}
	b, _ := json.Marshal(s)
	for _, secret := range []string{"secret-token", "person_private", "space_private", "tenant_private", "sensitive", "private body", latencyMission, c.origin} {
		if bytes.Contains(b, []byte(secret)) {
			t.Fatal("identity or content in sample")
		}
	}
	for _, args := range [][]string{nil, {"sample"}, {"sample", "mission_x/next"}, {"sample", "mission_a?x"}, {"sample", "mission_"}, {"sample", "person_private"}, {"sample", latencyMission, "more"}} {
		if c.sampleResponsiveness(t.Context(), args, io.Discard) == nil {
			t.Fatal("accepted invalid sample request")
		}
	}
	if reads.Load() != responseCount {
		t.Fatal("extra mission reads")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := timingGap(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestResponsivenessStops(t *testing.T) {
	for _, test := range []struct {
		name  string
		count int32
	}{
		{"space", 0}, {"suspended", 0}, {"identity", responseCount}, {"change", 3}, {"403", 1}, {"redirect", 1},
		{"cached", 1}, {"html", 1}, {"large", 1}, {"hidden", 1}, {"duplicate", 1}, {"wrong", 1}, {"live", 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, reads := timingStub(t, test.name)
			s, err := c.timeMission(t.Context(), latencyMission, instantReadClock())
			if err == nil || len(s.Reads) != 0 || s.Subject != "" || reads.Load() != test.count {
				t.Fatalf("reads %d, error %v", reads.Load(), err)
			}
			for _, secret := range []string{"secret-token", "private body", "space_private", latencyMission, c.origin} {
				if strings.Contains(err.Error(), secret) {
					t.Fatal("sensitive diagnostic")
				}
			}
		})
	}
}

func latencySampleAt(start time.Time, p95 int64) responseSample {
	s := responseSample{Protocol: responseProtocol, Subject: strings.Repeat("3a", 32), Started: start,
		Ended: start.Add(90 * time.Second), Elapsed: int64(90 * time.Second), P95: p95}
	for i := range responseCount {
		switch {
		case i < 50:
			s.Reads = append(s.Reads, p95+1)
		case i == 50:
			s.Reads = append(s.Reads, p95)
		default:
			s.Reads = append(s.Reads, 100)
		}
	}
	return s
}

func TestResponsivenessComparison(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, v responseSample) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	at := time.Unix(1710000000, 0).UTC()
	t.Setenv("ENSEMBLE_ORIGIN", "bad")
	t.Setenv("ENSEMBLE_CONFIG", filepath.Join(dir, "no-config"))
	for _, test := range []struct {
		quiet, busy        int64
		absolute, relative bool
	}{
		{5_000_000, 6_000_000, true, true},
		{5_000_000, 6_000_001, true, false},
		{90_000_000, 100_000_000, true, true},
		{90_000_000, 100_000_001, false, true},
		{5_000_000, 101_000_000, false, false},
	} {
		quiet, busy := latencySampleAt(at, test.quiet), latencySampleAt(at.Add(2*time.Minute), test.busy)
		a, b := write("quiet", quiet), write("busy", busy)
		var buf bytes.Buffer
		err := compareResponsiveness([]string{a, b}, &buf)
		var parsed struct {
			Relative bool  `json:"within20Percent"`
			Absolute bool  `json:"within100ms"`
			Pass     bool  `json:"meetsLatencyTargets"`
			P95      int64 `json:"busyP95Ns"`
		}
		if json.Unmarshal(buf.Bytes(), &parsed) != nil || parsed.P95 != test.busy ||
			parsed.Absolute != test.absolute || parsed.Relative != test.relative || parsed.Pass != (test.absolute && test.relative) ||
			(err == nil) != parsed.Pass {
			t.Fatalf("%v: %s (%v)", test, buf.String(), err)
		}
	}
	quiet := latencySampleAt(at, 5_000_000)
	a := write("quiet", quiet)
	for i, mutate := range []func(*responseSample){
		func(s *responseSample) { s.Subject = strings.Repeat("ff", 32) },
		func(s *responseSample) { s.Subject = "invalid" },
		func(s *responseSample) { s.Protocol = "other" },
		func(s *responseSample) { s.Protocol = "isa.responsiveness.v1" },
		func(s *responseSample) { s.Reads = s.Reads[:999] },
		func(s *responseSample) { s.Reads[999] = 0 },
		func(s *responseSample) { s.Reads[0] = int64(responseCall) + 1 },
		func(s *responseSample) { s.P95++ },
		func(s *responseSample) { s.Elapsed -= int64(time.Second) },
		func(s *responseSample) { s.Ended = s.Started.Add(time.Second); s.Elapsed = int64(time.Second) },
		func(s *responseSample) { s.Started = s.Started.Add(-time.Minute); s.Ended = s.Ended.Add(-time.Minute) },
	} {
		b := latencySampleAt(quiet.Ended, 5_000_000)
		mutate(&b)
		var buf bytes.Buffer
		if err := compareResponsiveness([]string{a, write(fmt.Sprint(i), b)}, &buf); err == nil || buf.Len() > 0 {
			t.Fatal("invalid reading", i)
		}
	}
}

func TestResponsivenessRecount(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, b []byte) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	capture := func(name string, s responseSample) string {
		t.Helper()
		b, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		return write(name, b)
	}
	at := time.Unix(1710000000, 0).UTC()
	var input bytes.Buffer
	if err := workset.Example(&input, 2, 2); err != nil {
		t.Fatal(err)
	}
	source := write("corpus", input.Bytes())
	set, err := workset.Parse(&input)
	if err != nil {
		t.Fatal(err)
	}
	w := capacity.Window{
		Owner:  capacity.Owner{Tenant: "first", Workspace: "product", Principal: "owner", Mission: "primary"},
		Target: 2, DurationNS: int64(180 * time.Second), MaxGapNS: int64(time.Second), Assignments: 2,
		Corpus: workset.Profile{Manifest: set.Manifest(), Checker: strings.Repeat("c", 64)},
		Final:  workset.Tally{Jobs: 2, Passing: 1, Cases: 4, Passed: 3},
	}
	w.Plan, err = capacity.DeclareWork(w.Owner, capacity.Request{Target: 2, After: 30, Seconds: 180}, at, 1, 1, strings.Repeat("a", 64), time.Second, w.Commitment())
	if err != nil {
		t.Fatal(err)
	}
	start := at.Add(30 * time.Second)
	record := func(last int64) string {
		t.Helper()
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		if err := enc.Encode(w); err != nil {
			t.Fatal(err)
		}
		zero := int64(0)
		for n := 1; n <= 2; n++ {
			entry, ok := set.Entry(n)
			if !ok {
				t.Fatal(n)
			}
			end := w.DurationNS
			if n == 2 {
				end = last
			}
			name := fmt.Sprintf("worker-%d", n)
			a := capacity.Assignment{Owner: w.Owner, ID: name, PlanID: w.Plan.ID,
				Job: &capacity.Evaluation{Entry: entry, Generation: 1, Attempt: "attempt-" + name, Passed: &n},
				Attempts: []capacity.Attempt{{Worker: name, Role: "worker", Generation: 1, UntilNS: end,
					Spans: []capacity.Span{{Evidence: "test_progress", EndNS: end, MaxGapNS: &zero, UncertaintyNS: &zero}}}}}
			if err := enc.Encode(a); err != nil {
				t.Fatal(err)
			}
		}
		return write("trace", b.Bytes())
	}
	compare := func(q, b responseSample, end int64, timeline bool) (measurement, error) {
		t.Helper()
		args := []string{"recount", "--gap-analysis", "--plan-id", w.Plan.ID, "--corpus", source,
			"--quiet-reads", capture("quiet", q), "--busy-reads", capture("busy", b)}
		if timeline {
			args = append(args, "--timeline")
		}
		args = append(args, record(end))
		var out bytes.Buffer
		err := measure(args, &out)
		var info measurement
		if out.Len() > 0 && json.Unmarshal(out.Bytes(), &info) != nil {
			t.Fatalf("invalid comparison output, %v", err)
		}
		return info, err
	}
	quiet := latencySampleAt(at.Add(-96*time.Second), 5_000_000)
	busy := latencySampleAt(start.Add(6*time.Second), 6_000_000)
	info, err := compare(quiet, busy, w.DurationNS, false)
	o := info.Observer
	if err != nil || info.Gaps == nil || info.Gaps.Support == nil || o == nil || o.From != 0 || o.Until != 102 || o.Minimum != 2 || !o.MeetsBoth || len(info.Result.Trace) != 0 || info.Source != "corpus_matched_timing_and_grades_unverified" {
		t.Fatal("wrong reading", o, err)
	}
	// A slow observer and a shortfall after the read must each fail
	// independently. Include a second if even one nanosecond touches it.
	late := latencySampleAt(start.Add(6*time.Second+1), 6_000_001)
	info, err = compare(quiet, late, w.DurationNS, true)
	o = info.Observer
	if err == nil || o == nil || o.MeetsBoth || !o.WindowMet || o.Latency.Pass || o.Until != 103 || len(info.Result.Trace) != 180 {
		t.Fatal(o, err)
	}
	info, err = compare(quiet, busy, w.DurationNS-1, false)
	o = info.Observer
	if err == nil || info.Gaps == nil || info.Gaps.Support != nil || o == nil || o.MeetsBoth || o.WindowMet || o.Minimum != 2 || !o.Latency.Pass {
		t.Fatal(o, err)
	}
	info, err = compare(quiet, busy, int64(102*time.Second)-1, true)
	o = info.Observer
	if err == nil || o == nil || o.Minimum != 1 || o.WindowMet {
		t.Fatal(o, err)
	}
	for _, test := range []readPair{
		{latencySampleAt(at.Add(-96*time.Second+1), 1), busy},
		{quiet, latencySampleAt(start.Add(6*time.Second-1), 1)},
		{quiet, latencySampleAt(start.Add(84*time.Second+1), 1)},
	} {
		got, err := compare(test.quiet, test.busy, w.DurationNS, false)
		if err == nil || got.Observer != nil {
			t.Fatal("missing clock margin", got.Observer, err)
		}
	}
	for _, args := range [][]string{{"--quiet-reads", ""}, {"--busy-reads", "busy"}, {"--quiet-reads", "quiet", "--busy-reads", "busy"}} {
		err := measure(append(append([]string{"recount"}, args...), "absent"), io.Discard)
		if err == nil || !strings.Contains(err.Error(), "checking observer timing requires") {
			t.Fatal("partial comparison", args, err)
		}
	}
}
