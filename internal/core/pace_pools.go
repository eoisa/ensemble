package core

import (
	"cmp"
	"regexp"
	"slices"
	"time"
)

// PoolTiming is available on request to the same roles who may inspect
// executor tags. It has no bearing on the activity ledger or scheduling.
type PoolTiming struct {
	Count    int           `json:"count"`
	Expiring int           `json:"expiring"`
	Seconds  int           `json:"seconds"`
	Rows     []PoolReading `json:"rows"`
	Other    *PoolReading  `json:"other,omitempty"`
}
type PoolReading struct {
	Tag            string `json:"tag,omitempty"`
	Unexpired      int    `json:"unexpired"`
	Expired        int    `json:"expired"`
	Expiring       int    `json:"expiring"`
	FirstDueMillis *int64 `json:"firstDueMillis,omitempty"`
	NoPage         int    `json:"noPage"`
	Assessed       int    `json:"assessed"`
	Behind         int    `json:"behind"`
	Median         *int   `json:"p50,omitempty"`
}

const shownPools = 32
const expiringIn = Lease / 3

var timingTag = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")

type poolSample struct {
	paceSample
	tag      string
	expiring int
	firstDue time.Duration
}

type poolSamples map[string]*poolSample

func (rows poolSamples) add(tag string, all MatrixPace, issued, expiry time.Time, count, partial int) error {
	if tag == "" {
		tag = "legacy"
	} else if tag != "shared" && !timingTag.MatchString(tag) {
		return ErrConflict
	}
	p := rows[tag]
	if p == nil {
		p = &poolSample{tag: tag}
		p.At, p.JobSeconds = all.At, all.JobSeconds
		rows[tag] = p
	}
	if err := p.add(issued, expiry, count, partial); err != nil {
		return err
	}
	if left := expiry.Sub(all.At); left > 0 && left <= expiringIn {
		p.addDue(1, left)
	}
	return nil
}

// Keep the full interval until after combining the unnamed pools. Zero
// milliseconds can mean a real sub-millisecond lead at the database snapshot.
func (p *poolSample) addDue(count int, first time.Duration) {
	p.expiring += count
	if first > 0 && (p.firstDue == 0 || first < p.firstDue) {
		p.firstDue = first
	}
}

func (p *poolSample) reading() PoolReading {
	r := PoolReading{Tag: p.tag, Unexpired: p.Unexpired, Expired: p.Expired, Expiring: p.expiring, NoPage: p.NoPage, Assessed: p.Assessed, Behind: p.Behind}
	if p.firstDue > 0 {
		ms := p.firstDue.Milliseconds()
		r.FirstDueMillis = &ms
	}
	if n := len(p.fractions); n != 0 {
		slices.Sort(p.fractions)
		v := p.fractions[(n-1)/2]
		r.Median = &v
	}
	return r
}

func (rows poolSamples) finish() *PoolTiming {
	ranked := make([]*poolSample, 0, len(rows))
	result := &PoolTiming{Count: len(rows), Seconds: int(expiringIn / time.Second), Rows: []PoolReading{}}
	for _, p := range rows {
		result.Expiring += p.expiring
		ranked = append(ranked, p)
	}
	slices.SortFunc(ranked, func(a, b *poolSample) int {
		return cmp.Or(cmp.Compare(b.Expired, a.Expired), cmp.Compare(b.expiring, a.expiring), cmp.Compare(b.Behind, a.Behind), cmp.Compare(a.tag, b.tag))
	})
	var rest poolSample
	for i, p := range ranked {
		if i < shownPools {
			result.Rows = append(result.Rows, p.reading())
			continue
		}
		rest.Unexpired += p.Unexpired
		rest.Expired += p.Expired
		rest.addDue(p.expiring, p.firstDue)
		rest.NoPage += p.NoPage
		rest.Assessed += p.Assessed
		rest.Behind += p.Behind
		rest.fractions = append(rest.fractions, p.fractions...)
	}
	if len(rows) > shownPools {
		r := rest.reading()
		result.Other = &r
	}
	return result
}
