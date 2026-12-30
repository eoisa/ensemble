# Verify a change to an imported JavaScript function

The local model can repair one statement in a small JavaScript function when the workspace supplies a brief, a source file and independent examples. This is a bounded development workflow for synthetic inputs on a private machine. A verified outcome is a downloadable patch. It creates no GitHub actions, even simulated ones, for these imports.

## Try a product

After `make bootstrap` start `make start-device` or `make start-full`. In the console choose **Workspace → Import JSON snapshot** and select [setup.json](../examples/setup.json) or [a prepared Git snapshot](intake.md). Review the file, then choose **Import to workspace**. Create a mission with **Product source → Workspace setup**, **Execution → On-device model** and **Deliverable → Verified change**. Try “Make workspace setup smoother.” Open **Evidence** to see the measured groups, protected suite ID, attempts and selected change. Look under **Activity** for measured worker intervals and rejected attempts.

The same workflow is available in another terminal. Copy the returned snapshot ID and mission ID into the commands below.

```sh
export PATH="$PWD/.local/bin:$PATH"
isa import examples/setup.json
ISA_SNAPSHOT=SNAPSHOT_ID isa run --device --change --forum "Make workspace setup smoother."
isa watch MISSION_ID
isa patch MISSION_ID > .local/setup.patch
isa evaluate examples/setup.json .local/setup.patch
```

The last command needs the checker built by `make checker` or `make start-device`. It uses no service, database, inference or credentials. A positive result requires a failing original and every example passing on the candidate. A negative result or malformed patch exits unsuccessfully. Compare the returned original, candidate, suite and checker digests with the approved records. The offline output describes the local inputs. An input file can be replaced, so keep the original identifiers separately.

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
* Supply 2–96 distinct input tuples with one to eight scalar arguments and at least two different expected outputs. Use booleans, integers from −9,007,199,254,740,991 to 9,007,199,254,740,991 or strings of up to 256 UTF-8 bytes. The suite can use up to 64 KiB after encoding. Objects, arrays as arguments, missing values, nulls and fractions are rejected. Include ordinary cases, guardrails and boundaries. Use a new snapshot when changing tests.
* An edit can replace or delete a single unique line. The line must be a short `if`, `return`, `const`, `let` or `var` statement with a single trailing semicolon. Before grading, the adapter preserves indentation, line endings and the original quotes on an unchanged simple return literal. The adapter can also add a missing final semicolon to an eligible replacement. The exact candidate is checked after formatting. No formatter or fixer changes it after the verdict.
* The builder has to read the target file. On that read the [isolated guest](../examples/invitecheck/sample.go) can show current outputs for a fixed set of generated inputs. Its request contains only the approved path and function name. It derives the number of arguments from the source. These probes can be outside the intended domain or happen to match test inputs. They provide no target values, verdict or timing credit. A generated note that quotes a file cannot substitute for the read receipt. If a change to a simple guard fails, one available retry can flip its Boolean condition or include or exclude equality at the numeric boundary. It can only try the same line and skips already submitted variants. If an action is invalid, a [repair tool](../internal/providers/repair.go) can offer up to eight untried edits. It can change a simple comparison or flag, scale an expression by a constant already returned in the file, or add or subtract a missing argument. The model selects a proposed edit, including when there is only one available. Every candidate goes through the full checker. These helpers limit the problem to a small set of possible repairs.

## What is protected

Only the demo administrator can import suites or start on-device work. A hosted deployment rejects the `checks` field. Use [operator-approved WASI profiles](connected.md) for connected work. Restrict the demo to loopback and use synthetic, non-sensitive data. The local identity switcher offers no protection from other users of that computer.

The original snapshot stores the examples separately from product files. The browser overview returns the case count. A change request fixes the target, entry function, count and digest. The lead, builder, reviewers and forum do not receive the suite. Only the appointed verifier gets the original cases. Their digest is included in its immutable input record. Edited or incomplete inputs cannot settle a different job. The examples are excluded from file exports and patches.

The [host](../internal/sandbox/check.go) passes the immutable suite through [WASI standard input](https://pkg.go.dev/github.com/tetratelabs/wazero#ModuleConfig) and mounts only the target file read-only. The [guest](../examples/invitecheck/function.go) creates a fresh ECMAScript VM per case and calls the function with just that example’s scalar arguments. Expected values stay in the guest’s Go code. It compares primitives by type and value without stringifying a model-controlled object. [Goja values](https://pkg.go.dev/github.com/dop251/goja#Value) and [recursion limit](https://pkg.go.dev/github.com/dop251/goja#Runtime.SetMaxCallStackSize) describe those runtime boundaries. The guest has a 128 MiB memory ceiling and a six-second deadline per invocation. Neither the file nor the model chooses the runner or test code.

During verification the guest reports aggregate counts and completion ordinals. Individual grading outputs, expected values and JavaScript exceptions stay out of generated evidence. Counts are feedback and can reveal information across retries. A proposed function can depend on its inputs and an inadequate test suite can approve an incorrect solution. Keep a separate evaluation sample, inspect the patch, and avoid using secrets as tests. The interpreter boundary has not received an independent security review.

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
