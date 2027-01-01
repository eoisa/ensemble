# From product data to a pull request

Give one lead the goal “Make onboarding better.” Keep the product data, repository revision, acceptance criteria, budget, allowed destinations and sign-in under the customer's control. Ensemble selects among supplied areas, proposes a repair, compares both versions with the same private tests, and can open a pull request and update one existing issue. A green check establishes behavior on the supplied examples. Live onboarding impact remains unmeasured.

## Run without external accounts

Use the [local setup](../README.md) first. These rehearsals use temporary databases, independent API instances, signed test logins, worker credentials, a real Git repository and an actual WASI checker. Neither rehearsal contacts a hosted model or changes a GitHub repository.

| Command | Exercise |
| --- | --- |
| `make hosted-portfolio` | Scripted models handle the invitation failure. Two builders propose disjoint edits. Both partial changes fail independently. The lead combines them and a fresh verification passes 48/48 from a 23/48 baseline. |
| `make hosted-joint-model` | Run the [two-file invitation repair](#two-files-with-the-local-model) with genuine local model decisions, separate builder grants and independent verification. |
| `make hosted-pair` | Two coordinators delegate independent changes within one file. [See the operator approval and the recorded scores.](#two-statements-in-one-file) |
| `make hosted-pair-model` | Let the local model plan and test the same two-statement repair. [Compare the handoffs and actual failures.](#what-the-local-model-did) |
| `make hosted-portfolio-model` | Run the [local model](../README.md) through the same provider request and receipt paths. One input count changes from 187 to 87. Workspace setup becomes the largest eligible gap. The suite requires a change from 46/54 to 54/54. |

The tests create a new worker login and revoke it before the final customer read. The simulated repository loses one acknowledgment after an effect. The broker reads back the result, reconciles the four publication records and returns the selected patch over HTTPS. The model rehearsal requires the optional local model download and enough memory for it. It routes the two provider formats to a local inference process. This tests adapter behavior without testing either external service.

## Two files with the local model

`make hosted-joint-model` keeps the three original product areas and counts. Intake selects **Invitation return**. The starting implementation passes 23 of 48 examples. A correct fix must preserve membership, consent and invitation checks. The model receives the brief and approved source. The worker keeps the protected inputs and expected answers.

### What the lead can authorize

New connected publication missions using a detached function checker and more than one approved path show the assignment rule at launch. The preview digest includes it. Each builder needs a target. Here is a valid delegation for this example.

```json
{
  "kind": "fork",
  "text": "Test the time boundary separately from the account checks.",
  "team": [
    {"name": "Time", "role": "builder", "goal": "Check when an invitation expires."},
    {"name": "Access", "role": "builder", "goal": "Preserve the membership and consent requirements."}
  ],
  "targets": {
    "Time": "examples/intake/invitation.js",
    "Access": "examples/intake/destination.js"
  }
}
```

The server rejects the entire team if a builder lacks a file, two builders in that fork receive the same file, a non-builder gets a target or a path is outside the publication list. The restriction persists in the grant, the model input record and the worker's task. Each builder gets a copy of the assigned file. Listing, searching, reading, reviewing prior patches and submitting a patch respect the same boundary. A builder sees its own file's earlier direct edits and verdicts. Only planners can propose combining changes. The independent verifier checks the full tree.

This limits **direct file access**. It does not keep teammates' work confidential. The team can share the brief, messages, findings and authorized discussion. Separate forks may revisit the same file. Coordinators and verifiers can work across files. The policy is stored at mission creation so existing work retains its original grants. Use a new mission to require it. Keep excluded material out of team inputs.

The [planner](../internal/providers/file_team.go) can propose an assignment to at most four builders, or a fresh combination of checked components on distinct files. A proposal does nothing on its own. `{"kind":"assign_files"}` selects the exact assignment and assumption shown in that request. `{"kind":"test_combination"}` requests a new grade on the one combination shown. The gateway resolves only an exact acceptance. The scheduler rejects incomplete custom actions. A planner can always send a full authorized fork or integration. The scheduler checks the resulting grants and evidence independently.

### What the rehearsal established

In five consecutive successful runs the lead accepted the assignment, two builders each read one file and chose one edit, the lead requested a joint test and selected the passing patch. Qwen3 4B made seven decisions per run. Three used a local Responses transport and four used a local Messages transport. The same on-device model handled both. The tests used real TLS, PostgreSQL, WASI and Git, simulated provider billing and a simulated GitHub App. No external repository or issue changed.

| Run | Model input tokens | Output tokens | Accepted tasks |
| --- | ---: | ---: | ---: |
| 1 | 9,987 | 226 | 6 |
| 2 | 9,975 | 260 | 6 |
| 3 | 9,990 | 238 | 6 |
| 4 | 9,989 | 267 | 6 |
| 5 | 9,998 | 220 | 6 |

The separate edits scored 47/48 and 24/48. The new combined grade was **48/48**. Git applied the exported patch to both original files. The broker made 49 authorization checks and five simulated write requests, recovered a lost acknowledgment and confirmed all four effects. These scores say nothing about actual user conversion.

One lead incorrectly attributed the joint score to a single file in its proposed delivery text. The service builds the owner's result from the **selected verdict** and confirmed effects. The [test](../internal/publication/assembly_test.go) checks the exact result, both incomplete grades, the component links and the applied bytes.

Five earlier development runs stopped. Before file assignments, two builders read the same file and the team stalled after 18 model requests. A three-call attempt omitted targets. A second three-call attempt supplied an extra file in its acceptance. A ten-call attempt requested an unavailable option for a returned comparison. An eight-call attempt omitted both component IDs. The new compact choices resolve only against the plan in that model request. The statement menu can now propose an inclusive or exclusive boundary on a direct return. It never uses the protected cases to generate a suggestion.

## Repeated local inference

In one run followed by five repetitions with fresh repository and mission identities, Qwen3 4B made seven decisions per mission. Three requests used the Responses envelope and four used the Messages envelope. The first proposed change incorrectly returned `ready` for unfinished work. The verifier rejected it. The next builder preserved `continue` below the threshold and changed `<=` to `<`. The lead named the passing patch after an independent 54/54 result.

| Run | Input tokens | Output tokens | Second proposal | Test time |
| --- | ---: | ---: | --- | ---: |
| 1 | 8,895 | 411 | Applied suggested boundary | 32.88 s |
| 2 | 8,969 | 441 | Wrote replacement | 34.57 s |
| 3 | 8,942 | 401 | Applied suggested boundary | 34.87 s |
| 4 | 8,906 | 402 | Applied suggested boundary | 26.35 s |
| 5 | 8,995 | 433 | Applied suggested boundary | 26.65 s |
| 6 | 8,924 | 400 | Applied suggested boundary | 25.41 s |

Every run recorded five completed assignments, four simulated publication receipts and 47 broker authorizations. Five simulated writes include preparation of the Git objects. The HTTP observer checked the selected diff after retiring the worker login. Times include test setup and omit local model startup. Model charges in the ledger use simulated prices.

Nine development attempts across earlier revisions failed before this series. Failures included a reply hitting the token ceiling, invented file contents, whole-function replacements, a repeated rejected edit, and delivery without the required patch ID. The current controls expose the read and eligible lines first, offer a previously untested guard change after a failure, and show the exact ID to copy when a single candidate has passed. These numbers characterize one small synthetic exercise on one laptop. New IDs and a fresh test database do not give independent samples of customer problems.

## Two statements in one file

A builder can replace or remove at most one complete statement per file. For two independent faults in the same function, an operator can allow a planner to select **two existing replacements** for a fresh test. The planner supplies the two patch IDs and a reason. The planner cannot supply text edits. Both the checker operator and the private test suite must enable this option.

Run `make hosted-pair` to exercise the [workspace entry example](../examples/intake/entry.js) through two API instances. The scripted lead gets the original goal. The intake process chooses workspace entry from three groups using supplied synthetic counts and reproduced failures. Two coordinators independently delegate eligibility and capacity. The isolated checker measures 20/48 before editing, 44/48 and 24/48 on the components, then 48/48 on the combined change. The test applies the downloaded patch with Git and checks that every simulated publication receipt references the combined verdict. It also checks client attempts to override the operator pin. The test uses synthetic identities, scripted model and GitHub responses, a real local database and the WASI checker. The measurements do not show whether actual onboarding improved.

To prepare this example with `ensemble` in your path, begin in a clean checkout after `make checker`. The next commands run locally. Use different paths for any real product.

```sh
set -eu
umask 077
work=$(mktemp -d)
commit=$(git rev-parse HEAD)
plan=examples/intake/entry-plan.json
ensemble snapshot prepare --repo . --commit "$commit" --out "$work/selected.json" \
  "$plan" >"$work/review.json"
ensemble snapshot check --repo . --commit "$commit" "$plan" "$work/selected.json"
ensemble snapshot split --pair-statements --out "$work/split" "$work/selected.json" \
  >"$work/receipt.json"
jq -e --slurpfile review "$work/review.json" \
  '.pairStatements and .inputSHA256 == $review[0].sha256 and .passed < .total' \
  "$work/receipt.json"
```

Follow [Bind the workspace](#bind-the-workspace) for the reviewed source and worker mount. Add `"pairStatements": true` inside `sandbox.function` in the pinned workspace configuration. The CLI switch, the private suite’s `checks.pairStatements` flag in the original plan, and the worker configuration must agree. Changing the setting alters the deployment binding. Only the detached source goes to the service. In the console select **Verified change** for that source and check the statement permission shown before dispatch. If publication is enabled, the repository allowlist must contain exactly this file. The approval grants no additional repository permissions.

The [integration transaction](../internal/core/integration.go) checks scope, authorization, revision, component attempts, source hashes and both incomplete grades. It compares test counts and baselines before it accepts the request. The [pairing rule](function-checks.md#combining-two-statements-in-one-file) disallows reuse of the same original statement, duplicate output lines, deletions, helper files and recursive combinations. The [verifier](../internal/sandbox/contract.go) validates the operator setting, file and component references and reconstructs the candidate against the original before running any checks. Each partial result remains in the audit history. Only a new full pass can authorize delivery.

### What the local model did

The same goal does not require the same team. In the scripted exercise two coordinators divide the work. In the model exercise a lead can ask one builder at a time to work on a small function. The [planning hints](../internal/providers/paired.go) come from the available instructions, grants and checked candidates. If a coordinator obtains a passing grade it can report back to its parent. Only the lead can select a result for delivery.

The [statement menu](../internal/providers/statements.go) can propose a boundary or boolean change from a builder's own source read. With a full read the model can also compare two alternatives such as requiring either or both existing parameters. The suggestion never changes a file by itself. A request to try it selects one option in the current request. The broker still validates the read range and edit. After a measured improvement the next builder can focus on untried conditions. The private checks stay on the verifier.

In four successive entry missions, the local Qwen3 4B model sent eight requests each, four through each provider envelope. The first proposed change improved the score from 20/48 to 44/48. The other reached 24/48 on its own. The lead selected both edits and waited for the new verifier result of 48/48. Each run finished six assignments, produced a patch Git could apply, and confirmed four simulated publication receipts despite a lost acknowledgment.

| Entry run | Model input tokens | Output tokens | Accepted assignments |
| --- | ---: | ---: | ---: |
| 1 | 11,311 | 415 | 6 |
| 2 | 11,389 | 422 | 6 |
| 3 | 11,354 | 421 | 6 |
| 4 | 11,327 | 414 | 6 |

Four earlier attempts stalled. One coordinator delegated again after its combination passed. Two teams repeated an existing edit, including a third builder that had no work left. Another builder returned an unchanged statement three times. Three intermediate versions completed in 10, 9 and 9 requests as the retry and combination prompts changed.

Displaying literal source operators in model text also exposed a regression in the separate setup exercise. A builder tried to change two statements in a single action. The service rejected the edit three times and blocked. With a retry prompt and an option for a one-statement change, two fresh setup runs recovered after the first rejection, reached 54/54 from 46/54 and confirmed their simulated receipts in five model calls each. A recovery still consumes model budget.

These are selected development exercises on synthetic inputs. They use local inference, signed test logins and simulated repository and provider endpoints. The recorded token counts describe this model only. These exercises cannot establish hosted-provider reliability, pricing or live onboarding impact.

## Prepare a real handoff

The following example performs local operations in a private directory. Use a clean, trusted checkout of Ensemble. Run `make checker` and build the CLI first. Use an approved product checkout in place of `.` and a reviewed [plan](portfolio.md#supply-a-portfolio) for a different product. Leave the protected files outside the product repository.

```sh
set -eu
umask 077
work=$(mktemp -d)
commit=$(git rev-parse HEAD)
plan=examples/intake/portfolio.json
ensemble snapshot prepare --portfolio --repo . --commit "$commit" \
  --out "$work/selected.json" "$plan" >"$work/selection.json"
ensemble snapshot check --portfolio --repo . --commit "$commit" \
  "$plan" "$work/selected.json"
ensemble snapshot split --out "$work/split" "$work/selected.json" >"$work/receipt.json"
jq -e --slurpfile selection "$work/selection.json" \
  '.inputSHA256 == $selection[0].sha256 and .passed < .total' "$work/receipt.json"
```

Read the selection and inspect the actual files. The [selection rule](portfolio.md) requires an observed gap and a reproducible failure. The protected input must name a full Git commit. Before writing either output, `split` verifies the original again with the locally built checker. It refuses to overwrite an existing directory.

| File | Who should see it |
| --- | --- |
| `selected.json` | The operator reviewing this proposed handoff. Includes the original private tests. |
| `split/source.json` | The authorized workspace. Includes the selected source and brief. Any separately supplied measurement input still travels to the service on import. Review raw data before sending. |
| `split/verifier.json` | Only the trusted worker mount and the operator. Contains the cases, expected baseline, source review, program digest and checker digest. |
| `receipt.json` | The operator. Records the SHA-256 digest of each input and output, semantic source review, checker identity and baseline counts. Retain it independently. |

Splitting does not inspect arbitrary source or prose for secrets. It removes the dedicated checks field. Keep credentials, raw customer records, test answers and unrelated product code out of the approved source and brief.

## Bind the workspace

Use a [connected deployment](connected.md) with an authenticated admin, separate worker credentials and approved model routes. Sign into the console as that administrator and choose **Workspace → Import JSON snapshot**. Select **only** `split/source.json`. Under **Review product source**, check the customer, workspace, commit and paths. Paste the following value into **Expected SHA-256**, verify the match and choose **Import to workspace**.

```sh
jq -er .sourceSHA256 "$work/receipt.json"
```

A [linked terminal](terminal.md) cannot upload sources. The browser approval keeps that action with the signed-in workspace administrator.

Mount the exact checker and detached suite read-only on the authorized worker. Put the returned import ID in `snapshot`. The following prints the workspace's sandbox configuration without test data. Replace the illustrative mount paths if needed. [Staged workers](staging.md) require both files directly under `/run/ensemble/checks`.

```sh
jq --arg source "$IMPORT_ID" '{
  sandbox: {
    testProgress: true,
    module: "/run/ensemble/checks/invitecheck.wasm",
    sha256: .checkerSHA256,
    snapshot: $source,
    function: {
      file: "/run/ensemble/checks/verifier.json",
      sha256: .privateSHA256,
      sourceReview: .sourceReview
    }
  }
}' "$work/receipt.json"
```

The service binds the source review from server configuration. It checks the imported name, brief, base, files and prepared measurement summaries before admitting a mission. A mismatch cannot start a paid turn. The worker checks the private file and executable digests and reproduces the pinned baseline before grading the candidate. A configuration change alters the deployment binding. Reconcile and restart the authorized services as in the [connected guide](connected.md).

Choose **Verified change** for that snapshot and enter the goal. The builder reads the file before editing. Each builder is limited to one complete executable statement per selected file. Each option corresponds to a complete, unique source line in the same model input. A failed guard can expose an untried source-only alternative. The verifier still checks the exact resulting bytes. The lead must identify the passing candidate when there are several attempts.

For a real publication, bind a [GitHub App and isolated CI](connected.md#optional-github-app) to this snapshot, its approved path set, base branch, repository ID, existing issue and required check identities. Review the destination, publication authority and hard budget before starting. A changed base, withdrawn source, failing checks, uncertain effects or missing authority can stop progress. No merge or deployment is granted. Keep publication disabled when evaluating only the patch.

## Require extra owner checks before GitHub contact

Use the [separate publisher](separate-publication.md) when task workers should have no access to the extra example file. Keep the ordinary verifier and detached function contract on both read-only volumes. Only the publisher receives the extra file.

Use `sandbox.function.holdout` when an operator wants a second set of examples to decide if a selected candidate may leave the workspace for GitHub. This is optional for connected deployments with a detached function suite. It covers every mission requesting publication on the bound snapshot, including CI corrections. A report, a local run or an unpublished draft gets no GitHub authority.

1. Prepare a [separate acceptance file](owner-checks.md#supply-examples) for the selected function. Use the same input format as the local `--holdout` check. Keep its argument tuples separate from all original examples. Review all outputs independently. Use the [public fixture](../examples/holdouts/return.json) only for the invitation rehearsal.
2. Mount that file on the authorized worker alongside the private verifier contract. The example below prints the additional configuration for the existing `sandbox.function` object. Supply the actual absolute mount path and use a read-only volume. Keep the example file out of Git, provider prompts, source snapshots, issue descriptions and container images.
3. Validate both the service configuration and the worker mounts, synchronize the reviewed workspace binding and obtain a fresh launch preview. The API needs the configuration pin. The worker needs the file. Changing the pin or removing the requirement invalidates the old preview. Users cannot remove or add this condition in a mission request.

```sh
# On a trusted machine, outside the prepared source tree
file=/run/ensemble/checks/owner.json
jq -n --arg file "$file" --arg digest "$(shasum -a 256 < "$file" | awk '{print $1}')" \
  '{holdout:{file:$file,sha256:$digest}}'
```

At launch, **Extra owner checks** appears with the publication destination. The regular verifier grades individual patches as before. After the lead selects an independently verified patch, the publisher takes a separate lease for local checking. It reopens the pinned artifacts, reconstructs the candidate against the approved snapshot and checks the original and modified program in fresh WASI instances for each group. It evaluates all groups even after an individual example misses. Each group can already pass on the original. Every additional example must pass on the candidate. This work earns no worker activity credit.

### Require an observable contribution from every file

A correct result can still include unrelated edits. In the [community development trial](community.md#offering-edits-on-the-first-review), an extra argument passed both test suites. A separate [media editor trial](community.md#what-the-passing-checks-missed) also produced an unnecessary edit.

For a stricter publication policy set `requireEachFile` to `true` **inside** the existing `sandbox.function.holdout`. Keep the approved file and digest from the command above. For example, to prepare the configuration fragment on the trusted machine, run

```sh
jq -n --arg file "$file" --arg digest "$(shasum -a 256 < "$file" | awk '{print $1}')" \
  '{holdout:{file:$file,sha256:$digest,requireEachFile:true}}'
```

Changing this option changes the workspace binding and launch preview. Synchronize the reviewed configuration before starting a new mission. This policy defaults to off. A user or model cannot toggle it on an individual run.

The publisher checks the full, selected change as usual. For each of its one to four files, the publisher then restores **only that file** to its approved base version and reruns the protected suite and all owner groups. Omitting the only file tests the original snapshot. A release must pass in full and fail at least one approved example under **every** individual omission. A file that matters only to a private example can qualify.

The checker never submits a smaller change. It runs the same groups for every omission even after a failure, within the original 45-second check deadline. An execution error or timeout makes the check unavailable. A redundant file yields the ordinary owner rejection, which requires a new mission. Both outcomes stop publication before any GitHub request for this candidate. Only the combined decision is recorded. Model inputs, the forum and the activity record receive no private examples or per-file results from the check.

A passing result applies to this revision and these examples. It does not show that each line is necessary, that removing several files together would fail, or that all product behaviors are covered. Keep the policy off if unrelated refactors are part of the accepted work. Supply examples that capture the behavior being requested.

### Read the result

| Observation | Outcome |
| --- | --- |
| Owner check running | The branch step is `checking`. No GitHub token or API request is authorized for this version. |
| Worker lost during local checking | Another worker may repeat the local check after lease expiry. Pausing fences the old result without issuing a GitHub read-back. |
| Test mount missing, changed or invalid at check time | The mission reports incomplete publication. Restore the originally approved inputs before resuming. |
| Owner examples reject the candidate | The mission reports a partial outcome. The same candidate cannot be resumed for publication. Investigate separately and start a fresh mission for a different change. |
| All examples pass | The branch step retains the acceptance receipt. The ordinary GitHub authorization and read-back checks still apply. |
| Required CI fails after a branch was published | A new candidate needs a new independent verdict and a new owner check before updating the branch. Older GitHub actions remain visible. |

Find the receipt in **Evidence → GitHub publication**, ask the lead about publication, or inspect `ensemble status MISSION_ID`. The branch step contains a decision, time, attempt and subject digest. The digest covers the configuration binding, source review, snapshot, mission, revision, round, branch step, candidate and verifier artifact IDs. An unchanged candidate keeps its receipt across pause and read-back. The decision is evidence from the trusted publisher process. It depends on the worker, configuration and database being trustworthy. Neither the checker inputs nor per-example scores are stored in the mission.

The owner file is private to the operator and authorized worker. The separate [local check](owner-checks.md) is available when it must stay off the service entirely. An operator should rotate exclusive test sets after repeated trials, since even a binary accept or reject decision can reveal information over time.

### File omission results

On 1 January 2027, the [isolated omission test](../internal/sandbox/owner_omission_test.go) in `make checker` ran against the WebAssembly checker. Two necessary changes passed. A change needed only by the private examples also passed. A redundant argument passed with the default policy, failed with the stricter policy and remained withheld until a distinct, smaller candidate and its verification were supplied. A stale patch digest, policy mismatch or canceled check produced no approval.

The local process exercise enabled the policy for the successful two-file case. The simulated product improved from 23/48 to 48/48. The local service used two synthetic customers and separate task and publisher identities. In a separate attempt the disposable publisher was stopped after writing the issue comment. Its replacement recovered the four publication receipts without repeating the comment. The GitHub service and model responses in these exercises are fixtures.

### Test the boundary without a GitHub account

Run `make hosted-holdout`. Each of three trials uses a fresh database, two synthetic customers, signed logins, separate HTTPS API instances, a worker database identity, Git intake and a real WASI checker. Model and GitHub transports are simulated.

- One private expectation rejects a change that passed the ordinary suite. A separate trial changes the file after the initial review. Both require zero GitHub requests, including installation token requests. Neither permits a selected-patch download.
- The passing trial starts at 23/48 on the original suite, combines two incomplete changes into 48/48, checks 18 extra examples, verifies both files are needed under the file omission policy, and recovers a lost GitHub acknowledgement without repeating the write. It requires the four simulated delivery receipts and applies the exported patch with Git.
- The test searches model requests, browser receipts and simulated repository payloads for private markers. The [database tests](../internal/core/publication_holdout_test.go) cover lease expiry, interruption, a modified receipt, a denied resume and reuse after a CI failure.

### The same gate with local inference

Run `make hosted-holdout-model` after [setting up the local model](on-device.md). It starts an isolated model server for each case. The connected worker uses real local Qwen3 4B inference behind both provider test adapters. It exercises the same source intake, two-file assignments, authorization, HTTPS and database path as the scripted tests. Every case requires the regular verifier to confirm a two-part patch with a 23/48 baseline and a 48/48 result. A failure to produce a candidate cannot count as a successful refusal.

In one run on 31 December 2026 each lead assigned both files, the builders read their own files and proposed edits, and the lead requested a combined test before selecting the result. Each case had six accepted assignments and seven requests, three through the Responses adapter and four through Messages.

| Extra owner examples | Input tokens | Output tokens | GitHub outcome |
| --- | ---: | ---: | --- |
| One expectation disagreed | 9,960 | 227 | No requests, including token requests |
| File changed after launch | 9,917 | 241 | No requests, including token requests |
| Original file, all 18 passed | 9,958 | 253 | 49 authorization checks, five simulated writes and four confirmed steps |

The successful test applied both files from the downloaded patch and checked the result against the content received by the simulated repository. All three passed the private marker tests. This is a small local rehearsal with synthetic data. It does not measure production conversion, guarantee privacy for arbitrary inputs or establish that a live provider or GitHub installation is configured.

## Rehearse a publisher restart with private checks

Use `make hosted-processes` on a development checkout after bootstrap. The test creates temporary databases and credentials. It uses synthetic accounts and no external provider or GitHub service. The [connected test](../internal/publication/hosted_process_test.go) starts task and publication services in different OS processes. Each enters the service's worker command through a [test binary](../cmd/ensemble/pilot_child_test.go). Test-only transports send HTTPS to loopback listeners and trust the fixture certificate. There is no alternate destination setting in the production service. The parent test runs the API handlers, identity service and remote simulations.

1. Give the task process just its database login and two generated model keys. Omit the identity secret, deployment administrator login and publication key. Require two coordinator requests to arrive before answering either. Match each body to its own authorized reservation. The scripted team must check, integrate and deliver the two parts of the onboarding correction.
2. Keep publication offline until the four effects have been queued. Start the publisher with its own login and a disposable signing key. Omit both model keys. At each simulated GitHub request, read the database independently to confirm that the selected candidate has already passed the private owner checks.
3. In the first mission, use valid private examples that reject the candidate. Require zero publication requests, including token requests. In the second, replace the owner file with an invalid copy before publisher startup. Require the exact checker validation error, no contact with the publisher's remote service, and an unchanged queue. Restore the original approved bytes in the disposable mount. Start a new publisher on the same queue.
4. Save the issue comment and break the HTTPS connection without sending its reply. The service must recover the existing comment. The double rejects duplicate writes. Check the original candidate, branch, pull request, CI, single issue comment and ledger again through the owner session.

This trial counts the observations at the network boundary. The [direct broker exercise](#require-extra-owner-checks-before-github-contact) can also count the internal authorization calls. The subprocesses share a development host and filesystem. Process-specific environments do not enforce mount, network or host isolation. Repeat on the intended infrastructure with isolated storage, identities, network policy and explicitly authorized test accounts.

### Lose the publisher before it can record the reply

`make hosted-publisher-crash` repeats the passing path and kills only the disposable publisher process after the fake issue service has stored the comment. The fake holds the HTTP response open until the process is gone. Inspect the same effect ID and attempt in the database, then start a replacement publisher immediately. It has to wait for the real 90-second dispatch lease to expire. No timestamp is edited. The replacement needs a new attempt on the same effect, proof and patch. The test rejects early access, a token request with write access during reconciliation and any repeated repository write. A completed check requires exactly one stored comment and the four original effects confirmed.

On 31 December 2026 on a Mac, each of three missions issued 11 scripted model requests, with two coordinator requests held open together. The rejected candidate generated no publication traffic. Both approved runs verified 23/48 checks before the change and 48/48 afterwards, issued 49 simulated publication requests each and completed an independent statement and destination comparison. In the process-loss trial, the test observed the first read-back request 265 ms after expiry. This includes local scheduling and database reads. The entire test took 114 seconds.

The [prepared verifier](function-checks.md#reuse-the-checker-without-reusing-a-test-instance) reached its first model request 7.2–7.8 seconds after task startup in these tests. Run the subprocesses with ordinary service compiler settings. Under Go's race detector a fresh interpreter reached its six-second page deadline during two simultaneous checks. Preparing the checker let those tasks complete, but instrumentation then exceeded the two-minute end-to-end test window. The separate concurrent `TestIsolatedPreparedChecker` passed with the race detector. No production deadline changed.

## Two local models behind separate task and publisher processes

`make hosted-processes-mixed` exercises the same three private check outcomes with a Qwen3 4B lead and Qwen3 8B builders. The two providers and GitHub are local TLS fixtures. Every model decision uses on-device inference. The child processes receive only their own test credentials. The model fixture holds one builder response until the second request arrives. The overlap is between in-flight requests. Inference in the fixture is serialized.

Each run imported the same Git commit, used the supplied product counts to prioritize the lost invitation and recorded seven model responses, three for the lead and four for the builders. The two-file change passed 48 of 48 protected checks, up from 23. The independent private examples then determined whether the change could reach publication.

| Private examples | Outcome |
| --- | --- |
| Valid, one expectation disagreed | The publisher stopped after the extra test failed. No GitHub request. |
| Changed after approval | The publisher refused startup. All four effects stayed pending. No GitHub request. |
| Approved bytes restored | A fresh publisher confirmed all four effects, including an issue comment whose reply had been lost. The account totals matched. |

The initial test runner expected modified examples to reach an effect before being rejected. In a separate process, startup rejected them earlier. The revised test requires that specific validation error, unchanged pending effects and no remote contact. The approved case used 9,924 input and 247 output tokens. The test price was 22,318 microdollars. These prices, effects and account statements are simulated.

## Losing two replies before publication

`make hosted-model-crash` stops its own task process with two coordinator requests in flight. The fake model endpoint has generated two chargeable replies but neither reached the child. The replacement worker waits for the original 30-second lease. It must preserve the full exposure and pause before another request. There is no publisher handoff.

In the local rehearsal the replacement observed expiry after 30.784 seconds. The owner saw two unresolved calls totaling 209,920 microdollars in **Review queue**. Early resume and a stale maximum failed. The administrator accepted both maximums. Sending the same decision again with its original request key returned the same receipt. A new key for the old decision failed.

The ledger still showed the 3,000 microdollars from the original lead receipt separately from 209,920 unverified microdollars. The mission stayed paused, no GitHub request was made and the [pilot record](pilot-review.md) remained unavailable. An [expense decision](recall.md#review-unresolved-calls-together) settles the local exposure only. Never treat it as provider billing evidence.
