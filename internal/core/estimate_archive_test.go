package core

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/workset"
)

const rateArchive = "../../docs/results/private-read-choice-window/"

func recordedRateFile(t *testing.T, name, want string) []byte {
	t.Helper()
	raw, err := os.ReadFile(rateArchive + name)
	if err != nil {
		t.Fatal(err)
	}
	if Digest(raw) != want {
		t.Fatal("unexpected capture", name)
	}
	return raw
}

// Inspect only the final acceptance time of each original tool assignment.
// The separate policy audit validates every trial, probe and activity span.
func endOfChecks(t *testing.T) (time.Time, time.Time, int, int) {
	t.Helper()
	b := recordedRateFile(t, "planned.ndjson.gz", "9b13ca5567afabc60480953df7cf2d4ef68af2017866883b0689858a20fdcad3")
	reader, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	scan := bufio.NewScanner(reader)
	scan.Buffer(make([]byte, 0, 65536), 2<<20)
	var h struct {
		Plan struct {
			Created      time.Time
			AfterSeconds int
		}
		Final workset.Tally
	}
	if !scan.Scan() || json.Unmarshal(scan.Bytes(), &h) != nil || h.Plan.Created.IsZero() || h.Final.Jobs != 33600 || h.Final.Cases != 48_547_233_792 {
		t.Fatal("unexpected measurement")
	}
	last := int64(0)
	jobs := 0
	for scan.Scan() {
		var row struct {
			Job      *struct{ Number int }
			Attempts []struct{ UntilNs int64 }
		}
		if err := json.Unmarshal(scan.Bytes(), &row); err != nil {
			t.Fatal(err)
		}
		if row.Job == nil {
			continue
		}
		if len(row.Attempts) != 1 {
			t.Fatal("requires a run without retries", row.Job.Number)
		}
		jobs++
		last = max(last, row.Attempts[0].UntilNs)
	}
	if err := scan.Err(); err != nil {
		t.Fatal(err)
	}
	if jobs != h.Final.Jobs || last <= 0 {
		t.Fatal("missing tool assignments")
	}
	return h.Plan.Created, h.Plan.Created.Add(time.Duration(h.Plan.AfterSeconds)*time.Second + time.Duration(last)), h.Final.Jobs, h.Final.Cases
}

// Chronological replay. The recorded end of the last assignment, the
// subject of the comparison, never enters the estimator.
func TestRemainingArchivedReadings(t *testing.T) {
	created, end, jobs, total := endOfChecks(t)
	var points []struct {
		Created, At, LastPage                                                      time.Time
		State                                                                      string
		Generation, Revision, Slots, Retries, Total, Jobs, Provisional, InProgress int
		Grades                                                                     workset.Tally
	}
	if err := json.Unmarshal(recordedRateFile(t, "checkpoints.json", "7f0a004593d4e204df2163707e8d5a3803a2463f684d3afcab1d76402b1eecdb"), &points); err != nil {
		t.Fatal(err)
	}
	var prior recordedAnswer
	evaluated := 0
	var longErr, shortErr float64
	differences, suppressed := 0, 0
	for i, p := range points {
		if !p.Created.Equal(created) || !p.At.After(prior.At) || p.Jobs != jobs || p.Total != total || p.Retries != 0 || p.Grades.Passed != p.Grades.Cases ||
			p.Grades.Jobs+p.InProgress > jobs || p.Grades.Cases+p.Provisional > total || p.State != "running" || p.Generation != 1 || p.Revision != 1 ||
			!p.At.Before(end) || (p.Provisional > 0) != (p.InProgress > 0) {
			t.Fatalf("unexpected reading %d", i)
		}
		m := Mission{ID: "replay", State: p.State, Generation: p.Generation, Revision: p.Revision, Slots: p.Slots, Mode: Evaluation,
			Corpus: &workset.Profile{Manifest: workset.Manifest{Matrix: Digest([]byte("matrix")), JobSeconds: 3600, Jobs: jobs, Cases: total}}}
		r := reading{State: p.State, Generation: p.Generation, Slots: p.Slots, Grades: p.Grades, Retries: p.Retries, Provisional: p.Provisional, LastPage: p.LastPage}
		r.FirstReport = firstReport(m, prior, r, p.At)
		message := checkTime(m, prior, r, p.At)
		latest := r
		latest.FirstReport = nil
		other := checkTime(m, prior, latest, p.At)

		if strings.Contains(other, "checking would take") || strings.Contains(other, "ungraded job count fell") {
			if r.FirstReport == nil {
				t.Fatalf("missing initial observation %d", i)
			}
			forecast := func(from time.Time, cases int) float64 {
				return float64(p.Total-r.reported()) * p.At.Sub(from).Seconds() / float64(r.reported()-cases)
			}
			long := forecast(r.FirstReport.At, r.FirstReport.Cases)
			short := forecast(prior.At, prior.Checkpoint.reported())
			tail := jobs-p.Grades.Jobs < p.Slots && p.Grades.Jobs > prior.Checkpoint.Grades.Jobs
			check := func(raw string, seconds float64) {
				if tail && seconds < 120 {
					if !strings.Contains(raw, "ungraded job count fell") || strings.Contains(raw, "checking would take") {
						t.Fatal("expected progress only", i, raw)
					}
				} else if !strings.Contains(raw, "checking would take "+checkSpan(seconds)+" more.") {
					t.Fatal("wrong projection", i, raw)
				}
			}
			check(message, long)
			check(other, short)
			distinct := math.Abs(long-short) >= 60 && math.Max(long, short) >= 1.2*math.Min(long, short)
			hidden := tail && long < 120
			if strings.Contains(message, "alone suggest") != (distinct && !hidden) {
				t.Fatal("missing or extra alternate", i, message)
			}
			if hidden {
				suppressed++
			}
			if distinct {
				differences++
			}
			actual := end.Sub(p.At).Seconds()
			longErr += math.Abs(long - actual)
			shortErr += math.Abs(short - actual)
			evaluated++
			t.Logf("at +%.1fs, %d cases · longer %.1fs · latest %.1fs · actual %.1fs", p.At.Sub(created).Seconds(), r.reported(), long, short, actual)
		} else if strings.Contains(message, "checking would take") {
			t.Fatal("unpaired forecast", i)
		}
		prior = recordedAnswer{Message: Message{ID: fmt.Sprint(i + 1), Mission: m.ID, At: p.At, Revision: m.Revision}, Checkpoint: r}
	}
	if evaluated != 22 || differences != 6 {
		t.Fatal("changed comparisons", evaluated, differences)
	}
	t.Logf("%d projections for one run · %d with differing rates · %d final countdowns withheld · final tool job +%.3fs · mean absolute error %.1fs using longer history and %.1fs using the latest interval", evaluated, differences, suppressed, end.Sub(created).Seconds(), longErr/float64(evaluated), shortErr/float64(evaluated))
}
