package observed

import (
	"testing"
	"time"
)

func TestMatrixObservation(t *testing.T) {
	start := time.Now()
	sample := func(after time.Duration) Sample {
		when := start.Add(after)
		return Bracket(when, when, when)
	}
	var full Capture
	for n := range 3600 {
		if n == 222 {
			continue
		}
		var page Capture
		for i := range 4 {
			page.Output(start.Add(time.Duration(n)*time.Second + time.Duration(i)*time.Second/4))
		}
		full.AppendSuite(page)
	}
	if full.Project(start, sample(0), sample(time.Hour)) != nil {
		t.Fatal("extended ordinary timing")
	}
	spans := full.ProjectMatrix(start, sample(0), sample(time.Hour))
	if len(spans) != 2 || *spans[0].MaxGapNS != int64(time.Second/4) || *spans[1].UncertaintyNS < int64(361*time.Millisecond) || spans[0].EndNS != int64(222*time.Second-time.Second/4) || spans[1].StartNS != int64(223*time.Second) {
		t.Fatalf("joined across an idle gap: %+v", spans)
	}
	if full.ProjectMatrix(start, sample(0), sample(62*time.Minute)) != nil {
		t.Fatal("accepted overlong job")
	}
	skew := sample(time.Hour)
	skew.database = skew.database.Add(time.Second)
	if full.ProjectMatrix(start, sample(0), skew) != nil {
		t.Fatal("accepted inconsistent clocks")
	}
	var first, second, invalid Capture
	first.Output(start)
	first.Output(start.Add(time.Second))
	second.Output(start.Add(time.Second / 2))
	invalid.AppendSuite(first)
	invalid.AppendSuite(second)
	invalid.AppendSuite(first)
	if !invalid.Empty() {
		t.Fatal("clock reversal retained credit")
	}
	first.AppendSuite(Capture{})
	if !first.Empty() {
		t.Fatal("counted missing page")
	}
	var sparse Capture
	for i := range maxSegments + 1 {
		var page Capture
		page.Output(start.Add(time.Duration(i) * time.Second * 2))
		sparse.AppendSuite(page)
	}
	if !sparse.Empty() {
		t.Fatal("unbounded segments")
	}
}
