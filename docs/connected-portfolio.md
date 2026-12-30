# From product data to a pull request

Give one lead the goal “Make onboarding better.” Keep the product data, repository revision, acceptance criteria, budget, allowed destinations and sign-in under the customer's control. The harness selects among supplied areas, proposes a repair, compares both versions with the same private tests, and can open a pull request and update one existing issue. A green check establishes behavior on the supplied examples. Live onboarding impact remains unmeasured.

## Run without external accounts

Use the [local setup](../README.md) first. These rehearsals use temporary databases, independent API instances, signed test logins, worker credentials, a real Git repository and an actual WASI checker. Neither rehearsal contacts a hosted model or changes a GitHub repository.

| Command | Exercise |
| --- | --- |
| `make hosted-portfolio` | Scripted models handle the invitation failure. Two builders propose disjoint edits. Both partial changes fail independently. The lead combines them and a fresh verification passes 48/48 from a 23/48 baseline. |
| `make hosted-portfolio-model` | Run the [local model](../README.md) through the same provider request and receipt paths. One input count changes from 187 to 87. Workspace setup becomes the largest eligible gap. The suite requires a change from 46/54 to 54/54. |

The tests create a new worker login and revoke it before the final customer read. The simulated repository loses one acknowledgment after an effect. The broker reads back the result, reconciles the four publication records and returns the selected patch over HTTPS. The model rehearsal requires the optional local model download and enough memory for it. It routes the two provider formats to a local inference process. This tests adapter behavior without testing either external service.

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

## Prepare a real handoff

The following example performs local operations in a private directory. Use a clean, trusted checkout of the harness. Run `make checker` and build the CLI first. Use an approved product checkout in place of `.` and a reviewed [plan](portfolio.md#supply-a-portfolio) for a different product. Leave the protected files outside the product repository.

```sh
set -eu
umask 077
work=$(mktemp -d)
commit=$(git rev-parse HEAD)
plan=examples/intake/portfolio.json
isa snapshot prepare --portfolio --repo . --commit "$commit" \
  --out "$work/selected.json" "$plan" >"$work/selection.json"
isa snapshot check --portfolio --repo . --commit "$commit" \
  "$plan" "$work/selected.json"
isa snapshot split --out "$work/split" "$work/selected.json" >"$work/receipt.json"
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

Use a [connected deployment](connected.md) with an authenticated admin, separate worker credentials and approved model routes. Import **only** the reviewed source through the console or a [terminal grant](terminal.md).

```sh
isa import --sha256 "$(jq -er .sourceSHA256 "$work/receipt.json")" "$work/split/source.json"
```

Mount the exact checker and detached suite read-only on the authorized worker. Put the returned import ID in `snapshot`. The following prints the workspace's sandbox configuration without test data. Replace the illustrative mount paths if needed. [Staged workers](staging.md) require both files directly under `/run/isa/checks`.

```sh
jq --arg source "$IMPORT_ID" '{
  sandbox: {
    testProgress: true,
    module: "/run/isa/checks/invitecheck.wasm",
    sha256: .checkerSHA256,
    snapshot: $source,
    function: {
      file: "/run/isa/checks/verifier.json",
      sha256: .privateSHA256,
      sourceReview: .sourceReview
    }
  }
}' "$work/receipt.json"
```

The service binds the source review from server configuration. It checks the imported name, brief, base, files and prepared measurement summaries before admitting a mission. A mismatch cannot start a paid turn. The worker checks the private file and executable digests and reproduces the pinned baseline before grading the candidate. A configuration change alters the deployment binding. Reconcile and restart the authorized services as in the [connected guide](connected.md).

Choose **Verified change** for that snapshot and enter the goal. The builder reads the file before editing. A proposed change is limited to one complete executable statement per selected file. Each option corresponds to a complete, unique source line in the same model input. A failed guard can expose an untried source-only alternative. The verifier still checks the exact resulting bytes. The lead must identify the passing candidate when there are several attempts.

For a real publication, bind a [GitHub App and isolated CI](connected.md#optional-github-app) to this snapshot, its approved path set, base branch, repository ID, existing issue and required check identities. Review the destination, publication authority and hard budget before starting. A changed base, withdrawn source, failing checks, uncertain effects or missing authority can stop progress. No merge or deployment is granted. Keep publication disabled when evaluating only the patch.
