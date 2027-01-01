# Verify a change to an imported JavaScript function

The local model can propose a one-statement change per builder across a small JavaScript project when the workspace supplies a brief, source files and independent examples. This is a bounded development workflow for synthetic inputs on a private machine. A verified outcome is a downloadable patch. It creates no GitHub actions, even simulated ones, for these imports.

## Try a product

After `make bootstrap` start `make start-device` or `make start-full`. In the console choose **Workspace → Import JSON snapshot** and select [setup.json](../examples/setup.json) or [a prepared Git snapshot](intake.md). Review the file, then choose **Import to workspace**. Create a mission with **Product source → Workspace setup**, **Execution → On-device model** and **Deliverable → Verified change**. Try “Make workspace setup smoother.” Open **Evidence** to see the measured groups, protected suite ID, attempts and selected change. Look under **Activity** for measured worker intervals and rejected attempts.

The same workflow is available in another terminal. Copy the returned snapshot ID and mission ID into the commands below.

```sh
export PATH="$PWD/.local/bin:$PATH"
ensemble import examples/setup.json
ENSEMBLE_SNAPSHOT=SNAPSHOT_ID ensemble run --device --change --forum "Make workspace setup smoother."
ensemble watch MISSION_ID
ensemble patch MISSION_ID > .local/setup.patch
ensemble evaluate examples/setup.json .local/setup.patch
```

The last command needs the checker built by `make checker` or `make start-device`. It uses no service, database, inference or credentials. A positive result requires a failing original and every example passing on the candidate. A negative result or malformed patch exits unsuccessfully. Compare the returned original, candidate, suite and checker digests with the approved records. The offline output describes the local inputs. An input file can be replaced, so keep the original identifiers separately.

### Use the compiled checker for one review

```sh
ensemble evaluate --compiled examples/setup.json .local/setup.patch
```

Choose this explicitly when you want the same compiled checker as a batch, for example to compare an expensive review with the default interpreter. Compilation can take longer than the checks for a small patch. Optional `--holdout FILE.json` uses that module with fresh instances for the owner checks. Compilation happens once for this command and the module closes on return. A timeout cannot trigger a switch or a retry. The per-invocation limit stays at six seconds. The [test notes](owner-trials.md#larger-trial-previews) describe a timeout under instrumentation.

### Recheck a local set of patches

To review several independent patches with the same operator-owned checker, prepare one JSON object per line. Each line contains a complete `source` and the literal text of one `patch`. A filename inside the request never loads another file.

```sh
umask 077
jq -c --rawfile patch .local/setup.patch '{source: ., patch: $patch}' \
  examples/setup.json > .local/checks.ndjson
ensemble evaluate --batch .local/checks.ndjson > .local/grades.json
```

Provide 1 to 512 rows, at most 32 MiB total, in a regular file. The per-row limits are 5 MiB for the line, 4 MiB for the source and 128 KiB for the patch. No network, database or model is required. The command compiles the checker once. It checks the module digest again for each row and runs every baseline and candidate in a fresh instance. Complete the candidate list **before** adding any private checks. Never return their inputs or scores to an agent that can still change its candidate.

The report includes `inputSHA256` over the exact file bytes, the `verified` count and one receipt per input in `grades` in the original order. A valid regression still gets a receipt. Exit status is zero only when all entries pass. Invalid input or a checker failure aborts the batch without a report. A caller must check both the status and the report, including count, order and digests. This is a local audit. It does not approve any delivery. Use [owner checks](owner-checks.md) for a separate, private delivery decision.

## Write a small contract

```json
{
  "name": "Trial passes",
  "base": "trial-v1",
  "brief": "A pass is valid for exactly 14 days. Day zero is the first day. Reject negative days and days 14 and later.",
  "files": {
    "src/pass.js": "function valid(days) {\n  if (days < 0) return false;\n  return days <= 14;\n}\n"
  },
  "checks": {
    "path": "src/pass.js",
    "function": "valid",
    "cases": [
      {"args": [-1], "expect": false},
      {"args": [0], "expect": true},
      {"args": [13], "expect": true},
      {"args": [14], "expect": false},
      {"args": [15], "expect": false}
    ]
  }
}
```

* Give the model the expected behavior in `brief`. Keep the tests under `checks`. The source must have one named entry function in an editable `.js` file of at most 3,200 UTF-8 bytes and 100 line breaks. It should be self-contained and deterministic. No imports, packages, browser or Node APIs are supplied. Other files can provide context. Optional [measurements](measurements.md) remain separate from tests.
* Supply 2–96 distinct input tuples with one to eight scalar values and at least two different expected outputs. Use booleans, integers from −9,007,199,254,740,991 to 9,007,199,254,740,991 or strings of up to 256 UTF-8 bytes. The suite can use up to 64 KiB after encoding. Objects, arrays as arguments, missing values, nulls and fractions are rejected. Include ordinary cases, guardrails and boundaries. Use a new snapshot when changing tests.
* An edit can replace or delete a single unique line. The line must be a short `if`, `return`, `const`, `let` or `var` statement with a single trailing semicolon. Before grading, the adapter preserves indentation, line endings and the original quotes on an unchanged simple return literal. The adapter can also add a missing final semicolon to an eligible replacement. The exact candidate is checked after formatting. No formatter or fixer changes it after the verdict.
* The builder has to read the target file. On that read the [isolated guest](../examples/invitecheck/sample.go) can show current outputs for a fixed set of generated inputs. Its request contains only the approved path and function name. It derives the number of arguments from the source. These probes can be outside the intended domain or happen to match test inputs. They provide no target values, verdict or timing credit. A generated note that quotes a file cannot substitute for the read receipt. If a change to a simple guard fails, one available retry can flip its Boolean condition or include or exclude equality at the numeric boundary. It can only try the same line and skips already submitted variants. If an action is invalid, a [repair tool](../internal/providers/repair.go) can offer up to eight untried edits. It can change a simple comparison or flag, scale an expression by a constant already returned in the file, or add or subtract a missing argument. The model selects a proposed edit, including when there is only one available. Every candidate goes through the full checker. These helpers limit the problem to a small set of possible repairs.

## Test an event object

Import [signup.json](../examples/signup.json) through **Workspace → Import JSON snapshot**. The function receives a single object representing a checklist update. A verified visitor who finishes exactly the required number of steps should be allowed to continue. Test that boundary with these two rows, among others.

```json
{
  "objectFields": ["verified", "completed", "required"],
  "path": "examples/intake/finish.js",
  "function": "canFinish",
  "cases": [
    {"args": [true, 2, 2], "expect": true},
    {"args": [false, 2, 2], "expect": false}
  ]
}
```

With `objectFields` present, the first case calls `canFinish({verified: true, completed: 2, required: 2})`. Without that field the usual positional call is `canFinish(true, 2, 2)`. Use one to eight distinct ASCII JavaScript names of up to 64 characters. Omit `__proto__`, `constructor` and `prototype`. Keep the same number and order of values in every row, including private examples. Every property and the return value must be one of the supported primitives. Nested data and optional or missing fields are outside this contract.

The checker builds a fresh ordinary JavaScript object using [NewObject](https://pkg.go.dev/github.com/dop251/goja#Runtime.NewObject) and [DefineDataProperty](https://pkg.go.dev/github.com/dop251/goja#Object.DefineDataProperty). Each field is an own, writable, enumerable and configurable property. Neither a host map nor the expected result enters the object. Local builders skip positional probes for this input. The ordered names and all values enter the suite digest. An object request uses a separate envelope, and the host requires an affirmative `objectInput` grade before counting it. Rebuild and pin the checker when upgrading. A positional-only checker cannot certify an object call.

For an end-to-end rehearsal, run `make pilot-delivery-event` in the [on-device environment](on-device.md). It uses the signup example in an isolated copy of the demo product. An independent team tests the same event shape across [all supplied field combinations](check-delivery.md#test-a-delivered-event-handler).

### First delivery with a signup event

On 1 January 2027 the on-device lead chose the checklist in [this two-area survey](results/check-event/events.json). A builder corrected `event.completed > event.required` to `event.completed >= event.required`. The protected score rose from 30 of 36 to 36 of 36. All 12 withheld cases passed after the repair.

We deliberately supplied one wrong expectation. The [first review](results/check-event/rejected.json) stopped at 32,767 of 32,768 and released no bundle. With that expectation corrected, the [second review](results/check-event/accepted.json) passed all 64 jobs. A retry produced identical Git bundle and JSON receipt bytes. A separate [Node reference](../web/scripts/check-named-module.mjs) checked 65,536 results using only the two fixed test programs. The developer's checkout and its caller stayed unchanged.

Run `make delivery-audit` to reconstruct the signup input, verify the recorded digests, check the field order in each page of cases, and replay both results. The example uses one flat object and primitive fields. Nested event objects, framework components and arbitrary dependency graphs remain outside this checker.

## A standalone named export

A checked `.js` file can start with one named export. For example, a consumer can import this function from a module.

```js
export function canFinish(verified, completed, required) {
  if (!verified) return false;
  return completed >= required;
}
```

Set `checks.function` to `canFinish` and `checks.path` to the path in the selected commit. Supply the same scalar examples you would for a plain function. Keep the export line unchanged. An exported function cannot include helper files. Other imported areas of the application can remain outside the selected file set.

This checker accepts one ordinary function declaration beginning with `export function`, with optional leading spaces or blank lines. Imports, top-level setup, default exports, lists of exports, asynchronous functions, generators, loaders and multiple declarations are outside this form. One editable statement is still the default. The [pair mode](#combining-two-statements-in-one-file) has its own limits.

The [guest](../examples/invitecheck/entry.go) parses the declaration inside the isolated runtime, checks the name and evaluates it in a strict lexical scope. This keeps the function off the global object. The stored source, model input, patch, Git commit and approvals use the original bytes with the export intact. See the [ECMAScript export grammar](https://tc39.es/ecma262/multipage/ecmascript-language-scripts-and-modules.html#sec-exports), [strict mode for modules](https://tc39.es/ecma262/multipage/ecmascript-language-source-code.html#sec-strict-mode-code) and [Goja’s syntax tree compiler](https://pkg.go.dev/github.com/dop251/goja#CompileAST).

The adapter tests the selected function. It cannot certify that the rest of the application bundles or that another runtime implements every JavaScript feature in the same way. Run the normal repository checks before merging. Rebuild the checker and rerun the source review on upgrade. Earlier four-file [comparison runs](calendar.md) use a [separate pinned checker](../scripts/testdata/guest-768d0446) reproduced from its original source.

### One exported checklist rule

Run `make pilot-delivery-module` with the local model on a supported Mac. It creates a disposable repository with `package.json`, a caller importing `canFinish`, and a checklist step that fails at exactly the required number of completions. The team can change only the selected source. Keep model work separate from the independent checks.

On 1 January 2027 the team preserved the named export and changed `completed > required` to `completed >= required`. The original 30/36 became 36/36. The private score went from 10/12 to 12/12. The [first review](results/check-module/rejected.json) withheld the Git bundle on a single deliberate disagreement in 32,768 additional examples. The [second review](results/check-module/accepted.json) on the same mission matched all 32,768 after the owner corrected the rule. All 64 jobs on each side were independently replayed. A retry returned the same receipt and bundle bytes. The base checkout stayed clean.

A [separate Node check](../web/scripts/check-named-module.mjs) required both files to equal the two fixed fixtures byte for byte. It imported only the fixtures, tested 32,768 inputs on each, and counted 96 failures before and zero after. This check is specific to the example. It does not evaluate arbitrary proposed code on the host. The saved source and [approved input template](results/check-module/additional.ndjson) can be checked without a model using `make delivery-audit`.

## What is protected

Only the demo administrator can import suites or start on-device work. A hosted deployment rejects the `checks` field. Use [operator-approved WASI profiles](connected.md) for connected work. You can [detach the tests](connected-portfolio.md) into a private file and import the selected source separately. Restrict the demo to loopback and use synthetic, non-sensitive data. The local identity switcher offers no protection from other users of that computer.

The original snapshot stores the examples separately from product files. The browser overview returns the case count. A change request fixes the target, entry function, optional helper list, count and digest. The lead, builder, reviewers and forum do not receive the suite. Only the appointed verifier gets the original cases. Their digest is included in its immutable input record. Edited or incomplete inputs cannot settle a different job. The examples are excluded from file exports and patches.

The [host](../internal/sandbox/check.go) passes the immutable suite through [WASI standard input](https://pkg.go.dev/github.com/tetratelabs/wazero#ModuleConfig) and mounts only the declared files, read-only. The [guest](../examples/invitecheck/function.go) creates a fresh ECMAScript VM per case and calls the function with only the input values for that example, either separately or as a single event. Expected values stay in the guest’s Go code. It compares primitives by type and value without stringifying a model-controlled object. [Goja values](https://pkg.go.dev/github.com/dop251/goja#Value) and [recursion limit](https://pkg.go.dev/github.com/dop251/goja#Runtime.SetMaxCallStackSize) describe those runtime boundaries. The guest has a 128 MiB memory ceiling and a six-second deadline per invocation. Neither the file nor the model chooses the runner or test code.

During verification the guest reports aggregate counts and completion ordinals. Individual grading outputs, expected values and JavaScript exceptions stay out of generated evidence. Counts are feedback and can reveal information across retries. A proposed function can depend on its inputs and an inadequate test suite can approve an incorrect solution. Keep a separate evaluation sample, inspect the patch, and avoid using secrets as tests. The interpreter boundary has not received an independent security review.

### Reuse the checker without reusing a test instance

A connected task worker prepares each distinct approved source checker before accepting work. A separate [verification map](../cmd/ensemble/evaluator.go) binds the compiled module to the configured workspaces. This gives a task worker no authority to run an evaluation corpus. The publisher loads its own owner checks separately. Worker startup can take longer and retain more memory when the deployment pins multiple modules.

When a worker already has a matching [compiled module](https://pkg.go.dev/github.com/tetratelabs/wazero#CompiledModule) open for this workspace, the verifier can use it for the original and the proposed change. Both runs still get separate, unnamed WASI instances, memory, read-only files, input, output and progress counters. The worker authenticates the current module file again and rechecks the contract and candidate. A replaced module fails even if the original compiled code remains available. Direct callers without a prepared module still open a fresh interpreter. A dedicated matrix child is never borrowed for these checks.

To time the two paths after `make checker`, run this from the repository root with the local toolchain in `PATH`.

```sh
ENSEMBLE_TEST_INVITE_MODULE="$PWD/.local/inference/invitecheck.wasm" \
  go test ./internal/sandbox -run '^TestIsolated(Pair|Prepared)Checker$' \
  -bench '^BenchmarkPairVerification$' -benchtime=4x -count=1 -v
```

On one Apple M5 Max development machine, four repetitions of the two-statement example averaged 2.316 seconds per verification with a fresh interpreter and 0.212 seconds when reusing the compiled module. Preparing the evaluator cost 9.808 seconds once, outside that per-verification time. Each iteration checked both versions against all 48 synthetic examples. These times depend on the machine and other work running. They do not predict request latency.

The [tests](../internal/sandbox/pair_test.go) cover the separate and combined grades, concurrent use of the prepared evaluator, a replaced module and attempts to exceed the approved edit scope. An additional run under Go's race detector exceeded the six-second execution limit in the interpreter. The concurrent prepared path passed under the race detector. Both paths passed without instrumentation. Neither execution deadline was raised.

## Reproduce the multi-product pilot

Run `make pilot-products` to start a disposable local service. The [pilot](../scripts/pilot) gives the lead the same four requests twice, alternating which forum setting comes first. The model must work autonomously after launch. No manual resume or corrected hint is used in this run.

| Product | Request | Cases in the original suite |
| --- | --- | ---: |
| [Workspace setup](../examples/setup.json) | Make workspace setup smoother. | 54 |
| [Progress meter](../examples/product-checks/progress.json) | Fix how we communicate progress. | 40 |
| [Shared drafts](../examples/product-checks/titles.json) | Make status clearer in the document list. | 16 |
| [Team seats](../examples/product-checks/seats.json) | Help admins understand how much space is left. | 39 |

For each delivery, the pilot checks for distinct producer and verifier, correct patch identity, zero charges and zero publication effects. It rechecks the export against the original suite, then another 48 examples with disjoint input tuples generated outside the service. It also compares the offline timing recount with the API. It records blocked outcomes and any failure of the extra checks. The extra examples are public development tests. They use the same interpreter, are authored for the same tasks and cannot establish general performance.

### Recorded development pass

In one eight-run pass with the local Qwen3 4B model, all eight missions produced independently checked changes without intervention. There were 59 assignments, 119 model calls, six team posts, five rejected actions and four failed candidates. All eight selected exports passed both the original and the additional examples. The two runs on each product produced byte-identical changes.

| Product | Original | Selected | Additional cases per export | Calls without and with forum |
| --- | ---: | ---: | ---: | ---: |
| Workspace setup | 46/54 | 54/54 | 48/48 | 12 and 14 |
| Progress meter | 27/40 | 40/40 | 48/48 | 15 and 17 |
| Shared drafts | 2/16 | 16/16 | 48/48 | 18 and 18 |
| Team seats | 21/39 | 39/39 | 48/48 | 12 and 13 |

Run `make product-report` to reproduce the grading of the [recorded outputs](results/products.ndjson) without a model or database. It regenerates the second input sets and checks the exact candidate and base hashes. The replay verifies the patches. Call counts, team composition and observed interventions require a new live pilot to measure. Each live run writes a fresh catalog to its own directory under `.local`.

These four tasks informed development. The first two passes each delivered four changes. Incomplete replies, invalid edits and repeated proposals were common. A third pass with sample observations delivered five. The pass above followed the addition of bounded repair choices for invalid actions. Other changes, sampling and execution order can affect results. No general accuracy estimate or forum advantage follows from these runs. A lead can describe a mistaken implementation during planning. Review the selected patch and independent verdict for what was actually delivered.

## Combining several files

Import [return.json](../examples/return.json) and select **On-device model** and **Verified change**. Ask the lead to fix the onboarding failures when people come back from sign-in. In one local run the lead assigned a builder to the expiry rule and another to the destination. The individual changes passed 24 and 47 of 48 checks. The combined patch passed all 48. Download that patch from **Evidence** and use `ensemble evaluate examples/return.json PATH_TO_PATCH` to recheck the selected bytes. Open the source patches under **Combined changes** to see how much each one fixed by itself.

Supply the entry as before. Inside `checks` add a `helpers` array of up to three objects, each with a distinct `path` and `function`. Each helper follows the same file and function declaration limits as the entry point. The array order is significant. The checker loads those scripts into a fresh VM per case, in order, then loads the entry file and invokes only the named entry function with that case’s arguments. All scripts share the same global scope. Keep them deterministic, avoid conflicting globals and make each function independent of files outside that set. No test cases are mounted as files.

A builder receives one of the declared paths. The lead can ask for all affected files at once or assign one. The assignment and input record display the exact editable file. A builder can directly read and edit only its target. The brief, approved forum material and product evidence can discuss the other files. This is an edit restriction within one approved snapshot. Use different workspaces to separate confidential sources.

Each builder replaces or deletes at most one eligible line against the original. The team can [combine separately checked changes](delegation.md#combining-work-from-several-teams) to different files. The checker runs the whole suite each time. The server records the baseline, candidate and total counts independently of generated prose. The on-device planner retains the highest observed individual score per file, offers another attempt on a regression and can test non-regressing changes together. After a failed combination it gives the weakest individual improvement priority for repair. Tied targets remain choices. An individual score can miss an interaction between files, so the final passing check always covers the exact combined bytes.

The [bounded repair tools](../internal/providers/repair.go) can offer a change to an equality boundary in a return statement or an existing comparison against a declared helper call. They can also switch a two-parameter Boolean guard between conjunction and disjunction, or offer a short quoted status from the visible brief for an existing conditional return. These options become available after an invalid request or a multi-file change without an individual improvement. A model selects from untried options, sometimes only one. Generation and a high score on a small suite cannot guarantee general correctness.

### How a builder retries a failed statement

A builder can revisit a line when the same original statement already has an independent grade for this mission, or after repeated invalid attempts. [Arithmetic suggestions](../internal/providers/numeric.go) cover rounding, unit offsets, signs and equality boundaries. [Two-statement work](../internal/providers/paired_numeric.go) can also move an integer boundary one step, switch a clamp or apply a small integer factor from the visible brief to one summand. These rules depend on source syntax, so a mathematically equivalent formulation can defeat them. See the [mission trials](mission-trials.md) for the successes and misses.

Open a builder’s **Inspect inputs** view to check **Repair suggestions in request**. Each receipt names the source path, one-based line number, byte count and SHA-256 digest of the proposed statement as sent, before indentation or quoting adjustments. The server requires the original line in that same request, an authorized local builder and at most eight unique offers totaling at most 720 bytes. The adapter reports the request contents. The digest alone cannot prove what a model read or why it chose an edit. Workers receive neither the protected checker nor the extra evaluation set. An offer gives no permission to bypass verification.

### Three paired development exercises

`make pilot-teams` gives the lead each of the following requests twice. It alternates which forum setting runs first. After each delivery the driver exports the selected patch, checks the component verdicts, repeats the original suite offline and evaluates a second set of 48 different input tuples. The service never receives those extra cases.

| Product | Request | Original | Selected | Model calls without / with forum |
| --- | --- | ---: | ---: | ---: |
| [Invitation return](../examples/return.json) | Fix the onboarding failures when people come back from sign-in. | 23/48 | 48/48 | 14 / 17 |
| [Waitlist](../examples/product-checks/waiting.json) | Make our invitation waitlist work better. | 21/49 | 49/49 | 17 / 17 |
| [Workspace launch](../examples/product-checks/launch.json) | People are getting stuck during workspace setup. Please fix it. | 16/48 | 48/48 | 18 / 20 |

The [first round](results/teams-first.ndjson) completed both invitation runs. Four missions stopped. The waitlist changes missed the equality condition at capacity. The launch changes reversed a condition instead of changing its return status. Those failures informed the repair tools. In the [next round](results/teams.ndjson), all six deliveries passed both suites. This took 103 model calls and 60 assignments. Each pair selected identical changes, with 15 earlier non-passing candidate checks across the six runs. The extra invitation cases use ages different from the first set and rely on the original suite for the exact 30-minute boundary. These are known, narrowly scoped tasks with explicit product briefs. They give no estimate of success on unfamiliar code or evidence that the forum improved performance.

`make product-report` replays the archived patches for both rounds and the earlier four-product pilot without a model or database. It recomputes pass counts. It cannot reproduce the original model decisions or re-evaluate a blocked attempt with no patch.

### When a caller stops using its helper

The lowest-scoring component is not always where another edit will help. In the invitation example a caller replaced a helper call with a second eligibility test. Improving the helper could no longer affect the return path. On a failed combined grade, [the lead](../internal/providers/coordination.go) checks for a removed direct call to a declared helper. It looks for a unique original line and no surviving reference to the name. An ambiguous reference, even in a comment, disables the hint. The builder still reads the exact file and submits a replacement against the original. Every component and combination requires a fresh protected check.

After two consecutive duplicate proposals, a local builder with one assigned file, a complete read, earlier checked work and no remaining suggested edits can report the obstacle to the lead. It cannot satisfy a prerequisite this way. The service records the repeated duplicates, separately from any claim the builder makes. The lead can keep prior changes, try another file or return a blocker when no distinct option remains. This handoff grants no extra attempts, authority or verification credit.

Run `make pilot-redirect` with the [local model](on-device.md) to reproduce a controlled starting state. The test supplies previously proposed edits, checks their scores with the isolated evaluator, and asks the local model for a report, a new assignment, an edit and a combination. It exercises model choices under known conditions. It does not measure how frequently a team encounters the problem or recovers unaided.

## Combining two statements in one file

A single JavaScript function can have two independent faults. In the [workspace entry example](../examples/intake/entry.js), a user who meets only one of two requirements can slip through. The code also lets a user claim a seat at capacity.

Run `make pilot-pair` on a supported [local model installation](on-device.md). The exercise starts a private model and disposable database. It creates a new local Git repository with one authorized source file and an unselected control. The lead gets the request “Make onboarding better.” The [plan](../examples/intake/entry-plan.json) supplies the expected behavior and 48 protected examples. The controller checks the result, exports the patch and compares the entire Git tree from applying that patch with the one in a single-commit review bundle. It makes no remote writes.

For a new local plan, set `checks.pairStatements` to `true`. Omitting the field preserves the ordinary single-statement policy. The setting is part of the test suite digest and the source review. It appears in the CLI preview, the browser import dialog and the source list. This option takes one target and no helper files. A separate [multi-file exercise](#combining-several-files) covers collaboration across files.

Each builder still has to read the file and may propose only one change. To combine results the lead selects two existing patch IDs. The runtime binds them to the current source, generation of work, grants and two separate incomplete verdicts. The [pairing rule](../internal/project/pair.go) requires distinct original lines, one replacement per line, unchanged indentation and line endings, and no existing or repeated replacement line. It rejects deletions, repeated anchors and combining an already combined patch. These are restrictions on source text. The suite, reviewer and execution boundary remain necessary to assess behavior.

The verifier derives the two differences from the original and the proposed result before running the full suite. Neither previous grade can authorize delivery. The CLI repeats reconstruction from the exact patch bytes, including unchanged context, and rechecks the supplied original. For connected mode, [pin this exception separately on the operator’s private verifier](connected-portfolio.md#two-statements-in-one-file).

### Recorded same-file run

In the [recorded trial](results/entry.json) the first proposal replaced the seat check with a second identity condition. It improved the score to 40/48 while removing a safeguard. The independent check rejected it. The next two proposals repaired different lines of the original.

| Candidate | Passing checks | Decision |
| --- | ---: | --- |
| Original | 20/48 | Reproduced both problems |
| Duplicate identity guard | 40/48 | Discarded |
| Wait at capacity | 24/48 | Retained for combination |
| Require verified email and accepted terms | 44/48 | Retained for combination |
| Two selected replacements | 48/48 | Passed a new check |
| Additional 48 input tuples | 48/48 | Rechecked after delivery, up from 20/48 |

The local Qwen3 4B run used 20 model calls and 11 assignments. Two posts stayed on the team thread. An earlier launch stopped before the API was ready under heavy host load. The launcher now waits for the listener before starting authenticated probes. Calls, posts and assignment counts describe this run. They are not predictions for other tasks.

Run `make product-report` to reproduce the grades and Git commit offline. The [replay](../scripts/handoff.py) checks each failed proposal against the original, reconstructs the joint change from the two selected components, confirms 48 additional disjoint input tuples, and recreates the Git commit. It uses no model service. These examples verify behavior on supplied inputs. Customer outcomes would require a separate measurement.

### When a lead stalls before the combined test

In a separate run of the entry exercise, two individually graded proposals were ready. The lead stopped to ask for a repair already proposed. Reopening the assignment also produced an independent forum report. Neither individual proposal could pass on its own.

I reconstructed the lead's first blocked request from the synthetic mission. The original 9,472-byte request matched the saved SHA-256 receipt. I held the job fixed and tried the original turn and the next two turn numbers against local Qwen3 4B. Only the first input in the original group is a reconstruction of the recorded request. These are six isolated decisions, with no tool execution or publication.

| Lead input | Turn 4 | Turn 5 | Turn 6 |
| --- | --- | --- | --- |
| Original | Requested missing input | Privacy alert | Privacy alert |
| Revised, 8,479 bytes at turn 4 | Test pair | Test pair | Test pair |

For this decision the [local prompt](../internal/providers/device_prompt.go) now skips matching plan entries written by the lead on this mission revision. It identifies the reversible test, requests a reason and explicitly reserves the verdict for a separate checker. This only happens once the eligible pair is available. The [regression test](../internal/providers/coordination_test.go) checks that the safety stop, direct report, observations and earlier revisions remain available. No history is deleted from the mission. This small, selected comparison tests one failure mode. It cannot estimate a completion rate or establish whether a forum report was justified.

On the same mission revision, reopening the blocked lead with the revised prompt preserved the two components and the independent report. Two more calls selected the combination and delivered it after a fresh verifier pass. The mission took 23 calls including both manual restarts. A fresh run completed without rescue in 20 calls, with 11 accepted assignments. Both passed 48/48 from a 20/48 baseline. In each case I imported the review bundle into a separate Git repository, checked the tree and reran 48 additional disjoint examples. Those also improved from 20/48 to 48/48. All inputs were synthetic. No live conversion outcome was measured.
