# Separating the database, API and policy checks

The [capacity test](policy-trials.md) runs enough checkers to compete with the control service. This Linux experiment separates the processes on disjoint lists of **logical** CPUs. It is a test of resource allocation. It cannot reserve physical cores from a hypervisor, isolate disk traffic, or guarantee a response time.

## Run one isolated trial

Use an unprivileged user on a disposable Linux host with Python 3.12+, Bash, `taskset` from util-linux, the PostgreSQL 17 server tools on `PATH` and a built `ensemble` command. Build the ordinary binary with `make build` first. The runner needs a private writable `/tmp` with executable files allowed. Check `taskset -cp $$` and substitute CPU IDs from its output. Supply a **new** evidence directory for each run.

```sh
scripts/linux-capacity policy-trial \
  --control 0 --database 1 --workers 2-3 --out .local/first-linux
```

The [runner](../scripts/linux-capacity) uses a fresh database and disposable demo identities. The API and the second customer use the control list. The postmaster and its descendants inherit the database list. Each primary worker and its checker inherit the worker list, as does the later independent replay. The runner measures the database affinity and reads the [allowed CPUs](https://man7.org/linux/man-pages/man5/proc_pid_status.5.html) immediately before each named executable starts. It rejects a missing role, unexpected worker count or changed allocation. Its progress display reads local log files without issuing extra API requests.

An affinity setting applies to the scheduled threads. It does not prevent other OS processes from using the same CPUs. See [Linux scheduler affinity](https://man7.org/linux/man-pages/man2/sched_setaffinity.2.html). Use separate hosts and network, storage and account quotas to test stronger isolation.

To recheck the first trial with a second invocation, run the following command after the database and workers have stopped.

```sh
PATH="$PWD/.local/bin:$PATH" python3 -B scripts/policy_audit.py --linux .local/first-linux
```

The recount verifies the approved input generator, process and scale receipts, evidence of completed replay and both time origins. It does not execute the comparisons again.

## Observe a second customer

On a larger host, either of these explicit profiles also tests authenticated reads and an emergency pause from a second customer. Both use a synthetic owner who accepts each scale request. Allocate sufficient memory, free space and time for full replay. The second command requests more than 22 billion evaluations in each of two passes.

```sh
scripts/linux-capacity policy-reserve \
  --control 0-1 --database 2-5 --workers 6-13 --out .local/linux-minute

scripts/linux-capacity policy-window \
  --control 0-1 --database 2-5 --workers 6-15 --out .local/linux-window
```

`placement.json` records CPU assignments, observed launches, the Linux kernel, PostgreSQL version and executable digest. Its success flag means the command and accounting checks finished. Read the actual minimum, uncovered duration, comparison gaps and peer latency separately. The [audit](../scripts/policy_audit.py) recomputes the window. An average above the target cannot offset time below it. The [release gates](design/capacity.md#what-a-capacity-test-report-must-include) include independent observation, customer isolation and a stop on the large mission.

For a live interruption, `policy-stop` uses four worker processes and `policy-stop-scale` uses twenty. These profiles check every worker return. No stop run starts an independent replay or contributes a capacity result. An [observer on another service](peer-latency.md) can follow the synthetic `ENSEMBLE_WINDOW` line in the primary log using the same clock.

## Two small runs

Both 500-slot runs used 250 jobs in each of two processes. Both delivered 262,144,000 correct decisions with an identical count on replay. The guest and a host-side recount agreed on a minimum of 500 for the declared minute after 15 seconds. The 100 ms sensitivity count was also 500 in both.

| Linux run | Wall time including polling | Longest comparison gap | Peer mission |
| --- | ---: | ---: | ---: |
| [Three shared logical CPUs](results/private-read-linux/receipt.json) | 148.380 s | 47.547 ms | 1.555 s |
| [One control, one database, two worker CPUs](results/private-read-placed/receipt.json) | 201.981 s | 64.905 ms | 1.570 s |

The four-vCPU run started at `2026-12-30T21:48:46.557535Z`. Its launcher recorded one API, one peer, two worker launches and two replay invocations including the intentional negative control. The conditions differed in host load as well as CPU placement. Neither small run measured a 1,000-request peer latency distribution. Their wall times cannot isolate the effect of placement.

## Larger runs and scheduling

The first five larger trials used twenty worker processes with 1,300 slots each, two control CPUs (0–1), four database CPUs (2–5) and eight worker CPUs (6–13). One simulated owner authorized successive expansion bands. An approved slot is only a limit. The attempted minute starts two minutes after registration and needs 25,000 separate jobs with overlapping observed work throughout.

| Attempt | Largest approved band | Graded jobs | Deadline errors | Missed reports | Stop |
| --- | ---: | ---: | ---: | ---: | --- |
| [First launch](results/policy-linux-start.json) | 5,000 | 750 | 1,586 | 49 | Retry allowance exhausted |
| [With timing diagnostics](results/policy-linux-queue.json) | 5,000 | 105 | 543 | 21 | A lease renewal timed out |
| [Inherited checker priority](results/policy-linux-nice.json) | 5,000 | 125 | 190 | 9 | A lease renewal timed out |
| [Batched dispatch checks](results/policy-linux-gates.json) | 25,000 | 187 | 18,578 | 76 | A lease renewal timed out |
| [Wider renewals](results/policy-linux-returns.json) | 26,000 | 5,847 | 200 | 30 | A lease renewal timed out |
| [Sixteen logical CPUs](results/policy-linux-sixteen.json) | 25,000 | 486 | 72 | 36 | A lease renewal timed out |
| [Alternating renewals and preflight](results/policy-linux-renewals.json) | 26,000 | 448 | 6,022 | 60 | Renewal and page deadlines |

The stopped runs earned no capacity credit. In a local diagnostic sample at about +29 s on the second attempt, the worker group was busy across all eight logical CPUs. Nineteen database clients were waiting on advisory locks. Inside worker processes, 985 logged ordinary return transactions had p95 waits of about 4,988 ms in the local writer queue and 780 ms for the database lock. Time in the transaction body had p95 of 30 ms. These are separate distributions from an instrumented build. They do not establish which queue stalled first.

The same sample found 20 checker threads at nice 10 and 81 still at nice 0. [Linux applies niceness per thread and preserves it over fork and exec](https://man7.org/linux/man-pages/man2/getpriority.2.html). Calling setpriority once inside a running Go process left other threads competing directly with the worker that handles check-ins. The launcher now gives the child its lower priority before the Go runtime starts. It uses a dedicated [locked OS thread](https://pkg.go.dev/runtime#LockOSThread) which exits after launch. A Linux test inspects six threads at once and checks the parent. It also passes starting with an inherited nice of 15. The third run confirmed 99 checker threads at nice 10 and none at nice 0 around +30 s. It still blocked on a renewal. The recorded deadline count fell from 543 to 190. This single comparison cannot separate scheduling effects from other host activity.

The fourth trial added shared [lease checks](lease-storage.md#concurrent-matrix-renewals) on existing free matrix work, up to 20 ms of grouping before dispatch and a read-only negative publication check. It filled the 10,000 band, received the 25,000 authorization, then stopped at +117 s. The first checker warning at about +90 s identified a renewal timeout. The 18,578 deadline messages include worker returns during shutdown. They cannot be treated as 18,578 distinct failed renewals. The number of simultaneously active jobs in that run is unknown.

The fifth trial widened renewals on existing, free matrix checks from 32 to 128. It reached all 26,000 reservations at +141.152 s, after the +120 s window start. The peer read p95 rose from 3.798 to 38.532 ms and pause took 64.115 ms. Its process returned in about one second. The server accepted 5,847 grades covering 997,767,362 matching comparisons before the renewal failures. All twenty pools reported the same first stop reason. There was no terminal delivery, complete interval recount or independent replay. The next change [limits entry to the grade queue](lease-storage.md#keeping-grades-out-of-the-renewal-queue) while renewal and stop checks continue.

The sixth trial kept two control CPUs, used three for PostgreSQL (2–4) and gave eleven to the workers (5–15). It also included the [grade submission limit](lease-storage.md#keeping-grades-out-of-the-renewal-queue) from the completed native run. At about +83 seconds workers began reporting renewal failures. Nineteen recorded a timeout first and one could not confirm renewal. The mission closed before the 26,000-slot review. It had 486 accepted grades, 82,933,972 matching checks and zero leases left. Since it stopped before the window, the separate observer's timed reads cannot establish isolation. The changes to both placement and runtime prevent attributing the difference to either alone.

The seventh returned to the 14-CPU layout. The [writer queue](lease-storage.md#renewals-during-a-burst-of-new-work) gave active checks a turn between bursts of new work. It also included the updated [worker stop path](recall.md#when-did-local-work-end). All reservations appeared at +92.582 s. The peer read p95 rose from 1.568 to 22.387 ms. Its pause command took 42.830 ms and the return was recorded 985.296 ms after the request. Later, 12 pools first reported a page exceeding six seconds and eight first reported a renewal timeout. The mission stopped with 76,449,423 checks in 448 graded jobs. Changes to the host load and the worker build prevent attributing the faster ramp to the queue alone. No overlap is credited for this run.

## Test environment

The first Linux runs used a temporary Arm64 guest with an Alpine 3.23 userspace, a 6.18.71 kernel, PostgreSQL 17.12 and no network device. The guest ran the service as an unprivileged test user. Both customers connected over loopback. Its temporary filesystem lived in memory. An [Apple virtualization](https://developer.apple.com/documentation/virtualization/running-linux-in-a-virtual-machine) host received a limited set of synthetic receipts over the console and checked each transfer before recounting. The guest was shut down. The local trials provide no evidence about physical storage durability, a shared cloud instance or a live provider account.
