package publication

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
)

func lostModelReplies() bool {
	return os.Getenv("ENSEMBLE_TEST_CRASH_MODELS") == "yes" && os.Getenv("ENSEMBLE_TEST_CHILD_BINARY") != ""
}

// Interrupt only the child started by this test. Never read a PID from
// the command line, an earlier trial or the current environment.
func (n *pilotNetwork) interruptLast(role string) {
	t := n.t
	t.Helper()
	p := n.processes[len(n.processes)-1]
	if p.role != role || p.cmd.Process == nil {
		t.Fatalf("expected isolated trial %s", role)
	}
	if err := p.cmd.Process.Kill(); err != nil {
		t.Fatalf("could not interrupt test %s", role)
	}
	select {
	case err := <-p.result:
		exit, ok := err.(*exec.ExitError)
		if !ok || exit.ExitCode() != -1 {
			t.Fatalf("test %s did not exit on signal", role)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("test %s still running after interrupt", role)
	}
	n.processes = n.processes[:len(n.processes)-1]
}

// Both simulated model responses exist, but neither result or bill
// reached the process. A replacement must wait for actual expiry and
// preserve the full reservations, even though we know both fixture prices.
func (n *pilotNetwork) lossBeforeReply(ctx context.Context, cfg *config.Config, file string, read func() core.Detail, peers *modelPeers, remote *fake, first, second pilotReply) core.Detail {
	t := n.t
	t.Helper()
	if first.response == nil || second.response == nil || first.response.StatusCode != 200 || second.response.StatusCode != 200 || peers.local != nil || peers.requests != 3 || peers.turns["coordinator"] != 2 || peers.turns["lead"] != 1 || remote.calls != 0 || len(n.processes) != 1 {
		t.Fatal("expected a pair of disposable coordinator receipts before publication")
	}
	defer first.response.Body.Close()
	defer second.response.Body.Close()
	before := read()
	initial := before.Mission
	if initial.State != "running" || initial.Spent != 3000 || initial.Held <= 0 || len(before.Expenses) != 3 || len(before.Effects) > 0 {
		t.Fatal("expected one charge and two reservations")
	}
	pending := map[string]int64{}
	var total int64
	for _, e := range before.Expenses {
		if e.State == "held" && e.Reserved > 0 && e.Charged == 0 && e.Attempt != "" {
			pending[e.Attempt] = e.Reserved
			total += e.Reserved
		}
	}
	if len(pending) != 2 || total != initial.Held {
		t.Fatal("missing or repeated request reservations")
	}
	start := time.Now()
	n.interruptLast("tasks")
	t.Logf("Task process stopped with two model replies in flight · %d simulated microdollars reserved", total)
	n.start(ctx, cfg, "tasks", file, false)
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			t.Fatal("deadline waiting for the original task leases")
		case <-n.processes[0].result:
			t.Fatal("replacement task service exited")
		case <-n.calls:
			t.Fatal("unexpected external request while charges were uncertain")
		case <-tick.C:
			d := read()
			m := d.Mission
			if m.ID != initial.ID || m.Revision != initial.Revision || m.Spent != initial.Spent || m.Held != total || len(d.Expenses) != 3 || len(d.Effects) > 0 || m.Candidate != "" {
				t.Fatal("interrupted calls changed billing or produced a delivery")
			}
			if m.State == "running" {
				continue
			}
			if m.State != "paused" || m.Generation <= initial.Generation {
				t.Fatalf("expected an automatic pause after lease expiry, got %s", m.State)
			}
			expired := false
			for _, e := range d.Expenses {
				if e.State == "unknown" {
					if pending[e.Attempt] != e.Reserved || e.Reserved <= 0 || e.Charged != 0 {
						t.Fatal("reservation lost after restart")
					}
					delete(pending, e.Attempt)
					expired = expired || e.Expired
				}
			}
			if len(pending) != 0 || !expired {
				t.Fatal("missing expiry or uncertain charge")
			}
			t.Logf("Original lease expired after %s · both reservations preserved · mission paused", time.Since(start).Round(time.Millisecond))
			return d
		}
	}
}

// Exercise the operator path after the pool has been retired. Check that
// settlement at the maximum cannot be mistaken for a metered statement.
func verifyLostModelReceipts(t *testing.T, user browser, path string, d core.Detail, tag string) {
	t.Helper()
	m := d.Mission
	if m.State != "paused" || m.Held <= 0 {
		t.Fatal("no stopped mission to review")
	}
	var review core.ExpenseReview
	if json.Unmarshal(user.send(path+"/expense-review", nil, "", 200), &review) != nil || review.Mission != m.ID || review.More || review.Count != 2 || len(review.Entries) != 2 || review.Maximum != m.Held || review.Revision != m.Revision || review.Generation != m.Generation {
		t.Fatal("operator did not see both lost calls")
	}
	pending := map[string]int64{}
	for _, e := range d.Expenses {
		if e.State == "unknown" {
			pending[e.Attempt] = e.Reserved
		}
	}
	for _, line := range review.Entries {
		if line.Reserved <= 0 || pending[line.Attempt] != line.Reserved {
			t.Fatal("changed attempt or reservation")
		}
		delete(pending, line.Attempt)
	}
	var queue core.AttentionPage
	if json.Unmarshal(user.send("/v1/attention?kind=required", nil, "", 200), &queue) != nil || len(queue.Items) != 1 || queue.Items[0].Mission != m.ID || queue.Items[0].Charges != 2 || queue.Items[0].Reserved != m.Held {
		t.Fatal("lost receipts absent from the owner's queue")
	}
	check := func(accepted bool) {
		t.Helper()
		var usage core.UsageReport
		var workers core.Page[core.ExecutorUsage]
		if json.Unmarshal(user.send(path+"/account-usage", nil, "", 200), &usage) != nil || usage.Mission != m.ID || usage.State != "paused" || usage.Eligible || len(usage.Accounts) != 1 {
			t.Fatal("pilot ledger was eligible or no longer paused")
		}
		if json.Unmarshal(user.send(path+"/executors", nil, "", 200), &workers) != nil || len(workers.Items) != 1 || workers.Items[0].PoolTag != tag || workers.Items[0].Issued != 3 {
			t.Fatal("missing process ledger")
		}
		w, a := workers.Items[0], usage.Accounts[0]
		if a.Receipts != 1 || a.Held != 0 || a.Charged != usage.Spent || w.Charged != usage.Spent {
			t.Fatal("unexpected paid receipts")
		}
		if !accepted {
			if usage.Held != m.Held || usage.Spent != m.Spent || a.Unknown != 2 || a.HeldMicros != m.Held || a.Unverified != 0 || w.Unknown != 2 {
				t.Fatal("unknown charges released too early")
			}
		} else if usage.Held != 0 || usage.Spent != m.Spent+m.Held || a.Unknown != 0 || a.HeldMicros != 0 || a.Unverified != 2 || a.UnverifiedMicros != m.Held || w.Unknown != 0 || w.Settled != 3 {
			t.Fatal("maximum was double-counted or marked verified")
		}
	}
	check(false)
	user.send(path+"/commands", core.Control{Action: "resume", Revision: m.Revision, Generation: m.Generation}, core.ID("resume"), 400)
	user.send(path+"/pilot-record", nil, "", 404)
	endpoint := path + "/expense-review"
	action := core.ExpenseAcceptance{Digest: review.Digest, Revision: m.Revision, Generation: m.Generation, Count: 2, Maximum: review.Maximum, AcceptMaximum: true, Reason: "Synthetic test of two lost coordinator receipts"}
	stale := action
	stale.Maximum--
	user.send(endpoint, stale, core.ID("stale"), 409)
	check(false)
	key := core.ID("record")
	a := user.send(endpoint, action, key, 200)
	b := user.send(endpoint, action, key, 200)
	var receipt core.Receipt
	if !bytes.Equal(a, b) || json.Unmarshal(a, &receipt) != nil || receipt.ID != review.Digest || receipt.State != "settled" {
		t.Fatal("repeated acceptance changed its receipt")
	}
	user.send(endpoint, action, core.ID("again"), 409)
	check(true)
	user.send(path+"/pilot-record", nil, "", 404)
	t.Logf("Early resume and stale amounts denied · repeated decision recorded once · %d metered + %d unverified · paused, no GitHub requests", m.Spent, m.Held)
}
