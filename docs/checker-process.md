# Run the matrix checker in its own process

A CPU-heavy checker can interfere with the Go routines that renew leases and receive stops. A dedicated worker can move [matrix evaluation](matrices.md) to one child and retain control of its database session, authority and ledger. This option is off by default. See the [failure experiments](paired.md) for observed tradeoffs.

## Start a dedicated worker

Configure one [workspace and scoped worker login](database-identity.md), the approved evaluator and the ordinary [worker connection](worker-pools.md). For example, with those environment variables already set, run the following command.

```sh
GOMAXPROCS=2 ENSEMBLE_WORKERS=10 ENSEMBLE_MATRIX_CHILD_THREADS=12 ensemble worker
```

* The worker retains the ten slots. One child handles concurrent jobs from those slots and cannot claim new work. The thread setting is the child's Go parallelism limit (1–512). The [Go runtime](https://pkg.go.dev/runtime#GOMAXPROCS) may use additional operating system threads. Size the host for both processes, the guest memory limit per instance and the number of active jobs.
* Use a dedicated `ensemble worker` with one configured workspace, a distinct `ENSEMBLE_POOL_LOGIN` and an approved evaluator. The combined server rejects this option. Under [staging](staging.md), pin `workers.matrixChildThreads` in the reviewed plan. The worker checks the actual environment against it. It affects matrix jobs. Regular tasks, fixed corpora and the offline replay keep their existing execution path. A fixed corpus may require an additional compilation on first use.
* The child requests niceness 10 at startup unless it already has a lower scheduling priority. Both Linux and [macOS](https://developer.apple.com/library/archive/documentation/System/Conceptual/ManPages_iPhoneOS/man2/getpriority.2.html) preserve a stricter inherited setting in the checker. A supervisor running at nice 16 used to make the macOS checker attempt to raise its own priority, which could prevent it from starting. The [subprocess test](../internal/sandbox/priority_darwin_test.go) checks the setting after both a normal launch and an explicit reduction in priority. Treat scheduling as host-dependent. In particular, [Linux can apply niceness to an individual thread](https://man7.org/linux/man-pages/man2/getpriority.2.html). There is no CPU isolation guarantee. Allow for compilation and process startup in a replacement plan. The worker waits up to one minute for the initial handshake.

## What crosses the boundary

The worker [executes the same binary](../internal/sandbox/matrix_process.go) with a fixed internal argument, an explicit environment containing only the parallelism setting, the filesystem root as working directory and two anonymous pipes. It starts before scheduling work. For WebAssembly, the initial exchange sends the authorized checker bytes, digest and slot limit. The child hashes the bytes again, compiles the checker and confirms the binding. For [CEL](policy-checks.md), the child checks the engine and its own executable digest before accepting any work. No external module is sent. See the [Go command environment and pipe handling](https://pkg.go.dev/os/exec#Cmd).

Once a job passes the ordinary authorization gate, the worker sends an opaque request number, the source snapshot, the declared matrix, the manifest and the exact job range. It sends no lease, database URL, provider key, forum history or remote endpoint. The [child](../internal/sandbox/matrix_child.go) rechecks the source hash, matrix rules and range digest. Each WebAssembly invocation sees only its approved inputs and writes a limited outcome. The JavaScript receives no direct channel to the controller.

The child shares the operating-system identity of the worker. Clearing its environment reduces exposure to accidentally inherited credentials. The child is trusted code and is **not a security boundary against a compromised host or checker runtime**. Keep the executable, configuration and module under reviewed operator control. Use separate infrastructure for mutually untrusted workloads.

## Results, failures and clocks

Each completed nonfinal page reports a count. The controller checks that the next count lands exactly on the next page boundary, in order, for the matching request. A final message must account for every page and supply a valid timing record. An invalid frame, broken pipe or dead checker stops the process. A worker detects loss of the child during its readiness loop and drains. It does not silently reroute a matrix to its own CPU.

On cancellation the worker sends the request number and waits up to two seconds for confirmation. A child that fails to confirm is terminated. Closing the worker's input pipe also makes the child exit when the parent is killed. Every interrupted job loses its grade and its timing credit. Recovery of an expired local assignment is subject to the original mission, budget, lease and shared retry rules. A fresh request never resumes at the provisional count.

The [collector](../internal/observed/transit.go) uses elapsed offsets measured inside the checker. A serialized [Go time](https://pkg.go.dev/time#hdr-Monotonic_Clocks) cannot carry its process-local monotonic clock. Let the controller measure duration `P` from sending a request to receiving its final response, and the checker measure duration `C` around the protected computation. The checker must fit inside the controller's interval.

* Reject a nonpositive `C`, a negative `P − C`, reordered records or evidence outside the inner bracket.
* Position the inner interval midway between the earliest and latest possible starts. Add `ceil((P − C) / 2)` nanoseconds to the uncertainty at **each** end of every observed span. A 100 ms difference adds 50 ms at either end. Apply the usual database brackets, clock drift and maximum gap rules as well.
* Drop uncertain or too-short spans. Never bridge a gap over one second with a progress report, reservation, queue wait or communication timestamp. These observations measure completed test activity. They do not prove continuous execution on dedicated hardware.

Run `make checker` for a real process test with four simultaneous jobs, in-flight cancellation, reuse and abrupt death. Run `make test` for the frame, gap, timing and authority checks. Run `make paired-audit` to [recount the published trials](paired.md).

## Larger policy pools

The [policy trials](policy-trials.md) test more than 512 simultaneous evaluations in one process. A worker can request up to 4,096 slots only when all of these conditions hold.

* It starts as a standalone worker with one workspace and its dedicated database login.
* Its matrix evaluator uses `cel-v1`, with checker parallelism fixed at one. The workspace has no model routes, analysis tools, GitHub publisher or repair sandbox.
* Its slot count fits the workspace cap. The staging planner checks the total across all replicas.

The worker still claims bounded batches and the lead still needs every intervening scale decision. The [revocation watcher](worker-pools.md) splits large lists of distinct mission generations into pages under one deadline. [Migration 054](../internal/core/migrations/054_policy_workers.sql) widens the limit for dedicated fleet samples. Recording a sample grants no work.

A larger pool shares one thread among more jobs. It increases the time between completed checks and the impact of a checker failure. Measure both before increasing this setting. [Ten pools of 2,600](policy-trials.md#ten-larger-pools-stopped-during-admission) lost lease renewals. Treat 4,096 as an input ceiling.
