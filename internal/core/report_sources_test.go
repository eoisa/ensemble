package core

import (
	"errors"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/project"
)

func TestBoundMeasurementReport(t *testing.T) {
	db := database(t)
	d := deployment()
	rate := Quote{Account: "one", Provider: "openai/approved", MaxCost: 50, RequestsPerMinute: 100, TokensPerMinute: 10000, Tokens: 32, Concurrent: 20}
	d.Prices = map[string]Quote{"lead": rate}
	s := install(t, db, d, false)
	p := Principal{d.Scope, "admin"}
	price := func(Scope, Mission, Task) (Quote, error) { return rate, nil }
	var id string
	mustWrite(t, s, p, func(tx *Tx) error {
		src, err := tx.ImportSubmission(project.Submission{Snapshot: project.Snapshot{Name: "Signup data", Files: map[string]string{"summary.md": "First access."}},
			Measurements: []project.Measurement{{Name: "Signup rate", Group: "source", Successes: "events", Trials: "visits", CSV: "source,events,visits\nSearch,8,10\nReferral,3,10\n"}}})
		if err != nil {
			return err
		}
		m, err := tx.Create(NewMission{Mode: Connected, Snapshot: src.ID, Binding: d.Binding, Goal: "Compare the groups", Deliverable: "report", Budget: 500})
		id = m.ID
		return err
	})
	next := func() Job {
		t.Helper()
		j, err := s.Claim(t.Context(), p.Scope, price)
		if err != nil || len(j.Artifacts) != 1 {
			t.Fatal(err, len(j.Artifacts))
		}
		j.Request = billingRequest()
		j.Request.Bytes = 2048
		return j
	}
	j := next()
	a := j.Artifacts[0]
	full, ok := a.MeasurementIn(a.Body)
	if !ok {
		t.Fatal("missing server table")
	}
	reject := func(parts ...MeasurementInput) {
		t.Helper()
		j.Request.Measurements = parts
		if _, err := s.CheckIn(t.Context(), []Job{j}); !errors.Is(err, ErrInvalid) {
			t.Fatal("approved invalid measurement", err, parts)
		}
	}
	reject(full, full)
	for _, f := range []func(*MeasurementInput){
		func(p *MeasurementInput) { p.Artifact = ID("artifact") },
		func(p *MeasurementInput) { p.Bytes-- },
		func(p *MeasurementInput) { p.Digest = Digest([]byte("fabricated")) },
		func(p *MeasurementInput) { p.Ranked = true },
		func(p *MeasurementInput) { p.Turn = 1 },
	} {
		c := full
		f(&c)
		reject(c)
	}
	j.Request.Bytes = full.Bytes - 1
	reject(full)
	j.Request.Bytes = 2048
	send := func(a Action, parts ...MeasurementInput) {
		t.Helper()
		j.Request.Measurements = parts
		if _, err := s.CheckIn(t.Context(), []Job{j}); err != nil {
			t.Fatal("approval", err)
		}
		complete(t, s, j, a, 1)
	}
	// Although the job and exposure carry an artifact, the final request
	// omitted it. No report may borrow work from a prior model turn.
	send(Action{Kind: "note", Text: "I have looked at the measured groups.", Assumption: &Assumption{
		Premise:     "The sign-up sources may attract different visitors.",
		Alternative: "The two sources may have different measurement coverage.",
		Check:       "Compare event coverage for each source.",
	}}, full)
	basis := inspect(t, s, p, id).WorkingAssumption
	if basis == nil || len(basis.Evidence) != 1 || basis.Evidence[0] != a.ID || !strings.Contains(basis.ObservationNote, "cannot establish cause") {
		t.Fatal("missing connected measurement in the plan", basis)
	}
	j = next()
	send(Action{Kind: "deliver", Text: "Unsupported conclusion."})
	d1 := inspect(t, s, p, id)
	if d1.Mission.State != "running" || d1.Mission.Result != "" || d1.Mission.Spent != 2 {
		t.Fatal("missing evidence delivered", d1.Mission)
	}
	j = next()
	send(Action{Kind: "evidence", Artifact: a.ID})
	j = next()
	if len(j.Task.Reads) != 1 {
		t.Fatal("missing read")
	}
	full.Turn = j.Task.Reads[0].Turn
	send(Action{Kind: "deliver", Text: "Follow up with referrals."}, full)
	summary := inspect(t, s, p, id)
	report := summary.Mission.Result
	last := summary.Messages[len(summary.Messages)-1]
	if summary.Mission.State != "delivered" || summary.Mission.Spent != 4 || len(summary.Effects) != 0 || len(last.Evidence) != 1 || last.Evidence[0] != a.ID ||
		!strings.HasPrefix(report, "Measured on workspace data\n"+a.RankedMeasurement()) || !strings.HasSuffix(report, "Follow up with referrals.") || strings.Contains(report, "Unsupported conclusion") {
		t.Fatal(report, last)
	}
}
