package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/eoisa/ensemble/internal/capacity"
)

// A scripted transport here isolates accounting. This test contributes no
// model evidence to a deployment.
func observationJobs(t *testing.T, s *Store, p Principal) (string, []Job, []Outcome) {
	t.Helper()
	return scopedObservationJobs(t, s, p, nil)
}

func scopedObservationJobs(t *testing.T, s *Store, p Principal, r *capacity.Request) (string, []Job, []Outcome) {
	t.Helper()
	ctx := t.Context()
	var id string
	mustWrite(t, s, p, func(tx *Tx) error {
		r, err := tx.Create(NewMission{Mode: Connected, Goal: "Inspect the activation records", Budget: Micro, Deliverable: "report", Measurement: r})
		id = r.ID
		return err
	})
	lead := take(t, s, p, 0)
	var team []Assignment
	for i := range 4 {
		team = append(team, Assignment{fmt.Sprint("Analyst ", i), "analyst", fmt.Sprint("Check row ", i)})
	}
	complete(t, s, lead, Action{Kind: "fork", Team: team}, 0)
	price := func(Scope, Mission, Task) (Quote, error) { return Quote{MaxCost: 10, Provider: "openai/test"}, nil }
	jobs, err := s.ClaimBatch(ctx, p.Scope, price, 4)
	if err != nil || len(jobs) != 4 {
		t.Fatal(err)
	}
	clock, err := s.CheckIn(ctx, jobs)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	time.Sleep(60 * time.Millisecond)
	end := time.Now()
	out := make([]Outcome, len(jobs))
	for i := range out {
		out[i] = Outcome{Clock: clock, Action: Action{Kind: "report", Text: fmt.Sprint("Inspected ", i)}, Reference: fmt.Sprint("response", i), Input: 103, Output: 21, Charge: 1}
		out[i].Stream.Output(start)
		if i != 3 {
			out[i].Stream.Output(end)
		}
	}
	// Same provider receipt twice and a singleton. Only two workers have
	// distinct sufficiently long spans.
	out[1].Reference = out[0].Reference
	return id, jobs, out
}

func TestObservedActivity(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	q := seed(t, s)
	id, jobs, out := observationJobs(t, s, p)
	ctx := t.Context()
	if err := s.CompleteReports(ctx, jobs, out); err != nil {
		t.Fatal(err)
	}
	if err := s.View(ctx, p, func(tx *Tx) error {
		m, _ := tx.Mission(id)
		_, err := tx.Intervals(m, "")
		return err
	}); !errors.Is(err, ErrConflict) {
		t.Fatal("live export", err)
	}
	lead := take(t, s, p, 0)
	complete(t, s, lead, Action{Kind: "deliver", Text: "Four records inspected."}, 0)
	if err := s.View(ctx, p, func(tx *Tx) error {
		m, err := tx.Mission(id)
		if err != nil {
			return err
		}
		a, err := tx.Activity(m)
		if err != nil {
			return err
		}
		if a.Recorded != 2 || a.Settled != 6 || a.Summary.Population != 2 || a.Summary.Peak != 2 || a.Summary.Minimum != 0 || a.Summary.MeetsOverlap || a.Summary.Window.Assignments != 5 {
			t.Fatal("over/under count", a)
		}
		detail, err := tx.ActivityTimeline(m, false)
		if err != nil {
			return err
		}
		if len(detail.Summary.Trace) == 0 || len(detail.Summary.Trace) != len(detail.Summary.Peaks) ||
			len(detail.Summary.Trace) != len(detail.Summary.Shortfall) {
			t.Fatal("missing timing series")
		}
		var below int64
		var peak int
		for i, n := range detail.Summary.Shortfall {
			below += n
			peak = max(peak, detail.Summary.Peaks[i])
		}
		if below != a.Summary.BelowNS || peak != a.Summary.Peak {
			t.Fatal("incorrect timeline")
		}
		detail.Summary.Trace, detail.Summary.Shortfall, detail.Summary.Peaks = nil, nil, nil
		if !reflect.DeepEqual(a, detail) {
			t.Fatal("changed summary")
		}
		page, err := tx.Intervals(m, "")
		if err != nil {
			return err
		}
		if len(page.Items) != 5 || page.Next != "" {
			t.Fatal("omitted assignments")
		}
		// In one PostgreSQL insert, the first appearance of the repeated
		// provider receipt must win, including when unrelated rows have no
		// usable timing. The later charge still belongs to the later task.
		seen := map[string]bool{}
		for _, x := range page.Items {
			for _, attempt := range x.Attempts {
				if attempt.Worker != x.ID || seen[x.ID] {
					t.Fatal("duplicate observation or mismatched task")
				}
				seen[x.ID] = true
			}
		}
		if len(seen) != 2 || !seen[jobs[0].Task.ID] || !seen[jobs[2].Task.ID] {
			t.Fatal("lost order or recorded a duplicate", seen)
		}
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		if err := enc.Encode(page.Window); err != nil {
			return err
		}
		for _, x := range page.Items {
			if err := enc.Encode(x); err != nil {
				return err
			}
		}
		if bytes.Contains(buf.Bytes(), []byte("response")) || bytes.Contains(buf.Bytes(), []byte("Inspected")) {
			t.Fatal("raw text or receipt leaked")
		}
		got, err := capacity.Recount(&buf, false)
		if err != nil || !reflect.DeepEqual(got, a.Summary) {
			t.Fatal("mismatched recount", got, a, err)
		}
		_, err = tx.Intervals(m, "foreign")
		if !errors.Is(err, ErrMissing) {
			t.Fatal("foreign marker", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.View(ctx, Principal{p.Scope, "sam"}, func(tx *Tx) error {
		m, _ := tx.Mission(id)
		_, err := tx.Intervals(m, "")
		return err
	}); !errors.Is(err, ErrDenied) {
		t.Fatal("member saw raw records", err)
	}
	if err := s.View(ctx, q, func(tx *Tx) error {
		var n int
		if !tx.read("SELECT count(*) FROM ensemble.observations WHERE mission=$1", &n, id) || n != 0 {
			t.Fatal("another tenant saw telemetry")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		m, _ := tx.Mission(id)
		m.Withheld = m.Revision
		tx.putMission(&m)
		if _, err := tx.Activity(m); !errors.Is(err, ErrMissing) {
			t.Fatal("withdrawn summary", err)
		}
		if _, err := tx.Intervals(m, ""); !errors.Is(err, ErrMissing) {
			t.Fatal("withdrawn export", err)
		}
		return nil
	})
}

func TestStaleProgressGetsNoCredit(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id, jobs, out := observationJobs(t, s, p)
	runCommand(t, s, p, id, Control{Action: "pause"})
	for i, j := range jobs {
		if err := s.Complete(t.Context(), j, out[i]); !errors.Is(err, ErrStale) {
			t.Fatal(err)
		}
	}
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		m, _ := tx.Mission(id)
		a, err := tx.Activity(m)
		if err != nil {
			return err
		}
		if m.Spent != 4 || m.Held != 0 || a.Recorded != 0 || a.Summary.Peak != 0 || a.Summary.Population != 0 {
			t.Fatal("stale accounting", a, m.Spent)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
