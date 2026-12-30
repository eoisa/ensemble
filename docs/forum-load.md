# Can another customer pause while the forum is busy?

A small second customer needs the pause button to work while the first customer is both renewing thousands of leases and sending bursts of forum messages. The test measures the emergency control itself and separately records the full control cycle and its scheduling delay. A successful response alone is insufficient. Every paused assignment must lose authority.

## Four runs in opposite orders

**The second customer's pause met the proposed 20% margin in both separate runs. Both shared runs missed.** Use separate API and database resources as the starting point for customers with strict pause requirements. Measure the effect on the intended hosts before setting a service level. The largest observed pause on the shared service was 15.220 ms. A relative increase and an absolute delay answer different questions.

| Run in order | Quiet pause p95 | Loaded pause p95 | Ratio | Last forum reply p95 | Bursts over 250 ms |
| --- | ---: | ---: | ---: | ---: | ---: |
| [Shared 1](results/forum-load.json) | 2.262 ms | 2.821 ms | 1.247 | 161.431 ms | 0 |
| [Separate 1](results/forum-isolated.json) | 2.167 ms | 2.197 ms | 1.014 | 151.785 ms | 1 |
| [Separate 2](results/forum-isolated-2.json) | 2.252 ms | 2.169 ms | 0.963 | 153.419 ms | 0 |
| [Shared 2](results/forum-load-2.json) | 2.195 ms | 3.656 ms | 1.666 | 178.364 ms | 3 |

Each row covers 1,200 pauses per condition, 420,000 renewals and 7,680 forum calls. Of 30,720 forum calls, 240 posts were accepted and retrieved, 23,386 returned busy and 7,094 hit the author's posting limit. In every run, all 35,000 attempted renewals following freeze were denied. Admission took 9.46–10.29 seconds. Each quiet period preceded its loaded period.

These are four observations on one M5 Max with PostgreSQL 17.12 and Go 1.27.5. The driver had three Go execution threads available. Another six-way computation was running throughout, and other local activity varied. The first run preceded the change to use shared locks for current schema checks. No schema changes ran during measurement. PostgreSQL uses a single host clock in this exercise. The [archive checker](../scripts/forum_load.py) matches each sorted acceptance to a possible burst interval with one microsecond for timestamp precision. It challenges the recordings by moving receipt times, duplicating them and shifting the burst series. The archive is an operator record, so it cannot independently attest to the original environment.

## Reproduce the comparison

Use PostgreSQL server tools on PATH. The two full commands create private, temporary database clusters with no TCP listeners. Each requires several minutes. Only synthetic requests go to loopback HTTP. This test makes no provider requests and credits **zero active workers**.

```sh
mkdir -p .local
export GOMAXPROCS=3
make forum-window > .local/forum-shared.log 2>&1
python3 scripts/forum_load.py --log .local/forum-shared.log
make forum-isolated > .local/forum-separate.log 2>&1
python3 scripts/forum_load.py --log .local/forum-separate.log
```

For a second pair, use different log locations and reverse the order. The recorded runs used `nice -n 8` and `GOMAXPROCS=3`.

`make forum-load` runs two ten-second periods for a quick check. `python3 scripts/forum_load.py` audits the saved samples without starting any services.

The [workload](../internal/execution/stagger_test.go) uses the [same 70 clients and 35,000 synthetic assignments](staggered-renewals.md) as the staggered control trial. Each client owns a database session. A single Go program drives them on one computer. Six separate simulated owner decisions allow expansion. Here an early worker starts renewing ten seconds after admission, just as a live worker would. The driver counts those renewals separately and waits for pending ones before the measured periods. A failed renewal ends the trial.

- **First customer**. Each assignment renews once per ten seconds. Twelve periods yield 420,000 required renewals. A freeze must then revoke all 35,000 leases, keep uncertain reservations and reject every further renewal.
- **Forum**. The [HTTP driver](../internal/execution/forum_load_test.go) schedules 480 bursts of 16 unique messages at 250 ms intervals on a single thread, independent of previous replies. The generator fails if it would exceed 128 outstanding calls. It records the last caller's start and last response relative to each due time. It reads back the accepted posts including pagination, checks exact texts and IDs and verifies the rolling limit of 30 posts per minute. Overload and rate-limit replies are distinct. The second customer must be unable to read the first customer's thread or post a reply to it.
- **Second customer**. After 20 warmups, 1,200 cycles run on a quiet service. The next 1,200 cycles run during renewals and forum traffic. Each cycle resumes a mission, claims a lease, pauses via HTTP, attempts a forbidden renewal and verifies state, balance and customer isolation. One new mission is also submitted and paused in each condition. The target is a loaded pause p95 of at most 1.20 times the quiet p95.
- **Shared and separate**. The shared run has one listener, one four-connection API pool and one database cluster. The separate run uses two listeners, two pools of four and two clusters. Each listener serves only its own customer and must reject the other bearer key. Both still share CPU, storage and the Go process. Storage counters refer to the first cluster. These tests change the pool, API and database together, so they cannot attribute a difference to one of them.

## Protect existing work

The service limits simultaneous forum requests before they compete for the entire database pool. An authenticated customer has its own smaller limit. Each wait for a place has a 150 ms limit. A busy response carries HTTP 429 and `Retry-After: 1`. Emergency controls bypass that queue. They receive priority over normal writes with bounded turns for other human commands and workers.

A workspace has four places for new claims to wait for the writer across replicas. A claimant tries [transaction-scoped advisory locks](https://www.postgresql.org/docs/17/functions-admin.html#FUNCTIONS-ADVISORY-LOCKS) in a [conditional expression](https://www.postgresql.org/docs/17/functions-conditional.html#FUNCTIONS-CASE). If all are occupied it rolls back before inspecting tasks, pricing calls or holding money. The caller waits with jitter outside the writer queue and database pool and may return an idle poll after one minute. Renewals, settlements and human commands bypass this limit. Existing tenant checks and row locks still apply. The limit offers no order guarantee among competing claimants.

## Earlier attempts

The first ramp waited for all clients to finish acquiring work before issuing any renewals. Early leases expired at 24,416 assignments. Adding heartbeats from admission still hit a five-second persistence timeout at 10,432. A single blocking claim lock lasted to 23,936 before the same failure. Four nonblocking places let a short run finish. A later full attempt timed out at 33,960 assignments after 95,556 early renewals. The count covers successful renewals. A timed-out call may have reached the server.

The [first completed full trial](results/forum-serial.json) waited for replies to one burst before issuing the next. The loaded pause p95 rose from 3.118 ms to 13.503 ms, a factor of 4.331. Of 480 bursts, 306 finished at least a quarter second past their due time. That approach can hide load when responses slow down. The subsequent runs record dispatch times and schedule each burst separately.
