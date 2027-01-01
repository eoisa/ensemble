package capacity

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/workset"
)

func TestCorpusRecount(t *testing.T) {
	var b bytes.Buffer
	if err := workset.Example(&b, 2, 2); err != nil {
		t.Fatal(err)
	}
	set, err := workset.Parse(&b)
	if err != nil {
		t.Fatal(err)
	}
	w := Window{Owner: Owner{"customer", "workspace", "sponsor", "mission"}, Target: 2, DurationNS: second, MaxGapNS: second, Assignments: 3,
		Corpus: workset.Profile{Manifest: set.Manifest(), Checker: strings.Repeat("c", 64)}, Final: workset.Tally{Jobs: 2, Passing: 1, Cases: 4, Passed: 3}}
	w.Plan, err = DeclareWork(w.Owner, Request{Target: 2, Seconds: 1}, time.Now(), 1, 1, strings.Repeat("a", 64), time.Second, w.Commitment())
	if err != nil {
		t.Fatal(err)
	}
	run := func(header Window, change func([]Assignment), docs *workset.Prepared, plan string) (Summary, error) {
		data := []Assignment{}
		for i, name := range []string{"worker-a", "worker-b", "lead"} {
			a := Assignment{Owner: w.Owner, ID: name, PlanID: w.Plan.ID}
			if e, ok := set.Entry(i + 1); ok {
				k := i + 1
				zero := int64(0)
				a.Job = &Evaluation{Entry: e, Generation: 1, Attempt: "attempt-" + name, Passed: &k}
				a.Attempts = []Attempt{{Worker: name, Role: "worker", Generation: 1, UntilNS: second, Spans: []Span{{Evidence: "test_progress", EndNS: second, MaxGapNS: &zero, UncertaintyNS: &zero}}}}
			}
			data = append(data, a)
		}
		if change != nil {
			change(data)
		}
		var stream bytes.Buffer
		enc := json.NewEncoder(&stream)
		if err := enc.Encode(header); err != nil {
			t.Fatal(err)
		}
		for _, a := range data {
			if err := enc.Encode(a); err != nil {
				t.Fatal(err)
			}
		}
		plain, err := RecountAgainst(bytes.NewReader(stream.Bytes()), true, docs, plan)
		if err != nil {
			return Summary{}, err
		}
		if plain.Limits != nil {
			t.Fatal("ordinary trace includes optional timeline analysis")
		}
		timed, err := RecountTimeline(&stream, docs, plan)
		if err == nil && (timed.Minimum != plain.Minimum || timed.BelowNS != plain.BelowNS || timed.Average != plain.Average) {
			t.Fatal("timeline changed the result")
		}
		return timed, err
	}
	result, err := run(w, nil, set, w.Plan.ID)
	if err != nil || !result.MeetsOverlap || result.Population != 2 || result.Coverage == nil || !result.Coverage.Complete || result.Coverage.Finished != w.Final {
		t.Fatal(err, result)
	}
	if result.Limits != nil {
		t.Fatal("no shortfall")
	}
	result, err = run(w, func(a []Assignment) {
		v := &a[1].Attempts[0]
		v.GrantedNS = 30
		v.UntilNS = second - 110
		v.Spans[0].StartNS = 65
		v.Spans[0].EndNS = second - 140
		margin := int64(5)
		v.Spans[0].UncertaintyNS = &margin
	}, set, w.Plan.ID)
	if err != nil || result.Limits == nil || *result.Limits != (ShortfallLimits{JobsNS: 110, GrantsNS: 30, ProgressNS: 75}) || result.BelowNS != 215 {
		t.Fatal(result, err)
	}
	result, err = run(w, func(a []Assignment) { a[0].Attempts = nil }, set, w.Plan.ID)
	if err != nil || !result.Coverage.Complete || result.Limits != nil {
		t.Fatal("explained missing grant", result, err)
	}
	for _, change := range []func([]Assignment){
		func(a []Assignment) { a[0].Job.Number = 2 },
		func(a []Assignment) { a[0].Job.Digest = a[1].Job.Digest },
		func(a []Assignment) { a[0].Job.Digest = strings.Repeat("a", 64) },
		func(a []Assignment) { a[1].Job.Attempt = a[0].Job.Attempt },
		func(a []Assignment) { a[1].Job.Generation++ },
		func(a []Assignment) { a[0].Job.Passed = nil },
		func(a []Assignment) { *a[1].Job.Passed = 1 },
		func(a []Assignment) { a[2].Attempts = a[0].Attempts },
		func(a []Assignment) { a[1].Attempts[0].Worker = a[0].ID },
		func(a []Assignment) { a[0].Attempts[0].Spans[0].Evidence = "stream_output" },
		func(a []Assignment) { a[0].Job = nil; a[0].Attempts = nil },
	} {
		if _, err := run(w, change, set, w.Plan.ID); err == nil {
			t.Fatal("corrupt trace accepted")
		}
	}
	if _, err := run(w, nil, set, strings.Repeat("a", 64)); err == nil {
		t.Fatal("plan mismatch accepted")
	}
	changed := w
	changed.Corpus.Checker = strings.Repeat("d", 64)
	if _, err := run(changed, nil, set, w.Plan.ID); err == nil {
		t.Fatal("profile replacement")
	}
	partial := w
	partial.Final = workset.Tally{}
	result, err = run(partial, func(a []Assignment) { a[0].Attempts = nil; a[1].Job = nil; a[1].Attempts = nil }, set, w.Plan.ID)
	if err != nil || result.Population != 0 || result.Limits != nil || result.Coverage.Complete || result.Coverage.Finished.Jobs != 1 || result.Coverage.Assigned != 1 {
		t.Fatal(result, err)
	}
}
