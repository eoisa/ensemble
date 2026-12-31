# Recover private access checks when two workers disappear

The question is whether a running team can lose two entire processes, finish all their work and still meet its original activity target. This checks the read-only, deterministic part of the harness. Retrying a model request or a GitHub write has different costs and risks. See [the publishing audit](github-audit.md) for external effects.

## Short result

A local Qwen3 4B model chose between two owner-approved programs. Both readings chose the private discussion policy. The first signed-in workspace ran the policy while a second workspace on the same Mac requested a pause and read its own mission. No customer data or paid service was involved.

| Check | Observation |
| --- | --- |
| Deadline and fixed window | 600 seconds per job. Measure seconds 20 through 80 after creation. |
| Interruption | Signals began at 22.009 seconds. Both children stopped by 22.019 seconds. |
| Lost work | 48 interrupted jobs. 31,541,373 provisional checks discarded. Zero accepted grades from either stopped process. |
| Replacement | 48 reissued jobs under other process identities, 22.153 to 22.449 seconds after the exits. All were issued after expiry. |
| Sustained work | 96 required, **112 minimum**, 160 peak, 140.476 mean. No time below target during the minute. |
| Sensitivity | At 100 ms the minimum was still 112. At 50 ms it was zero. Longest admitted progress gap was 84.004 ms. |
| Whole run | 130.188 seconds including startup and drain, minimum zero. |
| Decision quality | 200 accepted jobs. 34,322,808 allows and 541,607,560 denials matched on execution and independent replay. |
| Neighbor | **Missed** the 1.2× read latency criterion. The 95th percentile rose from 2.994 ms to 9.114 ms. The pause command took 74.852 ms. |

The initial two 56-slot processes could carry the target even when both 24-slot processes disappeared. That spare capacity was intentional. The trial measures recovery with headroom. It cannot say the same thing about a fully loaded fleet with no spare capacity. The workers time-share CPU. A worker earns credit for an accepted tool job with timely progress, under the same [counting rules](capacity.md) used for the other trials.

## Reproduce or audit

Run `make policy-audit` for the offline review, including the [receipt](results/private-read-recovery/receipt.json), [input](results/private-read-recovery/matrix.ndjson) and [compressed trace](results/private-read-recovery/planned.ndjson.gz). Recounting uses the stored measurements. Repeating live execution requires the [local model](model-lead.md) and a fresh disposable database.

| Command | Effect |
| --- | --- |
| `make policy-loss` | Repeat the short live trial with an on-device lead. |
| `make policy-loss-rehearsal` | Check selection on the large menu and stop before dispatch. |
| `make policy-loss-window` | Run the full interruption trial, including the independent replay. Allow hours and substantial local CPU time. |

The runner only stops two of its own synthetic process children. It verifies both kill results, reads outstanding assignments under the trial workspace, checks both access revocation responses, then launches two new processes with new database grants. No signal is sent to the neighbor. The short run retained the retired pool tags. Full runs also require both redacted retirement receipts from the database, between process exit and replacement.

For each expired attempt the live check joins the original assignment, expense and final grade in one database snapshot. It requires the same task and full input description, different worker and pool identities, and no original grade or stored observations. The offline review independently checks attempt IDs, input digests, task numbers, generations, slot totals, expiry, issue and start times against the accepted trace. The new job can run on a surviving worker. The new processes can take previously unclaimed work while old leases run out.

All final grades and both work intervals must reconcile before any capacity result is accepted. Timing, process exits, access receipts and the database query results come from the trial operator. A pinned receipt detects changes after publication. It cannot attest to the host clock or prove the events occurred on independent hardware.

## Full protocol fixed ahead of execution

* Use 33,600 jobs over 64 × 912³ synthetic combinations, an hour per job and exactly 1,000 allowed retries. Retain the same two choices and two independent readings as the [model-led trial](model-lead.md). All large scale decisions use the test owner's simulated approvals.
* Use 19 processes with 1,400 slots each and two with 500 each. Stop both 500-slot processes at the first opportunity after 300 seconds from plan creation. Require 1,000 partially run jobs, no grades on either stopped process and two fresh replacements.
* Keep the original leases. No shortened expiry, extension of the deadline or retroactive change of window. All 1,000 lost attempts and only those attempts must expire. Require all 33,600 grades on the original work list and a fresh independent replay of every combination.
* Require 25,000 workers throughout the half hour beginning at second 150. Use the 500 ms progress rule. Exclude ordinary queued work, interrupted attempts, idle leases, coordinators and all offline replay. Report the full elapsed interval separately, even if the primary window passes.
* Measure the second workspace on the same host during recovery and again at 600, 1,200 and 1,740 seconds into the window. Score that workspace separately against the existing 1.2× baseline and 100 ms read limits and two-second pause limit. Publish misses as well as passes.
