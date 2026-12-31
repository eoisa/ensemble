package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/capacity"
	"github.com/eoisa/isa-harness/internal/workset"
)

func TestPlannedActivity(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	ctx := t.Context()
	req := capacity.Request{Target: 25000, After: 600, Seconds: 1800}
	id, jobs, out := scopedObservationJobs(t, s, p, &req)
	var original capacity.Plan
	if err := s.View(ctx, p, func(tx *Tx) error {
		m, err := tx.Mission(id)
		if err != nil {
			return err
		}
		a, err := tx.PlannedActivity(m)
		if err != nil {
			return err
		}
		original = *m.Measurement
		if original.ID == "" || original.MaxGapNS != time.Second.Nanoseconds() || original.Request != req || a.Summary.Window.Plan != original || a.Phase != "scheduled" || m.Slots != 16 || a.Summary.Window.DurationNS != int64(1800*time.Second) {
			t.Fatal(m, a)
		}
		if _, err := tx.PlannedIntervals(m, ""); !errors.Is(err, ErrConflict) {
			t.Fatal("unstable export", err)
		}
		if measurementPhase(m, m.Created.Add(600*time.Second)) != "counting" || measurementPhase(m, m.Created.Add(2400*time.Second)) != "settling" {
			t.Fatal("wrong boundaries")
		}
		// A valid but different header cannot replace the original event.
		replacement, err := capacity.Declare(a.Summary.Window.Owner, capacity.Request{Target: 1, After: 0, Seconds: 1}, m.Created, m.Revision, m.Generation, original.Context, time.Second)
		if err != nil {
			return err
		}
		m.Measurement = &replacement
		if _, err := tx.PlannedActivity(m); !errors.Is(err, ErrConflict) {
			t.Fatal("replaced mission window", err)
		}
		m.Measurement = &original
		changed := original
		changed.Target = 1
		m.Measurement = &changed
		if _, err := tx.PlannedActivity(m); !errors.Is(err, ErrConflict) {
			t.Fatal("modified digest input", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.CompleteReports(ctx, jobs, out); err != nil {
		t.Fatal(err)
	}
	complete(t, s, take(t, s, p, 0), Action{Kind: "deliver", Text: "Four records inspected."}, 0)
	if err := s.View(ctx, p, func(tx *Tx) error {
		m, err := tx.Mission(id)
		if err != nil {
			return err
		}
		a, err := tx.PlannedActivity(m)
		if err != nil {
			return err
		}
		regular, err := tx.Activity(m)
		if err != nil {
			return err
		}
		if *m.Measurement != original || a.Phase != "early_finish" || a.Recorded != 2 || regular.Summary.Peak != 2 || a.Summary.Peak != 0 || a.Summary.Accepted != 0 || a.Summary.BelowNS != int64(1800*time.Second) || a.Summary.MeetsOverlap {
			t.Fatal(a, regular)
		}
		e, err := tx.PlannedIntervals(m, "")
		if err != nil {
			return err
		}
		if len(e.Items) != 5 || e.Next != "" || e.Window.Plan != original {
			t.Fatal(e)
		}
		var data bytes.Buffer
		enc := json.NewEncoder(&data)
		if err := enc.Encode(e.Window); err != nil {
			return err
		}
		for _, x := range e.Items {
			if err := enc.Encode(x); err != nil {
				return err
			}
			if x.PlanID != original.ID {
				t.Fatal("missing origin")
			}
			for _, g := range x.Attempts {
				if g.GrantedNS >= 0 || g.UntilNS >= 0 || g.Spans[0].StartNS >= 0 || g.Spans[0].EndNS >= 0 {
					t.Fatal("span not shifted")
				}
			}
		}
		counted, err := capacity.Recount(&data, false)
		if err != nil || !reflect.DeepEqual(counted, a.Summary) {
			t.Fatal("recount mismatch", err, counted, a.Summary)
		}
		m.Updated = m.Created.Add(2400 * time.Second)
		if measurementPhase(m, m.Updated) != "complete" {
			t.Fatal("missing result")
		}
		m.Withheld = m.Revision
		if _, err := tx.PlannedActivity(m); !errors.Is(err, ErrMissing) {
			t.Fatal("withdrawn records", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.View(ctx, Principal{p.Scope, "sam"}, func(tx *Tx) error {
		m, _ := tx.Mission(id)
		_, err := tx.PlannedIntervals(m, "")
		return err
	}); !errors.Is(err, ErrDenied) {
		t.Fatal("member saw intervals", err)
	}
}

func TestPlannedActivityAuthority(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	req := capacity.Request{Target: 1, After: 0, Seconds: 3}
	create := func(who Principal, r *capacity.Request) (string, error) {
		var id string
		err := s.Write(t.Context(), who, func(tx *Tx) error {
			receipt, err := tx.Create(NewMission{Goal: "Choose an improvement", Forum: true, Measurement: r})
			id = receipt.ID
			return err
		})
		return id, err
	}
	if _, err := create(Principal{p.Scope, "bot"}, &req); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	if _, err := create(p, &capacity.Request{Target: 10, After: 1, Seconds: 1801}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	id, err := create(p, &req)
	if err != nil {
		t.Fatal(err)
	}
	runCommand(t, s, p, id, Control{Action: "pause"})
	runCommand(t, s, p, id, Control{Action: "resume"})
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		m, _ := tx.Mission(id)
		_, err := tx.PlannedActivity(m)
		return err
	}); !errors.Is(err, ErrConflict) {
		t.Fatal("new generation accepted", err)
	}
	ordinary, err := create(p, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		m, _ := tx.Mission(ordinary)
		_, err := tx.PlannedActivity(m)
		return err
	}); !errors.Is(err, ErrMissing) {
		t.Fatal("backdated measurement", err)
	}
}

func TestPolicyPlanBindsHalfSecond(t *testing.T) {
	f, err := os.Open("../../web/public/private-policy.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	set, err := workset.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	s := database(t)
	p := seed(t, s)
	source := registerCorpus(t, s, p, set)
	profile := set.Manifest()
	in := NewMission{
		Mode: Evaluation, Binding: "test-profile", Evaluator: Digest([]byte("checker")), Snapshot: source,
		Goal: "Compare policy decisions", Measurement: &capacity.Request{Target: 1, After: 5, Seconds: 10},
		MatrixID: profile.Digest, EvaluationEngine: profile.Engine,
		MatrixLimits: workset.MatrixLimits{Cases: profile.Cases, JobSeconds: profile.JobSeconds, WorkerSeconds: (profile.Jobs + profile.Retries) * profile.JobSeconds},
	}
	var id string
	mustWrite(t, s, p, func(tx *Tx) error {
		disallowed := in
		disallowed.WaitForOwner = true
		if _, err := tx.Create(disallowed); !errors.Is(err, ErrInvalid) {
			return errors.New("owner hold cannot share a timed measurement")
		}
		r, err := tx.Create(in)
		id = r.ID
		return err
	})
	err = s.View(t.Context(), p, func(tx *Tx) error {
		m, err := tx.Mission(id)
		if err != nil {
			return err
		}
		const gap = int64(500 * time.Millisecond)
		if m.Measurement == nil || m.Measurement.MaxGapNS != gap {
			t.Fatal(m.Measurement)
		}
		for _, planned := range []bool{false, true} {
			w, err := tx.activityWindow(m, planned)
			if err != nil {
				return err
			}
			if w.MaxGapNS != gap || planned && w.Plan.ID != m.Measurement.ID {
				t.Fatal(w)
			}
		}
		// Commitments cannot be widened after admission.
		m.Measurement.MaxGapNS = time.Second.Nanoseconds()
		if _, err := tx.activityWindow(m, true); !errors.Is(err, ErrConflict) {
			t.Fatalf("wider gap: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
