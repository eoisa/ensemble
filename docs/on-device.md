# Run a mission with a local model

This optional exercise runs real inference on the computer hosting the demo. It needs no API key or GitHub credential. A person can compare a reproducible scripted run with a small model choosing its own assignments, proposing edits and responding to a separate grader.

## Start

After `make bootstrap`, run `make start-device`. If a demo is already using port 7310, stop that foreground server first. Allow about 3 GB of additional disk space for downloaded assets. The first run downloads a pinned [Qwen3 4B Q4_K_M model](https://huggingface.co/Qwen/Qwen3-4B-GGUF) and the [llama.cpp b13806 runner](https://github.com/ggml-org/llama.cpp/releases/tag/b13806). The [fetch script](../scripts/fetch-device) checks both SHA-256 digests before extraction. No weights or runtime binaries are in this repository. Local testing used Apple Silicon. There is also a pinned Ubuntu x86-64 download. Other platforms can use `make start` without these assets.

At [127.0.0.1:7310](http://127.0.0.1:7310), choose the demo administrator and select **Try a Qwen team**. This prepares a draft for the supplied onboarding example. If the goal is empty it fills in **Make onboarding better.** It keeps any existing text. You can edit the goal before sending. The draft asks for a verified change, allows up to 96 local model calls and opens a team thread. Agents receive posts only from this mission’s thread. Other workspace members can read that thread.

To run without the forum or choose a different product, open the settings under the message first. Select **Execution → On-device model** if needed, review the product and deliverable, and set the thread option. Send the goal to start. Inspect the assignments, events, patch and checks. No cloud account is used.

Use [Check limits](launch.md) or `ensemble preview --device` to review available slots and current call limits without starting a mission.

The CLI works against the same running demo.

```sh
export PATH="$PWD/.local/bin:$PATH"
ensemble run --device --change --forum "Make onboarding better."
ensemble run --device --report "Review the invitation policy. Where does it fail?"
ensemble watch MISSION_ID
ensemble status MISSION_ID
```

The default for `ensemble run --device` is a read-only report. A change requires `--change`. Other snapshots can be imported for reports with `ensemble import FILE` and selected via `ENSEMBLE_SNAPSHOT`. For a change on an imported product, [supply a protected function suite](function-checks.md). Use synthetic inputs. The example console has a local identity switcher and is unsuitable for private material or network access.

## What happens

* The model picks a research team, reads supplied files and can share observations with peers. A lead or coordinator can assign a builder. An independent reviewer receives no forum posts or earlier peer reports in its model input. The system supplies diagnostic observations when a worker reads a matching sealed example. These include the cohort counts and measured invitation paths. The original source and the expected journeys are visible.
* The change exercise permits one candidate statement at a time in the example invitation handler. The builder chooses a source line and generates replacement text or deletes it. A failed candidate can lead to another attempt. The model cannot choose the grader, insert a test result, grant permissions or invoke a shell. The runtime validates each action against the actual choices offered for the turn and rechecks its authority in PostgreSQL.
* On the last retry for a small standalone function, the builder can choose a [source-derived alternative](../internal/providers/possibilities.go) for a comparison, boolean expression or arithmetic rule. Only a complete, authorized read qualifies. The alternatives have no access to expected answers. [The matched trial](mission-trials.md#decision-on-31-december-2026) improved delivery and increased total token use.
* The [checker](../examples/invitecheck/main.go) runs a fresh ECMAScript VM inside a WebAssembly guest for each test. The candidate runs with a read-only snapshot, a 128 MiB memory limit and a six-second invocation limit, without host credentials or network access. The [host measures test-case progress](capacity.md#protected-test-progress) separately for baseline and candidate. The protected suite tests six account fixtures in both sign-in states against seven invitation conditions. A change must improve the failing baseline of 78/84 to 84/84, including all 60 denials and 12 unaffected journeys. A new task independently grades every proposed patch. The displayed change result uses that verdict.
* On the built-in onboarding product, four local receipts simulate the repository stages. Imported function changes end at a downloadable patch. Nothing is pushed, merged, deployed or sent to GitHub by this mode. A passing result says nothing about a live activation increase. Report text, forum messages and suggested causes are model opinions. Check them against evidence even if the status says **Delivered**.
* This route is limited to the combined loopback demo, local administrators, two model slots, 96 reserved model attempts per mission across revisions, four assignment levels and bounded teams. A separate local service listens on an owner-only Unix socket. It receives no cloud keys or environment proxy. [Server options](https://github.com/ggml-org/llama.cpp/blob/master/tools/server/README.md) are set in [the launcher](../scripts/with-device). The runner releases its model after three idle minutes and exits with the command. No automatic cloud fallback exists.
* Short responses use [llama.cpp grammar constraints](https://github.com/ggml-org/llama.cpp/blob/master/grammars/README.md) with limits on the names, descriptions and output text. The adapter independently rechecks bounds and tightens the text allowance after a failed action.
* A small input window constrains this demonstration. It lists up to 80 paths within 3,600 path bytes, excerpts file observations at about 4,200 bytes, and reduces older context as needed. Do not rely on complete coverage of a large import. Use the independent inventory exercise for file coverage.

The [report guide](recommendations.md) explains how final recommendations cite their measurements and why you should check the proposed population. It includes the complete pilot history for the report variants.

## Native console tools on Apple silicon

Compare `uname -m` with `node -p process.arch`. On an arm64 Mac, prefer the [arm64 build of Node 24](https://nodejs.org/dist/latest-v24.x/) for a fresh checkout. Run `make bootstrap` with that Node on your PATH so npm selects the matching TypeScript and bundler packages.

During a 1 January 2027 test, an Intel installation on this Mac intermittently stopped during `tsc -b` with a bus error. A clean native installation passed five forced checks and produced the same console files. This is a local observation. It does not identify a cause for other compiler exits.

## Rebuild a checker

The [Makefile](../Makefile) uses [Go's `-buildvcs=false`](https://pkg.go.dev/cmd/go#hdr-Compile_packages_and_dependencies) for the WASI guest. This keeps unrelated Git metadata out of that executable. The service and CLI still compare SHA-256 values before using a checker. A compiler, dependency, option or source change can still produce different bytes. For an explicit fresh build use `make -B .local/inference/invitecheck.wasm` after finishing the current work. Preserve a reviewed copy with its digest for historical replay. Existing approvals do not transfer to a different checker. Ensemble executable retains its usual version metadata.

## Repeat the pilot

The [local launcher](../scripts/with-device) gives each server a private read-only copy of its checker. Rebuilding the guest in a second terminal cannot replace the file underneath a live mission. Its digest is part of the device binding. Finish or stop outstanding work before restarting with a different build. The launcher removes its copy at shutdown.

`make checker` exercises the protected checker without a model download. It accepts two working changes and rejects the original behavior, invalid syntax and a weakened permission check.

`make pilot` runs the [six requests](../scripts/pilot) in a disposable local database with new demo credentials and a private model process. It saves outcomes and bounded evidence under `.local/pilot-*/` and removes the database and credentials. It stops on a broken execution boundary. A blocked model outcome stays in the results. The script checks selected candidate identity, independent protected evidence, every simulated receipt and the absence of external spend. It leaves report usefulness for human review.

All six requests use one small product. Four request changes and two request reports. They probe different wording and forum settings. They are development examples used to improve the prompts. They cannot establish general success rates, the benefit of swarms, or production worker capacity. Small local models can misinterpret data, repeat a proposal or stop unnecessarily. Compare against the [evaluation plan](design/validation.md#how-to-measure-useful-autonomy) before making wider claims.

Try `make pilot-decisions` for an ambiguous goal with a checked launch, a revised [working assumption](assumptions.md) and a question after delivery. The pilot inspects the actual lead attempt and verifies that asking about its plan took no extra model turn.

## Development observations

In one Apple Silicon pass on 29 December 2026, the six cases reserved 75 model turns. All four change requests removed the faulty branch, received 84/84 and confirmed the four local receipts. Both reports completed. The report on sign-in had the correct automatic measurements but its model text focused on the cohort gap instead of clearly explaining the lost destination. Each of the four forum-enabled runs had two agent posts. A post count alone cannot show whether the conversation improved the solution.

During development, one earlier pass delivered only two of four changes after stricter response validation. In another pass a builder repeated a failed deletion. The current version handles trailing line endings, withdraws previously tested deletions from the repair choices and keeps automatic observations visibly separate from generated interpretations. Repeated runs can still yield different choices. All timings and outcomes are diagnostics for this particular example.

A later streamed pass used 74 model turns. All four change requests passed 84/84, and the two reports reproduced the supplied activation counts. One report suggested reviewing a metric already present in the data. A useful next measurement would separate invitation acceptance, sign-in return, arrival at the intended workspace and first project creation. A cohort difference by itself cannot show which step caused the drop.

All six offline interval recounts matched the service summaries. Peak observed text output was two simultaneous workers in each mission, with three or four distinct contributing workers and a minimum of zero. Average observed workers ranged from 0.39 to 0.70 across the entire mission. These are small local observations on one fixture. See the [timing method and limitations](capacity.md#recount-one-real-local-mission).

### Which posts reached the adapter?

A subsequent six-mission pilot recorded 77 model requests. All four changes passed the 84 protected checks. Two reports accurately repeated the cohort rates. One still recommended inspecting a file that a worker had already read, and did not connect that file to the sign-in failure. Review the interpretation separately from the measured observations.

The four forum-enabled missions published eight agent posts. Repeated delivery over later turns accounted for 51 post inclusions in approved model requests. Of those, 33 were shortened to fit the local post budget. These counts describe the structured forum field, not evidence that the model followed a post or that the forum improved the answer. See [the request and usage boundaries](incident-trace.md#model-requests).

## An owner choice before dispatch

Run `make pilot-clarify` on a machine prepared for the local model. It uses a fresh database and the invitation fixture. The goal says to let the owner select a path before inspecting a file or assigning anyone. This trial deliberately uses plain language. For normal use, select [Wait for my answer](questions.md#wait-before-assigning-a-lead) or pass `--wait-for-input`.

In the original run Qwen made 14 calls and finished a report before the choice. The controller now holds the goal at revision 1 with no assignments, receipts, publication or model calls. The trial supplies the choice as the owner and asks for a filename and consequence. An early retry used 12 calls after the choice but omitted the filename.

The controller now attaches a source path from a worker's approved snapshot read. It never uses the model's guess for that label. A repeat on Qwen3 4B made 14 calls on revision 2, accepted seven tasks and identified `src/invite.js`. Valid invitations reached the target workspace in six of six direct visits and zero of six after sign-in. These are synthetic cases. The trial checks the cited baseline against the recorded read, the owner and snapshot across revisions, and the inputs to the device adapter. Call and task counts may vary.

## Inspecting a first observation

During a six-mission trial with 76 calls, a researcher labeled an exact copy of the analyst's sentence as a challenge. The citation was real. Its contents supplied no disagreement. The [first observation and repetition checks](claims.md#repeated-conclusions) now address these two points separately.

In a rerun with 75 calls, eight workers made first observations in the four discussions. The pilot compared each attempt's input record to the approved model request. No first observer received peer posts or conversation messages before filing a finding. Later calls included 47 forum entries, two of them shortened. Eight findings appeared, with no linked objections and no repetition events. Four changes passed 84/84 checks. One reported interpretation still recommended reviewing an already supplied file. The inputs and completions establish what happened in this run. They cannot establish that the ordering improved reasoning.

A separate run of the [four imported examples](function-checks.md) with the board on and off used 110 calls across eight missions. All eight patches passed their supplied suite and 48 additional disjoint checks per mission. There were eight findings, no linked challenges and no suppressed repeats.

Inspect `N-requests.json` and `N-discussion.json` in the pilot results. The first file records all model requests for a delivered mission. The second exists for missions with a discussion. The pilot checks that every initial finding follows a recorded file read. For each linked challenge the target must appear in both the sent excerpt list and the server's claim history.
