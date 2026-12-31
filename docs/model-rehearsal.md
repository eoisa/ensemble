# Give the connected workflow to a local model

What happens when an actual model decides which actions to take in the [two-customer rehearsal](connected.md#rehearse-without-credentials)? Five fresh runs completed the same small task. The result is a reproducible development exercise with a narrow source and a clear brief. It gives no estimate of success on an unfamiliar product.

## Try it

Run `make hosted-model` after [local setup](../README.md#run-locally). This optional target downloads the [pinned model and runtime](on-device.md) on supported Apple Silicon Macs or x86-64 Ubuntu hosts. The measurements below used a Mac. The local runner may use substantial memory. No customer data, payment account or external login is needed. The test stops the model and drops its temporary database when it finishes.

The owner submits **Make onboarding better.** The [workspace snapshot](../examples/snapshot.json) asks for the invited workspace to survive sign-in with membership and consent still required. It supplies one policy file. The [protected checker](../examples/checker/main.go) runs the original and the proposed change.

* The same signed browser login flow, independent API stores, settings change, cross-customer denials, scoped database login and worker retirement as `make hosted` are exercised over loopback HTTPS.
* The gateway builds real provider request bodies using synthetic accounts. The lead uses the Responses format. The builder uses Messages. The [test transport](../internal/publication/mission_test.go) checks the selected credential and the committed digest of each actual request before handing the system and user strings to [one local Qwen3 4B model](../internal/publication/model_inference_test.go) over a private Unix socket. It passes no HTTP headers or account credentials. Neither external model service is contacted.
* The test asks for a JSON object with sampling temperature zero. There is no action script, patched answer or role-specific output grammar. The model's reply and observed token counts go back through the appropriate simulated response envelope, validation and settlement. The local tokenizer and synthetic rates cannot predict another provider's bill.
* The application controls the independent checker and the publication broker. A simulated repository accepts the expected change, reports a successful check and loses the acknowledgement of the issue comment. The broker reads the result back. The test independently checks the selected artifact, all four effect receipts, the exact patch downloaded over HTTPS, worker attribution and accounting. No remote branch, pull request or comment is created.

## What failed during development

| Trial | Outcome |
| --- | --- |
| 1 | The lead copied the placeholder role “allowed role”. Authorization rejected it. |
| 2 | After explicit role names, 29 replies included the same placeholder progress note. The driver stopped after 40 model calls. |
| 3 | One builder passed verification. A separate reviewer repeatedly misused the file commands. The controller blocked the mission. |
| 4 | The model used five calls and the simulated service delivered. The test failed because it expected the lead to specify an ID even for a single candidate. |
| 5 | The lead duplicated an already successful assignment. The new builder repeatedly proposed changes without its own valid read. The controller blocked it. |
| 6 | With the passing IDs available and a separate check for the single-candidate rule, five calls completed delivery. |

The [connected instructions](../internal/providers/context.go) now supply allowed role names, a bounded read action for a lone source file and up to four recent passing patch IDs. They exclude candidates associated with recorded CI failures. For a small clear change the lead can choose one builder. An integration suggestion requires distinct checked components with disjoint edits. All decisions still pass through server authorization.

The [controller](../internal/core/scheduler.go) rejects a connected note matching an entry in the same assignment's history after whitespace and case normalization. It also compares a fork's exact ordered team, dependencies and targets to the last successful fork by that parent in the current revision, generation and correction round. Changing just the plan narration does not start another team. A revised assignment can proceed. A failed independent verdict also lets its parent retry the same task with a different implementation. The controller still rejects a duplicate candidate. The [older evidence regression](../internal/core/integration_test.go) caught an initial version that suppressed these legitimate retries. Rejections are charged and feed the failure limit. These tests cover exact repeats. Paraphrases, reordered teams and cycles across different parents can still consume budget.

## Five further runs with the repeat checks enabled

Every run took the same five model actions. The lead read the file and delegated to one builder. The builder read it and changed one value. A separate WebAssembly verdict raised the passing count from **2/3 to 3/3**. The lead requested delivery. All five leads omitted the optional candidate ID. Each time the controller found exactly one submitted patch, required its passing verdict and used its ID in every publication receipt.

| Trial | Input tokens | Output tokens | Simulated microdollars | Test seconds |
| ---: | ---: | ---: | ---: | ---: |
| 7 | 4,275 | 208 | 10,630 | 10.60 |
| 8 | 4,270 | 225 | 10,790 | 9.86 |
| 9 | 4,260 | 224 | 10,760 | 10.09 |
| 10 | 4,255 | 206 | 10,570 | 11.12 |
| 11 | 4,262 | 202 | 10,544 | 9.99 |

The Go test durations exclude model startup, dependency installation and database creation. Each test used a new database and identities. The five tests shared a local model process. Each settled six attempts across three assignments, performed 47 repository authorization checks and recorded five simulated mutations. The synthetic bill is two microdollars per input token plus ten per output token. All holds cleared.

A [separate database test](../internal/core/loop_test.go) supplies **two passing patches**. An omitted ID leaves the mission running with no effects. Either explicit choice returns its own evidence. The test also submits a false deployment claim. The resulting answer uses the selected verdict and states that live impact is unmeasured. This last test controls the actions directly. The five model runs do not establish that Qwen can reliably select between alternatives.

## Put two different models on the same mission

Run `make hosted-joint-mixed` after the [local setup](../README.md#run-locally). This opt-in test downloads the usual pinned runner and 4B model plus the [5.03 GB 8B weights](https://huggingface.co/Qwen/Qwen3-8B-GGUF/blob/7c41481f57cb95916b40956ab2f0b139b296d974/Qwen3-8B-Q4_K_M.gguf). Allow memory for both servers and the checker. The second model has SHA-256 `d98cdcbd03e17ce47681435b5150e34c1417f50b5c0019dd560e4882c5745785`.

The fixture uses the [two-file invitation return](connected-portfolio.md#two-files-with-the-local-model). It sends the lead, coordinator and analyst roles through the Responses test transport to Qwen3 4B. Builders and reviewers use the Messages test transport with Qwen3 8B. Only roles that receive work consume tokens. The independent automated checker is separate from both model servers.

The test checks provider headers and request shapes before copying the instruction and prompt to the matching local model. It requires two distinct private Unix sockets. Each server runs offline, receives no provider header and must return the expected model name and a complete usage receipt. The two sets of request counts must reconcile to their respective transports. A local negative test returns a normal-looking response from the wrong model and requires rejection.

This exercises model routing and independent accounting with synthetic accounts and a simulated GitHub installation. The reported token counts are local measurements. The two models are from the same family. This cannot establish real provider prices, agreement between independent vendors or reliability on unseen products. The normal device workflow still uses its single pinned 4B model.

### The mixed run

On 31 December 2026 both builders read their own files. Neither individual change fixed the whole flow. The lead asked the checker to test both together. The original 23 of 48 passing invitation cases rose to 48 of 48. The exercise applied the selected patch from its verified download to a clean Git tree. It confirmed four simulated publication receipts across five repository writes. The two accounts made seven measured inference requests.

| Route in the test | Model serving the request | Role exercised | Requests | Input tokens | Output tokens |
| --- | --- | --- | ---: | ---: | ---: |
| Responses | Qwen3 4B | Lead | 3 | 5,962 | 125 |
| Messages | Qwen3 8B | Builder | 4 | 3,974 | 88 |

The test ledger settled ten assignments at 22,002 simulated microdollars. The two accounts use test prices and no provider received a request. One successful handoff says little about which mix works best on unfamiliar tasks.

To repeat with separate task and publisher identities, run `make hosted-split-mixed`. This variant also checks the [additional owner examples](connected-portfolio.md#require-extra-owner-checks-before-github-contact) in three isolated runs. It compares a deliberately wrong expectation, an unexpected change to the review file and an unchanged passing suite.

On 31 December 2026 the split rehearsal completed all three runs. An earlier invocation had stopped at the local command guard before loading either model. The guard now recognizes the two literal rehearsal commands. It still rejects arbitrary two-model commands.

| Extra owner checks | 4B lead calls | 8B builder calls | Simulated GitHub result |
| --- | ---: | ---: | --- |
| Wrong expectation | 3 | 4 | No requests, grants or writes |
| Changed review file | 3 | 4 | No requests, grants or writes |
| Unchanged passing suite | 3 | 4 | Five writes and four confirmed steps |

The passing case used 9,887 input and 200 output tokens. The two-file change took the invitation flow from 23/48 to 48/48. Git applied the exported patch and the two service identities were retired separately. All three cases used local inference and isolated disposable databases. This does not measure customer charges.
