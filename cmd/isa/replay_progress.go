package main

import (
	"context"
	"encoding/json"
	"io"
	"sync"
	"time"

	"github.com/eoisa/isa-harness/internal/observed"
)

// Offline counters are diagnostics. They neither amend the source trace nor
// earn overlap credit. At most one unfinished job per replay slot is held.
type replayProgress struct {
	mu                sync.Mutex
	jobs, cases       int
	checked, compared int
	pages             map[int]func() int
	write             *json.Encoder
	stop              chan struct{}
	stopped           chan struct{}
}

type replayUpdate struct {
	Phase      string      `json:"phase"`
	Jobs       int         `json:"jobs"`
	Cases      int         `json:"cases"`
	Compared   int         `json:"comparedJobs"`
	Checked    int         `json:"comparedCases"`
	Unfinished map[int]int `json:"unfinished"`
}

func startReplayProgress(output io.Writer, jobs, cases int) *replayProgress {
	p := &replayProgress{jobs: jobs, cases: cases, pages: map[int]func() int{}, write: json.NewEncoder(output), stop: make(chan struct{}), stopped: make(chan struct{})}
	p.emit("started")
	go func() {
		defer close(p.stopped)
		tick := time.NewTicker(30 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-p.stop:
				return
			case <-tick.C:
				p.emit("running")
			}
		}
	}()
	return p
}

func (p *replayProgress) begin(ctx context.Context, n int) context.Context {
	if p == nil {
		return ctx
	}
	child, read := observed.TrackPages(ctx)
	p.mu.Lock()
	p.pages[n] = read
	p.mu.Unlock()
	return child
}

func (p *replayProgress) match(n, count int) {
	if p == nil {
		return
	}
	p.mu.Lock()
	delete(p.pages, n)
	p.checked += count
	p.compared++
	p.mu.Unlock()
}

func (p *replayProgress) finish(err error) {
	if p == nil {
		return
	}
	close(p.stop)
	<-p.stopped
	if err != nil {
		p.emit("failed")
		return
	}
	p.emit("compared")
}

func (p *replayProgress) emit(phase string) {
	p.mu.Lock()
	update := replayUpdate{Phase: phase, Jobs: p.jobs, Cases: p.cases, Compared: p.compared, Checked: p.checked, Unfinished: map[int]int{}}
	for n, read := range p.pages {
		update.Unfinished[n] = read()
	}
	p.mu.Unlock()
	// A diagnostic output failure cannot make a comparison succeed.
	_ = p.write.Encode(update)
}
