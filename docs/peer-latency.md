# Can another customer read a mission during a swarm?

The [complete two-host half hour](two-hosts.md#a-complete-half-hour-on-two-hosts) measured at least 27,998 concurrent tool jobs on the primary Mac. A separate Ubuntu host passed all four observations, with a worst p95 ratio of 0.976×. The shared workspace reached 7.020×. At each separate observation all 28,000 primary jobs were active under the 500 ms rule, including the clock margins.

The [two-host comparison](two-hosts.md#first-two-host-minute) measured 1.076× baseline on a separate Ubuntu host and 8.035× baseline on the shared Mac. Only the separate service met the latency check. The primary also missed its one-minute target.

A Juniper operator reads the same delivered mission 1,000 times before Northstar starts and another 1,000 times while the swarm runs. Each request goes through the ordinary HTTP API and authentication, parses the response and checks the four confirmed effects. The observer keeps one request in flight. Its 950th fastest read is the p95. It also starts a second Juniper mission, pauses it during a local call, checks the worker return and resumes it to delivery.

The proposed limit requires p95 at most 100 ms and at most 1.2 times that observer's baseline, a pause request at most two seconds, and all samples in their declared windows. A responsive pause alone is insufficient. Workload tests on this page interrupt real policy checks and award no capacity credit.

For a comparison on machines that have no route to each other, use the [two-host test](two-hosts.md). Its peer must complete its baseline before the same predeclared UTC launch, and the final check uses the actual primary mission and clock margins.

## Measure reads in a staging workspace

Use an approved synthetic workspace and a delivered mission whose result is stable. Sign in as a member who can already view that mission. Run both samples from the **same observer**, using the same account, origin and workspace. Keep that observer off the worker machine. Collect one quiet sample before load and one while a separately authorized workload is running. Set aside at least a minute for each. The command cannot start or stop the other workload.

```sh
umask 077
timings=$(mktemp -d)
ensemble responsiveness sample "$MISSION" > "$timings/quiet.json"

# Repeat during the workload, after the quiet reading has completed.
ensemble responsiveness sample "$MISSION" > "$timings/busy.json"

# Compare the two local files without signing in or contacting either service.
ensemble responsiveness compare "$timings/quiet.json" "$timings/busy.json"
```

The sampler checks the signed-in identity before and after the batch. It makes 1,000 serial GETs of the same delivered mission, waiting 50 ms **after** each reply before the next request. The recorded times run from the client request through reading the full body. They exclude the delay and local validation. A request over five seconds, a batch over three minutes, a response over 512 KiB, a redirect, missing `no-store`, a changed identity or even a byte change in the mission response invalidates the batch. Choose a quiet observer mission with no pending follow-up. If the command fails, keep the failure with your trial notes. It emits no partial sample.

The file contains a protocol version, times, a digest tying the subject to the identity and response, and all 1,000 durations in nanoseconds. It omits the origin, account and mission names, login secret and response text. The digest is linkable. Keep samples in the workspace's private evidence directory. They are operator measurements. Anyone able to change the files can invent readings.

Comparison checks matching subjects and nonoverlapping wall times, validates the monotonic totals, and recalculates the 950th sorted duration for each file. It reports both limits independently. The busy p95 must be at most **100 ms** and at most **1.2 times the quiet p95**. A miss prints the measurements and exits unsuccessfully. An invalid pair exits without a comparison. Retain the timing files, host and deployment details, workload ID and the reason you believe the two intervals overlapped the intended quiet and busy conditions.

This paced check uses a different cadence from the continuous local reads below. Compare only samples made with this command. A passing pair says nothing about workload concurrency, customer data isolation or how quickly an operator can stop a worker. For a stronger trial, check pauses and independently verify the overlap with [measured activity on a second host](two-hosts.md).

### Check overlap against a saved activity window

On a machine authorized to hold both measurements, use the primary run's original plan digest, input and exported planned intervals. Do not copy raw missions or credentials between workspaces. Use the same selection flags as the [normal recount](capacity.md#find-a-shortfall) when the lead chose a program.

```sh
ensemble capacity recount --plan-id "$PLAN_ID" --corpus "$CORPUS" \
  --quiet-reads "$timings/quiet.json" --busy-reads "$timings/busy.json" \
  "$PLANNED_INTERVALS" > "$timings/comparison.json"
```

Establish separately that each host's clock stayed within three seconds of UTC for the test. The command assumes this bound. It requires the quiet batch to finish at least six seconds before mission creation, and the busy batch to fit in the planned window with at least six seconds on each side. It expands the busy interval by six seconds in each direction and takes the minimum across **every second touched**, rounding outward. The interval `[fromSecond, untilSecondExclusive)` is relative to the planned opening. Add `--timeline` to retain the series used for this check.

The `observer` section reports latency, this conservative minimum and whether the **whole planned window** met its target. A dip elsewhere still fails the combined check. A miss returns a nonzero exit with a report. A missing file, mismatched subject, incomplete corpus, wrong plan or inadequate clock margin produces no result. Capture separate evidence for machine and customer placement, clock accuracy, actual requests and independent [grade replay](capacity.md). A recount can check internal consistency, even when it cannot establish that the submitted timestamps are genuine.

### Rehearse on isolated demo data

Run `make read-trial` from the repository root with the local toolchain on `PATH` and the demo PostgreSQL cluster available. This starts fresh local services for two synthetic customers. Juniper first delivers a test mission, then reads that stable result 1,000 times. After the clock margin the Northstar lead launches a predeclared two-minute measurement with 400 jobs, 320 worker slots and a target of 240 active tool workers. Juniper also delivers another mission, then takes a second sample of the original result. The test replays the work independently before comparing the samples with the planned intervals.

Both customers share a development host in this rehearsal. Expect results to depend on machine load. The command keeps `quiet.json`, `busy.json` and the completed `comparison.json` in the private run directory printed at startup. A miss on either target fails the command. Do not copy the whole directory into a report. It also contains local logins, database settings and mission records.

### First local read rehearsal

On 1 January 2027 the Mac was also running local model tests, a separate replay and other development work. Both samples used the same host and login. The 1,000 reads before dispatch had a p95 of 35.101 ms. The next 1,000 had a p95 of 51.348 ms. The 1.463 ratio missed the 1.2 limit, even with both measurements below 100 ms. The first reading only means this trial's workers had yet to start. Other machine traffic varied during the experiment.

All 320 workers met the progress rule for the entire 120 seconds. Both passes agreed on 719,323,136 decisions in 400 jobs. For this trial the busy sample, including the clock margin, touched seconds 3 through 81 of the window. `make read-trial` exited with a failure because both criteria must hold.

Use `make policy-audit` to [repeat the comparison](../scripts/read_audit.py) from the [compressed trial](results/read-trial-loaded.json.gz). The archive contains the raw read times and worker intervals plus the prior replay result. The audit checks the interval counts, timestamps and latency independently, then compares them to a new CLI decision. It does not rerun every policy decision or prove the clocks of a remote staging deployment.

## Isolating an API and database

The original probe shares Northstar's API and database. A second probe uses another disposable PostgreSQL cluster, API, credentials and worker. It learns only the synthetic mission identifier and seven schedule fields. It receives no service address or login. In both runs the larger swarm had 2,100 assignments and 100 jobs queued. Each cell runs its own Juniper delivery before measuring.

| Trial | Shared p95 before → during | Separate p95 before → during | Shared / separate pause | Primary returns |
| --- | ---: | ---: | ---: | ---: |
| [Native](results/policy-peer-native.json.gz) | 2.577 → 16.916 ms | 3.760 → 16.467 ms | 72.807 / 65.143 ms | 2,100 in 1.179 s |
| [Linux guest](results/policy-peer-guest.json.gz) | 4.937 → 22.743 ms | 3.837 → 16.755 ms | 54.991 / 125.526 ms | 2,100 in 3.068 s |

All four comparisons missed the relative limit. In the native trial both services ran on macOS. The Linux trial moved Northstar and its shared probe into an offline VM. Guest CPU 0 ran control and the peer, CPUs 1–2 ran PostgreSQL and CPUs 3–6 ran the primary workers. The other API and cluster stayed on macOS. Both used the same M5 Max, and independent verification work continued on the host. There was no dedicated second machine. Different slowdown ratios do not isolate the effect of the database.

### Separate Linux CPU lists

A [nine-CPU trial](results/policy-peer-pinned.json.gz) placed the main API and shared probe on CPU 0, PostgreSQL on 1–2 and four worker processes on 3–6. The separate observer, API, postmaster and worker all reported CPUs 7–8 before the baseline and after the samples. Both services used the new read path. All 2,100 interrupted assignments returned by 941.194 ms. None received a grade.

| Probe | Baseline p95 | During p95 | Slowdown | Pause request |
| --- | ---: | ---: | ---: | ---: |
| Shared | 1.215 ms | 4.152 ms | 3.42× | 33.916 ms |
| Separate | 1.360 ms | 3.859 ms | 2.84× | 32.585 ms |

Both probes missed the 1.2× threshold. The two CPU lists are disjoint inside the guest. The virtual machine shares a host with background work and its virtual CPUs may run on different physical cores over time.

## Changing the read path

A view used five sequential database commands before answering an authenticated user. The [candidate](../internal/core/store.go) sends those setup statements in order as one batch inside the same read-only repeatable-read transaction. The database takes the schema lock, sets the scope, looks up the current workspace and member, and samples the clock. Session and terminal checks still precede any mission read. A failed statement discards the batch. The [tests](../internal/core/view_identity_test.go) alternate the same user ID across workspaces on one connection and verify suspension, role and login boundaries.

For each comparison the original shared probe still runs. Two additional independent clusters each issue 1,000 requests against the same binary revision used for that observer's own baseline. Their second samples overlap the same scheduled pause drill. The first candidate included the matching member ID check at the transaction boundary. Later comparisons also share that check with other member lookups.

| Trial | Baseline started | Earlier path p95 before → during | Candidate p95 before → during |
| --- | --- | ---: | ---: |
| [1](results/policy-peer-view-1.json.gz) | Earlier first | 2.980 → 13.992 ms | 2.716 → 11.486 ms |
| [2](results/policy-peer-view-2.json.gz) | Earlier first | 8.668 → 9.228 ms | 6.998 → 8.112 ms |
| [3](results/policy-peer-view-3.json.gz) | Candidate first | 17.793 → 14.736 ms | 16.735 → 12.334 ms |
| [4](results/policy-peer-view-4.json.gz) | Earlier first | 3.344 → 18.257 ms | 3.005 → 13.536 ms |
| [5](results/policy-peer-view-5.json.gz) | Earlier first | 1.133 → 8.511 ms | 1.086 → 4.948 ms |

The first three measurements shared the machine with both verification and an offline policy replay. In the third, unrelated work had already slowed the baseline more than the active samples. That apparent pass tells us little about isolation. Trial 4 kept only replay. Trial 5 started after both finished. Background system activity was uncontrolled in all five.

In trial 5, p95 under load fell by 42% and the median went from 3.497 to 2.977 ms. The candidate took 4.56 times its own baseline. All five paired observations favored batching during the active sample. They do not establish that it meets the isolation requirement or predict the effect in production. The primary service's shared probe in trial 5 rose from 2.712 to 8.092 ms. The candidate observer paused its own mission in 50.606 ms and the single worker returned within 919.900 ms.

### Accounting for work at the pause

Trial 3 failed the intended zero-grade test. One job completed before the pause and the scheduler filled its slot. All 2,100 interrupted assignments returned without grades or activity credit, and the earlier job kept its 694,920 verified checks. The archived [counterexample](results/policy-peer-view-3.json.gz) has a separate check. The ordinary zero-grade check must still reject it.

Trials 1–3 used 288 ticks. Trials 4 and 5 used 448, keeping more work per partition so the planned pause could interrupt the first wave. The service received 2,100 returns in each, with zero grades. That change affects comparisons between trials. Within each trial the two observers still watched the same workload.


## Check or repeat

After `make build`, put the built binary first on `PATH` and run `python3 -B scripts/peer_cell.py reference`. The checker verifies the pinned raw JSON hashes, primary workload, stop receipts and timing relationships. The placement check for a stopped workload expects zero replay launches. A completed capacity run still requires independent replay. As elsewhere these records cannot attest historical time or machine identity.

To run a new native comparison, choose unused names for the log and output directory. In the first terminal run

```sh
export PATH="$PWD/.local/bin:$PATH"
python3 -B scripts/peer_cell.py run --watch .local/primary.log --out .local/observer
```

After “Peer ready” appears, use a second terminal at the same checkout.

```sh
umask 077
set -o pipefail
make policy-stop 2>&1 | tee .local/primary.log
```

The primary prints a results directory. Replace `DIRECTORY` with it after both commands finish.

```sh
python3 -B scripts/peer_cell.py check .local/observer/peer.json DIRECTORY/issued.json
```

On Linux add `--cpus 14,15` to the observer command to restrict its processes to those logical CPUs. Choose CPU numbers permitted by the current environment and absent from the primary control, database and worker CPU lists. Use `scripts/linux-capacity policy-stop` with the appropriate lists on the primary and capture its output in the watched log. The peer checks the kernel's effective masks for the observer, PostgreSQL, API and worker before the baseline and after the last sample. For a pinned stop `record-stop` also requires a primary placement report and disjoint CPU lists. These are endpoint observations. They neither reserve the CPUs from other applications nor establish physical separation.

The optional `--binary` flag on `run` selects a locally built peer binary. For a comparison of two builds, start two observers with different output directories and the same fresh log path. Wait for both before launching the primary. To check a paired stop, run `python3 -B scripts/peer_cell.py record-stop DIRECTORY FIRST/peer.json NEW.json.gz --candidate SECOND/peer.json`. The two active samples must overlap.

The observer waits up to fifteen minutes for one complete `ENSEMBLE_WINDOW` line in a regular file. It accepts a fresh schedule for `policy-stop`, `policy-stop-scale`, `policy-reserve`, `policy-capacity` or `policy-window`. For a half hour it also samples at +600, +1,200 and +1,740 seconds. A VM can forward its console to the watched log. Synchronize clocks first. For separate machines, forward only the synthetic schedule line. Both services must be trusted test builds. If the primary fails, discard the comparison for isolation claims. The observer has no authority to check the remote mission or stop it.
