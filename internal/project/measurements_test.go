package project

import (
	"encoding/json"
	"fmt"
	"math/big"
	"math/rand/v2"
	"strings"
	"testing"
)

func sampleMeasurement() Measurement {
	return Measurement{Name: "Conversion", Group: "channel", Successes: "events", Trials: "visits", CSV: "channel,period,events,visits\r\nSearch,early,8,10\r\nPartners,early,63,90\r\nDirect,early,26,40\r\nSearch,late,36,90\r\nPartners,late,4,10\r\nDirect,late,32,60\r\n"}
}

func TestMeasurementPooledCounts(t *testing.T) {
	m := sampleMeasurement()
	b, err := m.calculate()
	if err != nil {
		t.Fatal(err)
	}
	if b.Selected != 6 || b.Rows != 6 || len(b.Rates) != 3 || b.Rates[0] != (Rate{"Partners", 1, 2, 67, 100, "67.00%"}) ||
		b.Rates[2] != (Rate{"Search", 3, 2, 44, 100, "44.00%"}) || !strings.Contains(b.Summary(), "#2 Direct · 58/100 = 58.00%") {
		t.Fatal(b)
	}
	m.Filter = &Filter{"period", "early"}
	early, err := m.calculate()
	if err != nil || b.Digest != early.Digest || early.Rows != 6 || early.Selected != 3 || early.Rates[0].Group != "Search" || early.Rates[0].Percent != "80.00%" ||
		!strings.Contains(early.Summary(), "where period = early") {
		t.Fatal(err, early)
	}
	m.Filter = nil
	m.CSV = "channel,events,visits\nZulu,1,2\nAlpha,2,4\nOmega,4499999999999999,9000000000000000\n"
	b, err = m.calculate()
	if err != nil || b.Rates[0].Group != "Alpha" || b.Rates[0].Rank != 1 || b.Rates[1].Rank != 1 || b.Rates[2].Rank != 3 || b.Rates[2].Percent != "50.00%" {
		t.Fatal(err, b)
	}
}

func TestMeasurementIntegerOrder(t *testing.T) {
	rng := rand.New(rand.NewPCG(11, 7))
	for range 5000 {
		one := func() (Rate, *big.Rat) {
			n := rng.Uint64N(maxCount) + 1
			k := rng.Uint64N(n + 1)
			return Rate{Trials: n, Successes: k}, big.NewRat(int64(k), int64(n))
		}
		a, ra := one()
		b, rb := one()
		if rateOrder(a, b) != rb.Cmp(ra) {
			t.Fatal(a, b)
		}
		expected := ra.Mul(ra, big.NewRat(100, 1)).FloatString(2) + "%"
		if percentage(a.Successes, a.Trials) != expected {
			t.Fatal(a, expected)
		}
	}
	if percentage(1, 32) != "3.13%" || percentage(maxCount, maxCount) != "100.00%" {
		t.Fatal("rounding")
	}
}

func TestMeasurementInvalidInputs(t *testing.T) {
	m := sampleMeasurement()
	m.Filter = &Filter{"period", "late"}
	bad := []string{"", "channel,events,period,visits\n", "channel,events,Period,period,visits\nA,1,X,late,2",
		"channel,period,events,visits\nA,early,2,1\nA,late,2,2",
		"channel,period,events,visits\nA,late,0,0",
		"channel,period,events,visits\nA,late,-1,2",
		"channel,period,events,visits\nA,late,1.0,2",
		"channel,period,events,visits\nA,late, 1,2",
		"channel,period,events,visits\nA,late,1,",
		"channel,period,events,visits\nA,late,1",
		"channel,period,events,visits\nA,late,1,9000000000000000\nA,late,1,2",
		"channel,period,events,visits\n=bad(),late,1,2",
		"channel,period,events,visits\n\"A\nB\",late,1,2",
		"channel,period,events,visits\nA,early,1,2",
		"channel,period,events,visits\nA,late,1,18446744073709551616",
		"channel,period,events,visits\nA,late,1,2\nB,late,4,8,\x00",
		strings.Repeat("x", 256<<10+1)}
	many := "channel,period,events,visits\n"
	for i := range 13 {
		many += fmt.Sprintf("N%d,late,1,2\n", i)
	}
	for i, csv := range append(bad, many) {
		m.CSV = csv
		if _, err := m.calculate(); err == nil {
			t.Fatalf("invalid input %d", i)
		}
	}
	snap := Snapshot{Name: "Example", Files: map[string]string{"summary.md": "hello"}}
	m = sampleMeasurement()
	s := Submission{Snapshot: snap, Measurements: []Measurement{m, m}}
	if _, err := s.Prepare(); err == nil {
		t.Fatal("duplicate name")
	}
	m.Filter = &Filter{Column: m.Trials, Equals: "10"}
	if _, err := m.calculate(); err == nil {
		t.Fatal("reused column")
	}
	m = sampleMeasurement()
	m.Successes = "missing"
	if _, err := m.calculate(); err == nil {
		t.Fatal("missing column")
	}
	m = sampleMeasurement()
	m.Group = m.Trials
	if _, err := m.calculate(); err == nil {
		t.Fatal("duplicate fields")
	}
}

func TestMeasurementNeverEmbedsCSV(t *testing.T) {
	m := sampleMeasurement()
	m.CSV = "channel,note,events,visits\nDirect,RAW_SENTINEL,1,2\n"
	b, err := m.calculate()
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(b)
	if strings.Contains(string(encoded), "RAW_SENTINEL") || strings.Contains(b.Summary(), "RAW_SENTINEL") {
		t.Fatal("raw data disclosed")
	}
}
