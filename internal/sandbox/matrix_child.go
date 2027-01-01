package sandbox

import (
	"context"
	"errors"
	"io"
	"os"
	"runtime"
	"sync"
	"syscall"
	"time"

	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/workset"
	"github.com/tetratelabs/wazero"
)

// MatrixChild is an internal entry point of the same executable. It runs
// before the ordinary CLI reads a configuration or opens a database.
// Losing the worker's input pipe terminates the child even after SIGKILL.
func MatrixChild() error {
	for _, f := range []*os.File{os.Stdin, os.Stdout} {
		info, err := f.Stat()
		if err != nil || info.Mode()&os.ModeNamedPipe == 0 {
			return errEngine
		}
	}
	if lowerCheckerPriority() != nil {
		return errEngine
	}
	var start engineStart
	if readFrame(os.Stdin, &start) != nil || !childSlots(start.Engine, start.Slots, runtime.GOMAXPROCS(0)) || len(start.Digest) != 64 {
		return errEngine
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	engine := &Evaluator{digest: start.Digest, engine: start.Engine}
	switch start.Engine {
	case "":
		wasm, err := readBlock(os.Stdin, moduleLimit)
		if err != nil || core.Digest(wasm) != start.Digest {
			return errEngine
		}
		// Only share execution when a WASI process admits more jobs than
		// scheduling threads. The policy checker has a separate scheduler.
		engine.share = runtime.GOMAXPROCS(0) < start.Slots
		engine.runtime, engine.module, err = compileChecker(ctx, wasm, start.Digest, wazero.NewRuntimeConfig())
		if err != nil {
			return errEngine
		}
	case workset.PolicyEngine:
		expected, err := PolicyDigest()
		if err != nil || expected != start.Digest {
			return errEngine
		}
	default:
		return errEngine
	}
	if err := sendFrame(os.Stdout, start); err != nil {
		return err
	}
	// Exclusive child lifetime. No attempt is kept running after the input
	// pipe closes. The executable exits immediately when this loop returns.
	var state, writes sync.Mutex
	tasks := map[uint64]context.CancelFunc{}
	send := func(msg engineEvent) {
		writes.Lock()
		defer writes.Unlock()
		if err := sendFrame(os.Stdout, msg); err != nil {
			cancel()
			_ = os.Stdin.Close()
		}
	}
	for {
		var req engineCall
		if err := readFrame(os.Stdin, &req); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return errEngine
		}
		if req.ID == 0 || ctx.Err() != nil {
			return errEngine
		}
		state.Lock()
		if req.Input == nil {
			// A completion can cross its cancellation on the second pipe.
			if stop := tasks[req.ID]; stop != nil {
				stop()
			}
			state.Unlock()
			continue
		}
		if _, exists := tasks[req.ID]; exists || len(tasks) >= start.Slots {
			state.Unlock()
			return errEngine
		}
		call, stop := context.WithCancel(ctx)
		tasks[req.ID] = stop
		state.Unlock()
		go func() {
			defer stop()
			final := engine.compute(call, req, send)
			state.Lock()
			delete(tasks, req.ID)
			state.Unlock()
			send(final)
		}()
	}
}

func (e *Evaluator) compute(ctx context.Context, req engineCall, send func(engineEvent)) engineEvent {
	out := engineEvent{ID: req.ID, Kind: badPage}
	in := req.Input
	table, err := in.Matrix.Compile(in.Manifest)
	shard, ok := in.Manifest.Shard(in.Entry.Number)
	if e.engine != in.Manifest.Engine || err != nil || !ok || shard.Entry() != in.Entry || in.Source.Validate() != nil || in.Source.Hash() != in.Manifest.Program {
		return out
	}
	start := time.Now()
	passed, timing, err := e.walk(ctx, in.Source, table, in.Entry, in.Manifest.JobSeconds, func(n int) {
		send(engineEvent{ID: req.ID, Kind: pageDone, Count: n})
	}, func(window, page error) {
		switch {
		case window == context.Canceled && page == context.Canceled:
			out.Kind = cancelledJob
		case window == context.DeadlineExceeded:
			out.Kind = expiredJob
		case errors.Is(page, errPageTimeout):
			out.Kind = expiredPage
		}
	})
	if err == nil {
		proof := timing.Export(start, time.Now())
		out.Kind = doneGrading
		out.Count = passed
		out.Timing = &proof
	}
	return out
}

func lowerCheckerPriority() error {
	const niceness = 10
	// Never try to raise priority when the worker already inherited a
	// stricter limit. The raw Linux syscall reports 20 - nice while
	// Darwin's libc returns the nice value directly.
	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		current, err := syscall.Getpriority(syscall.PRIO_PROCESS, 0)
		if err != nil {
			return err
		}
		if runtime.GOOS == "linux" {
			current = 20 - current
		}
		if current >= niceness {
			return nil
		}
	}
	return syscall.Setpriority(syscall.PRIO_PROCESS, 0, niceness)
}
