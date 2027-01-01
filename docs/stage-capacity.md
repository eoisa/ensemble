# Would losing two worker replicas exhaust the retry budget?

Use `isa stage-capacity` before scheduling a matrix on a connected workspace. It checks a single deployment and one real input manifest, including the worker shape, retries, database budget and mission slot limit. It runs locally. No credentials, account lookup, network request, worker dispatch or deployment is required.

Suppose the goal is to keep 25,000 active assignments through a simultaneous loss of two task worker replicas. Run the check with the same files you intend to deploy and the matrix you intend to submit.

```sh
isa stage-capacity workspace.json plan.json matrix.ndjson 25000 2
```

The last argument is a count of **whole task worker replicas**. Use zero for ordinary operation. API and publisher replicas count toward total resources and database connections. Only the task workers contribute to the initial team. The `allRoles` totals include the publisher. A replica or pool can host many assignments.

## A worked example

Run `make stage-capacity` for a local rehearsal with the synthetic policy and a placeholder checker digest. It compares both plans, lowers the database budget for a negative control and checks the alternative against the generated deployment. It never submits that deployment.

Consider the same 33,600-job input, 1,000 approved retries and a 26,000-worker limit with large runs enabled. Assume the settings allow all of the replicas in each row.

| Task workers | Initially assigned | Exposed to loss of two | Uninterrupted | Fits the slot and retry limits |
| --- | ---: | ---: | ---: | --- |
| 20 × 1,300 | 26,000 | 2,600 | 23,400 | No |
| 52 × 500 | 26,000 | 1,000 | 25,000 | Yes, exactly |

Even **one** lost 1,300-slot replica leaves up to 300 more jobs to retry than the input allows. Reducing the target to 24,000 would leave enough slots but still exhaust the retry allowance.

The second row requires 32 additional worker replicas. At eight database connections per worker replica and 16 for the API, the total grows from 176 to 432. A plan with a connection budget of 431 cannot use that alternative. Per-replica CPU and memory requests also multiply. The test for this example checks the [proposed layout](../internal/staging/capacity_test.go) with the same renderer as `isa stage`.

### Leave headroom for slower jobs

The rehearsal also checks a 35,000-job matrix on **54 replicas with 500 slots**. With 27,000 slots authorized, two failed replicas leave 26,000. Losing a third would still leave 25,500 but would expose up to 1,500 jobs. The failure would exceed the 1,000 approved retries. Checking only the remaining slots would miss it.

The larger plan needs 448 database connections at eight per worker replica and 16 for the API, or 124 at two per worker replica. Neither configuration reserves capacity for another application. Size the actual database separately for administration, other workloads and replacement overlap. This check cannot predict how throughput changes if each worker has fewer connections.

## How to interpret the output

The report uses the validated manifest. Match `sourceDigest` against `isa corpus check matrix.ndjson`. It includes the full maximum worker seconds for the input with all retries. The result omits the program, examples, routes, logins, database address and secret references. Keep the report with the staging review.

* **Initial team.** Assume an otherwise empty workspace, maximum permitted mission slots, every necessary human approval, enough ready assignments and no previous retries. Take the smallest of job count, available worker slots and the mission ceiling. If large missions are disabled, the ceiling cannot exceed 1,000. The calculation reserves any dedicated publisher allocation separately.
* **At risk.** Assume the lost replicas are as busy as possible. Multiply their count by slots per replica, capped by the initial team. All interrupted attempts could require replacement. Expired attempts and queued replacements earn no activity credit.
* **Uninterrupted.** Subtract the at-risk assignments from the initial team. Compare that number with the target before granting fresh work. The retry allowance must also cover every at-risk assignment.
* **Alternative.** On a shortfall, the tool checks equal or smaller per-replica slot counts with the same resource requests and settings. It chooses the fewest worker replicas that satisfy the arithmetic, then the smallest slot count per replica. It validates the proposed plan, including database connections. It leaves all files unchanged. Inspect the resource increase and run `isa stage-review` across workspaces before approving any change.

| Result | Next step |
| --- | --- |
| No findings, exit 0 | Run the proposed trial. Passing establishes only an arithmetic condition. |
| `too_few_jobs` | Review whether the approved input contains enough distinct independent work. |
| `mission_limit` | Check maximum workers, the large-run policy and the publisher allocation with the owner. |
| `worker_slots` | The task replicas alone cannot reach the requested team size. |
| `worker_loss` | Too few of the initial assignments could remain uninterrupted. |
| `retry_allowance` | The worst-case loss exceeds the manifest's available retries. |

A nonempty findings list returns a failing exit status even if there is a feasible alternative. Invalid input, a different evaluator or a matrix beyond the workspace's approved workload limits stops the command before reporting a result.

## What still needs a live trial

A successful check cannot promise throughput, supplier access, CPU time, timely heartbeats or spare capacity under concurrent customers. The local [interruption experiment](policy-loss.md) deliberately used differently sized worker processes. This deployment check evaluates the **uniform replicas in one staging plan**. Verify the actual image, checker digest, worker identity, placement and resource quotas on the intended cluster. Confirm realistic failure domains, including several replicas on the same node. Verify activity and completion with [measured tool work](measurements.md) and independent replay.
