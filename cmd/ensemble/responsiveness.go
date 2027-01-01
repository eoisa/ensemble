package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/eoisa/ensemble/internal/capacity"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/strictjson"
)

// This samples a single operator's delivered staging mission. It cannot
// choose another tenant, queue work or act on a slow reading.
const (
	responseProtocol = "ensemble.responsiveness.v1"
	responseCount    = 1000
	responseGap      = 50 * time.Millisecond
	responseCall     = 5 * time.Second
	responseDeadline = 3 * time.Minute
	maxTimingFile    = 64 << 10
)

type responseSample struct {
	Protocol string    `json:"protocol"`
	Subject  string    `json:"subjectSHA256"`
	Started  time.Time `json:"started"`
	Ended    time.Time `json:"ended"`
	Elapsed  int64     `json:"elapsedNs"`
	Reads    []int64   `json:"samplesNs"`
	P95      int64     `json:"p95Ns"`
}

var errTiming = errors.New("expected a complete, consistent responsiveness sample")

func responseP95(values []int64) int64 {
	copy := slices.Clone(values)
	slices.Sort(copy)
	return copy[949] // Nearest rank over exactly 1,000 reads.
}

func (s responseSample) check() error {
	subject, err := hex.DecodeString(s.Subject)
	if err != nil || len(subject) != 32 || hex.EncodeToString(subject) != s.Subject || (s.Protocol != responseProtocol && s.Protocol != "isa.responsiveness.v1") ||
		len(s.Reads) != responseCount || s.Started.IsZero() || !s.Started.Before(s.Ended) ||
		s.Elapsed < 1 || s.Elapsed > int64(responseDeadline) || s.P95 != responseP95(s.Reads) {
		return errTiming
	}
	// Sleep and local parsing are outside the individual request intervals.
	// Reject impossible totals and a clock step during the batch.
	delta := s.Ended.Sub(s.Started) - time.Duration(s.Elapsed)
	if delta < -250*time.Millisecond || delta > 250*time.Millisecond {
		return errTiming
	}
	total := int64(responseGap) * (responseCount - 1)
	for _, n := range s.Reads {
		if n < 1 || n > int64(responseCall) {
			return errTiming
		}
		total += n
	}
	if total > s.Elapsed {
		return errTiming
	}
	return nil
}

// Never include request URLs, response bytes, login details or network
// error bodies in a timing record or an operator diagnostic.
func (c apiClient) timingRead(ctx context.Context, path string, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, responseCall)
	defer cancel()
	unavailable := errors.New("staging read unavailable")
	res, err := c.request(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, unavailable
	}
	defer res.Body.Close()
	typ, _, _ := strings.Cut(res.Header.Get("Content-Type"), ";")
	if res.StatusCode != http.StatusOK || strings.TrimSpace(typ) != "application/json" ||
		!slices.ContainsFunc(strings.Split(res.Header.Get("Cache-Control"), ","), func(s string) bool { return strings.EqualFold(strings.TrimSpace(s), "no-store") }) {
		return nil, unavailable
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(b) == 0 || int64(len(b)) > limit || ctx.Err() != nil {
		return nil, unavailable
	}
	return b, nil
}

// Check the identity on both sides of the measured interval. Hash the
// identity, never the bearer token. A refreshed login can still be compared.
func (c apiClient) timingIdentity(ctx context.Context) (string, error) {
	raw, err := c.timingRead(ctx, "/v1/overview", 4<<20)
	var o struct {
		Tenant    string `json:"tenant"`
		Workspace struct {
			ID string `json:"id"`
		} `json:"workspace"`
		Actor core.Member `json:"actor"`
	}
	if err != nil || strictjson.Object(raw) != nil || json.Unmarshal(raw, &o) != nil ||
		!core.ValidID(o.Tenant) || o.Workspace.ID != c.space || !core.ValidID(o.Actor.ID) ||
		o.Actor.Disabled || o.Actor.Suspended || o.Actor.Role == "" {
		return "", errors.New("unable to confirm the staging identity and workspace")
	}
	b, _ := json.Marshal([]any{responseProtocol, c.origin, o.Tenant, c.space, o.Actor.ID, o.Actor.Role, o.Actor.Revision})
	return core.Digest(b), nil
}

type timingClock struct {
	now func() time.Time
	gap func(context.Context) error
}

func timingGap(ctx context.Context) error {
	timer := time.NewTimer(responseGap)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c apiClient) sampleResponsiveness(ctx context.Context, args []string, w io.Writer) error {
	if len(args) != 2 || args[0] != "sample" || !strings.HasPrefix(args[1], "mission_") || len(args[1]) <= len("mission_") || !core.ValidID(args[1]) {
		return errors.New("use ensemble responsiveness sample MISSION to issue 1,000 reads")
	}
	ctx, cancel := context.WithTimeout(ctx, responseDeadline)
	defer cancel()
	s, err := c.timeMission(ctx, args[1], timingClock{time.Now, timingGap})
	if err != nil {
		return err
	}
	return json.NewEncoder(w).Encode(s)
}

func (c apiClient) timeMission(ctx context.Context, id string, clock timingClock) (responseSample, error) {
	var zero responseSample
	who, err := c.timingIdentity(ctx)
	if err != nil {
		return zero, err
	}
	start := clock.now()
	s := responseSample{Protocol: responseProtocol, Started: start.UTC(), Reads: make([]int64, 0, responseCount)}
	var fixed []byte
	for i := range responseCount {
		if i != 0 {
			if err := clock.gap(ctx); err != nil {
				return zero, err
			}
		}
		began := clock.now()
		body, err := c.timingRead(ctx, "/v1/missions/"+id, 512<<10)
		elapsed := clock.now().Sub(began)
		if err != nil || elapsed <= 0 || elapsed > responseCall {
			return zero, fmt.Errorf("read %d of %d failed or exceeded its time limit", i+1, responseCount)
		}
		if i == 0 {
			var d struct {
				Mission core.Mission `json:"mission"`
			}
			if strictjson.Object(body) != nil || json.Unmarshal(body, &d) != nil || d.Mission.ID != id ||
				d.Mission.State != "delivered" || d.Mission.Revision < 1 || d.Mission.Generation < 1 || d.Mission.Withheld >= d.Mission.Revision {
				return zero, errors.New("use a delivered mission with a stable, visible result")
			}
			fixed = body
			s.Subject = core.Digest([]byte(who + core.Digest(body)))
		} else if !bytes.Equal(fixed, body) {
			return zero, fmt.Errorf("mission response changed on read %d of %d", i+1, responseCount)
		}
		s.Reads = append(s.Reads, int64(elapsed))
	}
	end := clock.now()
	s.Ended, s.Elapsed = end.UTC(), end.Sub(start).Nanoseconds()
	s.P95 = responseP95(s.Reads)
	again, err := c.timingIdentity(ctx)
	if err != nil || again != who {
		return zero, errors.New("could not confirm the same staging identity after sampling")
	}
	if err = s.check(); err != nil {
		return zero, err
	}
	return s, nil
}

func readTiming(path string) (responseSample, error) {
	var s responseSample
	raw, err := boundedFile(path, maxTimingFile)
	if err != nil || strictjson.Decode(bytes.NewReader(raw), &s, maxTimingFile) != nil {
		return responseSample{}, errTiming
	}
	return s, s.check()
}

type latencyResult struct {
	Subject  string  `json:"subjectSHA256"`
	Quiet    int64   `json:"quietP95Ns"`
	Busy     int64   `json:"busyP95Ns"`
	Factor   float64 `json:"p95Ratio"`
	Absolute bool    `json:"within100ms"`
	Relative bool    `json:"within20Percent"`
	Pass     bool    `json:"meetsLatencyTargets"`
}

type readPair struct {
	quiet, busy responseSample
}

func readLatencyPair(quietPath, busyPath string) (readPair, error) {
	quiet, err := readTiming(quietPath)
	if err != nil {
		return readPair{}, err
	}
	busy, err := readTiming(busyPath)
	if err != nil {
		return readPair{}, err
	}
	if quiet.Protocol != busy.Protocol || quiet.Subject != busy.Subject || busy.Started.Before(quiet.Ended) {
		return readPair{}, errors.New("use nonoverlapping samples of the same delivered result and identity, quiet first")
	}
	return readPair{quiet, busy}, nil
}

func (p readPair) result() latencyResult {
	quiet, busy := p.quiet, p.busy
	// Check the exact ratio with bounded integers. The display is descriptive.
	overall, relative := busy.P95 <= int64(100*time.Millisecond), busy.P95*5 <= quiet.P95*6
	return latencyResult{busy.Subject, quiet.P95, busy.P95, float64(busy.P95) / float64(quiet.P95), overall, relative, overall && relative}
}

func compareResponsiveness(args []string, w io.Writer) error {
	if len(args) != 2 {
		return errors.New("use ensemble responsiveness compare QUIET.json BUSY.json")
	}
	p, err := readLatencyPair(args[0], args[1])
	if err != nil {
		return err
	}
	grade := p.result()
	if err := json.NewEncoder(w).Encode(grade); err != nil {
		return err
	}
	if !grade.Pass {
		return errors.New("staging read latency missed a target")
	}
	return nil
}

type observerWindow struct {
	Latency        latencyResult `json:"latency"`
	PaddingSeconds int           `json:"paddingSeconds"`
	From           int           `json:"fromSecond"`
	Until          int           `json:"untilSecondExclusive"`
	Minimum        int           `json:"minimumOverPaddedSeconds"`
	WindowMet      bool          `json:"wholeWindowMeetsTarget"`
	MeetsBoth      bool          `json:"meetsWindowAndLatencyTargets"`
}

// Allow three seconds per host as in the paired-host experiment. The
// operator must independently establish this bound throughout the trial.
// Any second touched by the resulting interval is included in full.
func (p readPair) overlay(s capacity.Summary) (*observerWindow, error) {
	const pad = 6 * time.Second
	plan := s.Window.Plan
	created, err := time.Parse(time.RFC3339Nano, plan.Created)
	if err != nil || plan.ID == "" || plan.Request.Validate() != nil || s.Coverage == nil || !s.Coverage.Complete ||
		len(s.Trace) != plan.Seconds || s.Window.Target != plan.Target || s.Window.DurationNS != int64(plan.Seconds)*int64(time.Second) {
		return nil, errors.New("observer timing requires a complete planned corpus with per-second counts")
	}
	if p.quiet.Ended.Add(pad).After(created) {
		return nil, errors.New("the quiet sample must finish at least six seconds before mission creation")
	}
	start := created.Add(time.Duration(plan.After) * time.Second)
	begin, end := p.busy.Started.Add(-pad), p.busy.Ended.Add(pad)
	if begin.Before(start) || !end.After(begin) || end.After(start.Add(time.Duration(plan.Seconds)*time.Second)) {
		return nil, errors.New("the busy sample must lie inside the plan with six seconds to spare on each side")
	}
	from := int(begin.Sub(start) / time.Second)
	until := int((end.Sub(start) + time.Second - 1) / time.Second)
	minimum := slices.Min(s.Trace[from:until])
	whole := s.MeetsOverlap && s.Minimum >= plan.Target && s.BelowNS == 0 && minimum >= plan.Target
	latency := p.result()
	return &observerWindow{Latency: latency, PaddingSeconds: int(pad / time.Second),
		From: from, Until: until, Minimum: minimum, WindowMet: whole, MeetsBoth: whole && latency.Pass}, nil
}
