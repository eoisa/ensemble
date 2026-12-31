package sandbox

import (
	"context"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"sync"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/observed"
	"github.com/eoisa/isa-harness/internal/workset"
)

const MatrixPipeArgument = "matrix-worker-pipe-v1"

type pendingMatrix struct {
	policy bool
	ctx    context.Context
	sent   time.Time
	entry  workset.Entry
	pages  int
	last   int
	end    chan engineAnswer
}
type engineAnswer struct {
	passed int
	timing observed.Capture
	err    error
}
type matrixProcess struct {
	mu       sync.Mutex
	calls    map[uint64]*pendingMatrix
	serial   uint64
	cmd      *exec.Cmd
	slots    int
	input    io.WriteCloser
	output   io.ReadCloser
	write    chan engineCall
	stopOnce sync.Once
	stopped  chan struct{}
	reaped   chan struct{}
}

// startChild runs only during initialization, before the worker is ready.
func childSlots(engine string, slots, threads int) bool {
	return slots >= 1 && (slots <= core.MaxPoolSlots || engine == workset.PolicyEngine && threads == 1 && slots <= core.MaxPolicySlots)
}

func (e *Evaluator) startChild(ctx context.Context, wasm []byte, parallelism, slots int) error {
	if parallelism < 1 || parallelism > 512 || !childSlots(e.engine, slots, parallelism) {
		return errEngine
	}
	exe, err := os.Executable()
	if err != nil {
		return errEngine
	}
	cmd := exec.Command(exe, MatrixPipeArgument)
	cmd.Env = []string{"GOMAXPROCS=" + strconv.Itoa(parallelism)}
	cmd.Dir = "/"
	p := &matrixProcess{cmd: cmd, slots: slots, write: make(chan engineCall), stopped: make(chan struct{}), reaped: make(chan struct{}), calls: map[uint64]*pendingMatrix{}}
	if p.input, err = cmd.StdinPipe(); err != nil {
		return errEngine
	}
	if p.output, err = cmd.StdoutPipe(); err != nil {
		_ = p.input.Close()
		return errEngine
	}
	if startCheckerProcess(cmd) != nil {
		return errEngine
	}
	start := engineStart{e.engine, e.digest, slots}
	ready := make(chan bool, 1)
	go func() {
		var reply engineStart
		ready <- (sendFrame(p.input, start) == nil && (e.engine == workset.PolicyEngine || writeBlock(p.input, wasm, moduleLimit) == nil) && readFrame(p.output, &reply) == nil && reply == start)
	}()
	limit, stop := context.WithTimeout(ctx, 60*time.Second)
	defer stop()
	select {
	case <-limit.Done():
		p.stop()
		<-ready
	case ok := <-ready:
		if ok && limit.Err() == nil {
			e.process = p
			go p.readLoop()
			go p.writeLoop()
			return nil
		}
	}
	p.stop()
	_ = cmd.Wait()
	return errEngine
}

func (e *Evaluator) MatrixReady() bool {
	if e.process == nil {
		return true
	}
	select {
	case <-e.process.stopped:
		return false
	default:
		return true
	}
}
func (p *matrixProcess) stop() {
	p.stopOnce.Do(func() {
		close(p.stopped)
		p.mu.Lock()
		clear(p.calls)
		p.mu.Unlock()
		_ = p.cmd.Process.Kill()
		_ = p.input.Close()
		_ = p.output.Close()
	})
}
func (p *matrixProcess) close() {
	p.stop()
	<-p.reaped
}
func (p *matrixProcess) writeLoop() {
	for {
		select {
		case <-p.stopped:
			return
		case req := <-p.write:
			if sendFrame(p.input, req) != nil {
				p.stop()
				return
			}
		}
	}
}
func (p *matrixProcess) readLoop() {
	defer func() { p.stop(); _ = p.cmd.Wait(); close(p.reaped) }()
	for {
		var msg engineEvent
		if readFrame(p.output, &msg) != nil {
			return
		}
		p.mu.Lock()
		call := p.calls[msg.ID]
		if call == nil || !call.observe(msg, time.Now()) {
			p.mu.Unlock()
			return
		}
		if msg.Kind != pageDone {
			delete(p.calls, msg.ID)
		}
		p.mu.Unlock()
	}
}

// Require all and only the expected page boundaries, in order. A lost
// frame or impossible timing invalidates the process and every pending job.
func (q *pendingMatrix) observe(msg engineEvent, at time.Time) bool {
	pages := (q.entry.Count + 95) / 96
	if pages == 0 || (msg.Timing != nil) != (msg.Kind == doneGrading) {
		return false
	}
	if msg.Kind == pageDone {
		if !q.entry.PageBoundary(msg.Count) || msg.Count != (q.pages+1)*q.entry.Count/pages {
			return false
		}
		q.last = msg.Count
		q.pages++
		if q.ctx.Err() == nil {
			observed.PageComplete(q.ctx, q.last)
		}
		return true
	}
	var result engineAnswer
	if msg.Kind == doneGrading {
		if q.pages != pages-1 || msg.Count < 0 || msg.Count > q.entry.Count {
			return false
		}
		result.passed = msg.Count
		if q.policy {
			result.timing = msg.Timing.ReceivePolicy(q.sent, at)
		} else {
			result.timing = msg.Timing.Receive(q.sent, at)
		}
		if result.timing.Empty() {
			return false
		}
		if q.ctx.Err() != nil {
			result = engineAnswer{err: matrixFailure(context.Cause(q.ctx), q.ctx.Err(), nil, q.last, q.entry.Count)}
		}
	} else {
		if msg.Count != 0 {
			return false
		}
		var window, page error
		switch msg.Kind {
		case cancelledJob:
			if q.ctx.Err() == nil {
				return false
			}
			window, page = context.Canceled, context.Canceled
		case badPage:
			page = errEngine
		case expiredPage:
			page = errPageTimeout
		case expiredJob:
			window = context.DeadlineExceeded
		default:
			return false
		}
		result.err = matrixFailure(context.Cause(q.ctx), window, page, q.last, q.entry.Count)
	}
	q.end <- result
	return true
}

func (p *matrixProcess) run(ctx context.Context, in matrixInput) (int, observed.Capture, error) {
	var none observed.Capture
	window, cancel := context.WithTimeout(ctx, time.Duration(in.Manifest.JobSeconds)*time.Second)
	defer cancel()
	p.mu.Lock()
	if err := window.Err(); err != nil {
		p.mu.Unlock()
		return 0, none, matrixFailure(context.Cause(ctx), err, err, 0, in.Entry.Count)
	}
	select {
	case <-p.stopped:
		p.mu.Unlock()
		return 0, none, errEngine
	default:
	}
	if len(p.calls) >= p.slots {
		p.mu.Unlock()
		return 0, none, errEngine
	}
	p.serial++
	id := p.serial
	q := &pendingMatrix{policy: in.Manifest.Engine == workset.PolicyEngine, ctx: window, entry: in.Entry, sent: time.Now(), end: make(chan engineAnswer, 1)}
	p.calls[id] = q
	p.mu.Unlock()
	select {
	case <-p.stopped:
		return 0, none, errEngine
	case <-window.Done():
		p.mu.Lock()
		delete(p.calls, id)
		p.mu.Unlock()
		return 0, none, matrixFailure(context.Cause(ctx), window.Err(), window.Err(), 0, in.Entry.Count)
	case p.write <- engineCall{ID: id, Input: &in}:
	}
	// The child may now hold this assignment. A failed pipe stops further
	// work immediately, but cannot prove that the process has exited. Wait
	// for either this call's final frame or the supervisor's confirmation
	// before allowing a return to be recorded.
	select {
	case <-p.stopped:
		<-p.reaped
		return 0, none, errEngine
	case answer := <-q.end:
		return answer.passed, answer.timing, answer.err
	case <-window.Done():
	}
	// Never reuse a slot while the old computation can still be active.
	// If an individual cancellation cannot be confirmed, fail the entire
	// checker and let this dedicated worker drain.
	grace := time.NewTimer(2 * time.Second)
	defer grace.Stop()
	cancels := p.write
	for {
		select {
		case cancels <- engineCall{ID: id}:
			cancels = nil
		case answer := <-q.end:
			if answer.err != nil {
				return 0, none, answer.err
			}
			return 0, none, matrixFailure(context.Cause(ctx), window.Err(), nil, 0, in.Entry.Count)
		case <-p.stopped:
			<-p.reaped
			return 0, none, errEngine
		case <-grace.C:
			p.close()
			return 0, none, errEngine
		}
	}
}

// Linux schedules individual threads. Starting a Go executable and only
// then renicing its main thread leaves the rest of the runtime at the
// worker's priority. Inherit the lower priority at fork, before the child
// starts any threads. Retire this one launch thread instead of putting it
// back in the worker's scheduler.
func startCheckerProcess(cmd *exec.Cmd) error {
	if runtime.GOOS != "linux" {
		return cmd.Start()
	}
	done := make(chan error, 1)
	go func() {
		runtime.LockOSThread() // Exiting while locked terminates this OS thread.
		err := lowerCheckerPriority()
		if err == nil {
			err = cmd.Start()
		}
		done <- err
	}()
	return <-done
}
