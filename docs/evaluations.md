# Run and independently recheck a protected evaluation

Use this workflow when you know the cases every worker should evaluate. The controller registers the program and expected answers before scheduling. A lead divides numbered jobs among coordinators. Each worker tests one group in an isolated checker. No language model, external service, post, patch or pull request is involved. Keep using the [onboarding mission](../README.md) for problems where agents choose what to investigate and edit.

## Try it locally

After `make bootstrap`, run `make start-checks` for the demo with a checker. `make start-device` and `make start-full` also enable evaluation. The demo is for synthetic material on loopback only.

1. Open **Workspace → Protected evaluations**. Download the [sample file](../web/public/seat-checks.ndjson), choose it and select **Register corpus**.
2. In a new mission, open **Practice run → Product source** and choose **Seat availability**. The execution mode and number of jobs follow the file. The objective labels the run. Changing it cannot change the program or requested work.
3. Optionally select **Measure activity over a fixed window** before starting. **Team** shows assignments and grants. **Evidence** shows the two program and checker fingerprints, the entire corpus fingerprint and jobs with unexpected results. **Activity** separates graded jobs from timed intervals.

For an open question, an administrator can also [offer several approved packages](choose-evaluation.md) to a local model. The same [fixed measurement window](choose-evaluation.md#one-clock-for-the-whole-offer) can cover any one of the approved options.

For a reproducible larger example, use the local demo administrator from a second shell. Save the IDs shown by the first two commands that contact the service.

```sh
export PATH="$PWD/.local/bin:$PATH"
ensemble corpus example --waitlist --jobs 256 --cases 8 > .local/invitations.ndjson
ensemble corpus check .local/invitations.ndjson
ensemble corpus import .local/invitations.ndjson
ensemble run --corpus SOURCE_ID --measure 1 --after 0 --seconds 5 "Check waitlist priority"
ensemble status MISSION_ID > .local/issued.json
ensemble watch MISSION_ID
ensemble mismatches MISSION_ID
ensemble activity --planned MISSION_ID
ensemble intervals --planned MISSION_ID > .local/trace.ndjson
```

Record the plan ID from `mission.measurement.id` and keep the original file separately. The original `activity.planned` event contains the same ID. Recheck the results without the database, service or credentials.

```sh
ensemble capacity recount --plan-id PLAN_ID --corpus .local/invitations.ndjson .local/trace.ndjson
ensemble corpus replay --progress --plan-id PLAN_ID .local/invitations.ndjson .local/trace.ndjson
```

Recount checks the ordered corpus, identity, assignment count, one receipt per completed group, checker identity in the plan, tally and overlap. Replay also runs the exact program and examples using your own copy of the checker and compares **each group's pass count**. A mismatch fails the command. The default `--workers 4` can be set from 1 to 16. Use `--module PATH` for another trusted local copy of the pinned module. The trace cannot select a file on your machine.

A successful replay means the grades reproduced. An evaluation that found product bugs can replay successfully. Look at `result.coverage.finished.passed` versus `cases`, `passing` versus `jobs`, and the separate `meetsOverlap` result. For a run with no plan use `ensemble intervals MISSION_ID` and omit `--plan-id`. Replay requires all jobs. Recount also accepts a partial terminal run and reports incomplete coverage.

For a finite product of argument values and an independent Boolean rule, see [input matrices](matrices.md). That format uses a single bounded definition, requires an explicit confirmation of the manifest and executes each assigned range in pages.

## Grade one job before launch

An operator with the approved file and checker can reproduce one numbered job before starting a mission, or compare a saved grade after delivery. This works for explicit cases, JavaScript matrices and [CEL policies](policy-checks.md). No server, customer model account, worker grant or GitHub connection is involved.

This example generates a small synthetic file locally and uses the checker built from this checkout.

```sh
make build .local/inference/invitecheck.wasm
export PATH="$PWD/.local/bin:$PATH"
file=.local/seat-probe.ndjson
ensemble corpus example --jobs 4 --cases 8 > "$file"
manifest=$(ensemble corpus check "$file" | python3 -c 'import json,sys; print(json.load(sys.stdin)["digest"])')
checker=$(python3 -c 'from pathlib import Path; import hashlib; print(hashlib.sha256(Path(".local/inference/invitecheck.wasm").read_bytes()).hexdigest())')
ensemble corpus grade --manifest-id "$manifest" --checker-id "$checker" --job 3 "$file"
```

For an imported file, compare the manifest and checker digests to the independently approved values. A hash computed from an unfamiliar file alone cannot establish approval. Job numbers start at 1. Review the job's case count and runtime limit before running it. This executes the entire selected group, including every page of a matrix shard. The command accepts no implicit approval. For a different trusted WASI checker use `--module PATH` with its expected digest. For CEL use the approved `sha256` from `ensemble corpus policy-digest` with no module argument.

* A `source` of `local_job` describes the one local grade. Compare `grade.passed` to `grade.count`. A completed check can show differences. This command makes no statement about other jobs or worker activity.
* Add `--receipt PAGE.json` before the filename to compare a page previously exported by `ensemble mismatches`. Each row must name an entry from the same input, name the approved checker and report at least one difference. Job numbers must increase without duplicates. Only the requested job is rerun. A successful comparison returns `local_job_matches_supplied_grade`. The page itself is operator-supplied evidence. Independent provenance and timing still require separate checks.
* A changed input, checker, receipt, interrupted job or partial result produces no grade. The output includes digests and counts. It omits program text, examples and provider data. Use `ensemble corpus explain` for policy counterexamples or `ensemble corpus replay` to compare an entire run.

## How to supply cases

Use UTF-8 NDJSON. The first line is a definition, then exactly one object per numbered job. Each line is a single JSON object. Job numbers start at one and follow file order. The following valid file evaluates four independent cases.

```jsonl
{"name":"Remaining seats","base":"sample","brief":"Subtract active seats from capacity.","files":{"src/seats.js":"function remaining(cap, used) { return cap - used; }"},"path":"src/seats.js","function":"remaining","provenance":"Synthetic counts created for this example","authorized":true,"jobs":2,"cases":4}
{"cases":[{"args":[4,3],"expect":1},{"args":[4,4],"expect":0}]}
{"cases":[{"args":[8,7],"expect":1},{"args":[8,2],"expect":6}]}
```

* Supply only material you have permission to process. The provenance label is workspace visible. The administrator attests permission with `authorized: true`. Ensemble cannot verify a licence, real-world relevance or independence of the oracle.
* Use one named JavaScript entry function in a permitted `.js` path. For explicit examples you may include up to three additional helper files. Give `helpers` as an ordered array of pairs like `{"path":"src/eligibility.js","function":"eligible"}`. Include the entry point and every declared helper in `files`, with no extras. Each must use a distinct name and path, at most 3,200 bytes and 100 line breaks. The checker loads helpers in order. Matrix jobs still require a single file. See [the invitation flow](check-delivery.md#check-a-change-across-two-files). Include a short brief of up to 4 KiB. Use a pure function. There are no JS host APIs for sockets or commands.
* Each group has 2–96 cases, at least two distinct expected outputs and a canonical size of up to 64 KiB. Each case takes 1–8 string, boolean or exact integer arguments and expects a single such value. Strings are limited to 256 bytes. Integers must fit within ±9,007,199,254,740,991. Comparison uses strict equality. Exceptions during calls fail the case. Invalid setup, missing progress or a guest timeout blocks the evaluation.
* The entire file may contain up to 35,000 jobs, one million cases and 32 MiB, with up to 96 KiB per line. Declared counts must match the complete upload. Duplicate argument tuples anywhere fail registration, including aliases like `0` and `-0`, changed answers and reordered JSON fields. Semantically equivalent inputs with different values can still represent redundant work.
* The application stores protected groups separately. Neither the program nor the arguments, expected values, exception text or returned JS values are in the UI, messages or exported trace. Other workspace members can see metadata, aggregate scores and group identifiers. Digests of low-entropy inputs may be guessable. Protect both source and trace.

## Controls and receipts

The administrator must be freshly authenticated at registration and launch. An upload is checked before reading the file and again at commit. A process accepts one upload per tenant and two total. Parsing takes place outside the workspace lock. A retry using the same idempotency key and canonical manifest returns the original registration. Changed inputs conflict. A service identity or linked terminal cannot perform these actions in hosted workspaces. Use the browser there.

Each lead assigns disjoint ranges to at most 40 children. An individual worker only receives the function and one registered group. Regular grant, slot, approval, heartbeat and stop controls still apply. The mode cannot receive a new objective, request money or fall back to another provider. A pause preserves settled grades and invalidates the original clock plan. Resume can reissue unfinished work. Database uniqueness prevents two accepted results for the same job. Parents verify complete adjacent ranges. The root checks the running tally against its children and a separate query over the original jobs and immutable grades before delivery.

A host measures strictly ordered check completions. A fast job can finish with zero countable time. Only one accepted attempt per job can contribute measured work. The core excludes coordination, startup, queueing, settlement, repeated or expired attempts, long gaps and clock uncertainty. The [counting rules](capacity.md) apply even to a completely correct run. Timed activity is estimated from observations. A trace does not authenticate the collector, prove hardware usage or rule out a compromised service or checker.

| Operation | API |
| --- | --- |
| Register | `POST /v1/workspaces/{space}/corpora` with `Content-Type: application/x-ndjson` and `Idempotency-Key` |
| Start | `POST /v1/workspaces/{space}/missions` with `{"mode":"evaluation","snapshot":"SOURCE_ID","goal":"Check the waitlist"}` and optionally `measurement` |
| Inspect | `GET /v1/missions/{id}` returns the registered profile and current tally |
| Review mismatches | `GET /v1/missions/{id}/mismatches?after=NUMBER` returns 24 groups and an optional next position after delivery |
| Measure and export | `GET /v1/missions/{id}/activity` and `GET /v1/missions/{id}/intervals` support `?window=planned` |

For a hosted worker, build the trusted module using `make .local/inference/invitecheck.wasm`. Pin an `evaluator` object on the workspace with `module` set to an absolute operator-controlled path and `sha256` set to the lowercase file digest. Follow the [deployment procedure](deployment.md) to review and install changes. Mount the matching file read-only on each worker. The API-only process needs the approved profile. The demo-only `ENSEMBLE_EVALUATOR` shortcut does not apply to hosted workers. Grant no one who submits jobs control of the checker, its configuration, workers or storage.

Workers share compiled checker code by digest within one process. Every listed job or matrix page instantiates a fresh anonymous WASI instance, with read-only in-memory source, six seconds of execution time and at most 128 MiB of guest linear memory. Each case creates a new JS VM. The host tracks job progress separately. Size worker pools for guest memory **and** runtime overhead. Run workers inside a dedicated isolation boundary with external CPU, memory and egress controls before considering untrusted input. See the [wazero concurrent instantiation example](https://github.com/wazero/wazero/blob/main/examples/concurrent-instantiation/main.go) and [runtime settings](https://pkg.go.dev/github.com/tetratelabs/wazero#RuntimeConfig).

## Repeat the drills

To repeat the evaluation with separate workers and a mid-run interruption, use [the process drill](processes.md#repeat-the-interruption).

Run `make corpus-report` for 128 jobs and `make corpus-scale` for 35,000. Both create a separate local database and synthetic identities, run the ordinary service with 12 process slots and a second workspace, and keep the receipts under an ignored `.local/corpus-…` directory. They use no model credentials. Both first switch two individual grades without changing the total or count of failing jobs. A structural recount accepts these consistent totals. A fresh replay must reject them.

For the final replay of each corpus, matrix or recovery drill, the runner first stops the test API and worker processes and removes their login files. A separate CLI rechecks every grade with the local evaluator, input and exported trace. Its environment contains only the executable search path, the private results directory as home and the checker path. The earlier negative control also runs without service credentials. This tests that reproduction is independent of the running service. It cannot authenticate the original clock or establish that a reported process loss occurred.

The waitlist drill compares a JavaScript sort-and-select implementation with a separate Go oracle counting how many valid invitations rank ahead of a position. Each synthetic queue holds 64 invitations with member priority, waiting time, tie order and withdrawals. Each job tests eight positions, including at least one accepted and one denied. The drill compares whole-run and predeclared windows with separate CLI recounts, checks cross-customer denial, and replays all grades outside the server. It fixes a 25,000-worker target over 1,800 seconds starting ten seconds after creation. This intentionally exceeds the local process limit. A successful drill must report the shortfall.

## One full local run

On December 30, 2026, the waitlist drill on a single 18-core M5 Max with 64 GB of memory completed all 35,000 jobs, with 903 coordinator assignments and 36,806 settled turns in total. The process allowed 12 workers and reserved one slot for the other customer. All 280,000 examples matched. The independent replay matched all 35,000 group grades. The swapped-grade control failed replay as intended. The [machine-readable summary](results/waitlist.json) includes the plan, hashes, completed work and observed overlap.

| Window | Seconds | Jobs with timed work in window | Mean active | Peak | Minimum |
| --- | ---: | ---: | ---: | ---: | ---: |
| Whole run | 271.940 | 35,000 | 4.103 | 11 | 0 |
| Predeclared | 1,800 | 34,558 | 0.613 | 11 | 0 |

**The 25,000-worker test failed throughout the planned window.** The first 442 workers' intervals fell outside the window. Early completion left the rest of the window empty. Replaying a correct answer earns no extra concurrency credit.

Job cost matters. In a separate development run, 35,000 shorter seat checks covered 560,000 examples in 134.293 seconds. All grades reproduced. Only 32 jobs produced measurable intervals after conservative timing deductions, and at most two overlapped. A count of assignments, tests or leases cannot substitute for measured work. Neither run establishes hosted throughput or what a mixed team of model users could sustain.

The [multi-process interruption drill](processes.md#full-interruption-drill) repeats the 35,000-job waitlist test with three worker processes and a replacement. All five interrupted jobs recovered and all 280,000 checks reproduced. Peak observed overlap was 20 and the minimum was zero.
