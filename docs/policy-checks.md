# Test a decision before trusting it

A security reviewer has permission to inspect one private discussion for a limited time. Their sign-in is still valid. At the exact instant that permission expires, can they read the discussion?

**No**, unless another independent grant applies. In the [example](../web/public/private-policy.ndjson), a participant can still read as a participant. An administrator inspecting from outside must provide a purpose. A service identity, a suspended account, a foreign workspace and an expired sign-in all fail.

The checker evaluates a proposed rule against a separately supplied decision table. A run can report a difference. It has no authority to open a discussion, grant access, change the live rules or publish to GitHub. Always review the actual application alongside the table.

## Find one incorrect decision

With the [local toolchain](../README.md#run-locally) ready, start in the project directory. This example runs offline with no server. It creates a private directory and changes a single boundary in a copy of the input.

```sh
make build
export PATH="$PWD/.local/bin:$PATH"
work=$(mktemp -d)
sed 's/now < grantEnd/now <= grantEnd/' web/public/private-policy.ndjson > "$work/late.ndjson"
digest=$(ensemble corpus check "$work/late.ndjson" | python3 -c 'import json,sys; print(json.load(sys.stdin)["digest"])')
ensemble corpus explain --matrix-id "$digest" --job 2 "$work/late.ndjson"
```

Job 2 passes 255 of its 256 cases. The unexpected decision is **case 315**, counted from one across the entire matrix. The account is enabled, in the right workspace, outside the thread, has a purpose and holds role 2. The current time equals the grant end (both 1). The session ends at 2. The proposed rule returns true. The table requires false.

`ensemble corpus explain` evaluates the entire requested job, up to 4,000,000 cases. It prints at most three differing inputs unless you set `--sample 1` through `--sample 20`. It includes both the local checker identity and the input digest. Inspect the `differences` count. Successful command execution means the comparison ran, including when it found differences.

For an earlier run, save the grade from **Evidence → Jobs with mismatches** or redirect `ensemble mismatches MISSION [AFTER]` to a file. Then supply `--receipt FILE` with the job number and the **original** manifest digest and source file. This checks the recorded partition, binary and counts against local computation. It rejects a changed input, missing job, duplicate job or different build. A comparison cannot authenticate the origin of a supplied receipt or prove when a worker ran. Keep the receipt and printed examples private.

## What was actually compared

[Common Expression Language](https://cel.dev/overview/cel-overview) lets an application select which inputs and operations an expression may use. Ensemble uses [CEL Go](https://pkg.go.dev/cel.dev/cel-go/cel) with a deliberately small [expression subset](../internal/policy/policy.go). This is the complete decision in the sample.

```text
enabled && sameScope && role != 0 && now < sessionEnd &&
(participant || (purpose && (role == 3 || (role == 2 && now < grantEnd))))
```

The input file is one [matrix definition](matrices.md) with `matrix.engine` set to `cel-v1`, one `.cel` file and result name `allow`. The expected table uses three separate paths for a participant, an outside reviewer and an administrator. The worker expands the first axis fastest. It shares a compiled expression within the checker but evaluates every tuple independently.

| Field | Values |
| --- | --- |
| `role` | 0 service, 1 member, 2 security reviewer, 3 administrator |
| `participant`, `purpose`, `enabled`, `sameScope` | Separate Boolean inputs |
| `now`, `sessionEnd`, `grantEnd` | Each takes values 1 through 4, including equality at the boundary |

The test in [policy_matrix_test.go](../internal/core/policy_matrix_test.go) checks the expression and table against **actual database transactions** on separate workspaces, including membership, session, row visibility and thread access. The 4,096 cases yield **182 allowed and 3,914 denied**. The late-expiry variant above permits six extra reads. `make policy-browser` exercises that variant through a dedicated worker and a 375-pixel browser, downloads a grade, verifies the correction and reproduces the error with the service shut down. Inputs are synthetic. This test covers read decisions. It does not cover every posting, retention, investigation or promotion rule.

For larger timing grids with `n` ticks, the same example has `64 × n³` distinct tuples. There are `n(n−1)/2` strictly valid time and session-end pairs. Six participant choices and one outside administrator choice work with any grant end. The outside reviewer needs both expiries strictly later than the current time. The expected number allowed is therefore

```text
7 × n × n(n−1)/2 + (n−1)n(2n−1)/6
```

The [generator](../scripts/policy_cases.py) includes this independent count. The large runs exercise throughput and coverage on real expression calls. For this particular policy many tuples have the same logical outcome. The small transaction test remains the important comparison against actual access control. Enlarging the timing grid alone cannot establish that the policy is right.

## Configure a worker

1. Build and retain one reviewed Ensemble binary for the API, worker, worker child and any later offline grade reproduction. Run `ensemble corpus policy-digest` on that build. The SHA-256 covers the **executable**, including its build and embedded console. A new build needs a new review. Cross-platform builds can differ.
2. Select the `evaluator` in the workspace configuration. Replace the placeholder below with the returned digest. Omit `module`. Use one engine per workspace configuration. The regular JavaScript checker stays available on workspaces configured for it.
3. Follow the [connected setup](connected.md) and [database identity](database-identity.md) steps, then start the API with `ENSEMBLE_API_ONLY=true`. Use a separate [single-workspace worker](checker-process.md) with its own `ENSEMBLE_POOL_LOGIN`. For the sample, `ENSEMBLE_WORKERS=16 ENSEMBLE_MATRIX_CHILD_THREADS=1 ensemble worker` is sufficient. The child receives the expression and matrix over private pipes. Only the worker holds database authority. Protect the entire worker host, including the executable location.
4. For a [staging plan](staging.md), set `workers.matrixChildThreads` to the reviewed parallelism. The API cannot launch the checker. A CEL evaluator on its own needs no checker volume. Other sandbox modules and analysis tools still require one.
5. Sign in as an administrator. From **Workspace → Protected evaluations**, download the private-thread example and register it. Choose it under **Product source**, inspect the limits and approve the exact matrix before starting the mission. Registration alone starts no worker. Hosted sessions require the [browser for authorization](terminal.md#authority). In a disposable loopback demo configured for CEL, the equivalent commands are `ensemble corpus check`, `ensemble corpus import` and `ensemble run --corpus SOURCE --matrix-id MANIFEST_DIGEST "Check private reads"`.

```json
{
  "evaluator": {
    "engine": "cel-v1",
    "sha256": "REPLACE_WITH_APPROVED_BINARY_DIGEST",
    "matrix": { "cases": 4096, "jobSeconds": 60, "workerSeconds": 960 }
  }
}
```

The [same cost and progress controls](matrices.md#bound-the-cost) apply. The test only runs the configured checker. No model or GitHub credential is needed for the comparison itself. Customer expressions and actual inputs are unavailable to models through this feature.

### Restrictions and evidence

Use one to eight distinct declared Boolean or bounded integer axes. The expression accepts Boolean logic, equality and order comparisons, negation, conditionals and bounded integer or Boolean literals. The parser limits text to 3,200 ASCII bytes. Compilation checks the expression type, allowed operations, syntax tree size and nesting. Each comparison has a CEL evaluation cost limit of 256. There are no macros, arbitrary functions, dynamic access, network operations or user-supplied binary modules in this engine. The checker shares the operating system identity of its parent. Treat both as trusted code.

When reproducing the entire recorded run, use `ensemble corpus replay --matrix-id MANIFEST_DIGEST --plan-id PLAN_ID SOURCE.ndjson TRACE.ndjson` with the original build. Omit `--plan-id` for the full elapsed trace. The checker refuses a replacement module. A successful replay confirms the supplied grades. Timing requires independent evidence from the original trusted runners.

## Cost of one protected comparison

The evaluator now keeps a typed argument view per assignment. A page computes its initial combination from the absolute offset, then advances the axes that change. A separate buffer prevents a caller's edits to the returned values from changing the next decision. The independent index lookup still checks sampled positions, including carries and both ends of a 30,000-job schedule. A separate test checks 64,000 results against the original CEL map binding and rejects incorrect input types even on skipped branches.

On an Apple M5 Max, Go 1.27.5, arm64, one Go execution lane, the comparison time fell **27.5%** by median. Each timed sample ran job 17,981 once with 1,618,241 examples. The order alternated between the two builds each round. Both used the same [benchmark](../internal/sandbox/policy_test.go), including inputs, CEL evaluation, reference comparison, progress records and yields. Compilation, the database and process communication are outside this time.

| Build | Nanoseconds per comparison, five samples | Median | Allocations per job, median |
| --- | --- | ---: | ---: |
| [Original](https://github.com/eoisa/ensemble/tree/e6f2f03) | 319.5, 317.5, 347.3, 300.8, 306.8 | 317.5 | 9,479,615 |
| Typed inputs and incremental axes | 230.2, 230.6, 225.1, 222.2, 231.2 | 230.2 | 5,145,557 |

To compare, copy only `internal/sandbox/policy_test.go` into a disposable checkout of `e6f2f03`. Run the same command in both trees.

```sh
GOMAXPROCS=1 nice -n 8 go test ./internal/sandbox -run '^$' \
  -bench '^BenchmarkPolicyComparisons$' -benchtime=1x -count=5 -benchmem
```

Run `go test -race ./internal/policy ./internal/workset` for the correctness checks. This single-assignment result cannot establish fleet speed, overlap or a second customer's response time.

## Concurrency

The [measured trials](policy-trials.md) extend the same expression across larger grids, record progress by assignment and replay every decision after shutdown. New policy measurements [split progress at gaps over 500 ms](policy-trials.md#a-half-second-limit). Use `make policy-audit` to check the records offline under their individual declared limits. The largest profiles use [dedicated pools](checker-process.md#larger-policy-pools) with one checker thread each.

### What limited the worker count?

Open [Inspect by second](capacity.md#find-a-shortfall) on a completed, measured policy run, use `ensemble capacity recount --timeline` on its export, or run `make policy-audit`. Look for the first shortfall and a breakdown of the time below target. The recount divides that time into three groups, in this order.

1. **Too few jobs left.** Once enough jobs have passed the end of their final accepted grants, even assigning all remaining jobs cannot hit the target.
2. **Too few grants.** Enough jobs remain, but too few of their final accepted grants overlap. This can happen during startup or replacement. Earlier interrupted work earns no credit.
3. **Too little verified progress.** Enough grants overlap, but fewer workers have qualifying activity. Check gaps in work and clock uncertainty.

The sweep uses nanoseconds on the original timeline. A grant ending at a boundary stops counting there. A replacement starting at that boundary counts immediately toward grants and needs its own progress to count toward activity. The three times must sum exactly to the missed interval total. They describe the recorded evidence. Determining why workers stalled still takes a separate investigation.

### Should a worker yield more often?

Keep the current eight decisions between voluntary yields. A four-decision turn shortened the median p95 gap by 29% but completed only 91.08% as many comparisons per second. It fell short of the 92% throughput floor set before the test.

| Decisions between yields | p95 gap | p99 gap | Worst gap | Comparisons per second |
| ---: | ---: | ---: | ---: | ---: |
| 8 | 169.620 ms | 169.669 ms | 169.685 ms | 809,367 |
| 4 | 120.639 ms | 120.647 ms | 121.265 ms | 737,205 |
| 2 | 173.725 ms | 173.747 ms | 173.750 ms | 526,886 |

Each cell is the median of six samples. In each sample, 500 workers started together on one low-priority executor with `GOMAXPROCS=1`. They covered 2,097,152 distinct comparisons. We timed the release through the last return, then ranked each worker’s longest gap between verified comparisons using Go’s [monotonic clock](https://pkg.go.dev/time#hdr-Monotonic_Clocks). All six orders of the three variants ran once on the same Mac, alongside a replay and local inference. No worker in these small trials saw a gap over 500 ms. A full interruption run also has competing pools, lost leases, delayed starts and uncertainty in clock alignment.

The promotion rule required at least a 15% reduction in p95, no increase in p99 or worst gap, 92% or more of baseline throughput and no lost comparisons or excessive gaps. A qualifying variant would still need a rehearsal and a full capacity trial.

`make policy-turns > fresh.json` uses a temporary [Go build overlay](https://pkg.go.dev/cmd/go#hdr-Compile_packages_and_dependencies) to vary only the interval between [scheduler yields](https://pkg.go.dev/runtime#Gosched). `make policy-audit` verifies the [recorded samples](results/policy-turns.json), input, driver, three source digests and the resulting decision without rerunning the benchmark.
