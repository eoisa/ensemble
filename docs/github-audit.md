# Verify a delivered change against GitHub

Use [delivery history](publication-trace.md) for what Ensemble recorded. This extra check answers a different question. **Does the PR still point to the verified change, with passing checks and the expected issue update?** Run it before deciding whether to merge. This command has no authority to merge, publish, retry a step, amend a receipt or change mission state.

## Export from the workspace

Use an administrator's authenticated CLI connection to the same deployment. In a private directory, use a fresh output name.

```sh
umask 077
ensemble github-record "$mission" > published.json
```

The API equivalent is `GET /v1/missions/{id}/github-record`. There are no query parameters. The server requires a delivered, published mission with a releasable patch, matching verification, all four confirmed publication steps and a valid chain of any corrections. A withheld change, partial delivery or open blocking incident prevents export. Resolve any unknown writes through [interrupted publication](connected.md#interrupted-publication).

Treat the file as confidential. It contains the scope, mission and revision, selected paths, Git object IDs, file set digests, configuration binding and exact PR and issue comment links. It omits source text, tests, model requests and credentials. Its checksum detects accidental changes. Get it directly from the trusted deployment or authenticate the handoff separately. Anyone with a copy can recompute that checksum.

## Inspect without credentials

Use an operator host with the matching connected configuration. The command needs neither the deployment database nor the model accounts. Check the original file, allowed paths and revision as well as the preview.

```sh
export ENSEMBLE_CONFIG=/path/to/connected-workspace.json
ensemble github-audit acme/product published.json > review.json
jq . review.json
```

Expect `offline`, no `checkedAt` and `tokenRevoked: false`. Check the workspace, repository ID and visibility, App, installation, bot, issue, source and head commits, links, check names and App IDs. Compare the record checksum. A change to the record or destination invalidates this approval. Never accept a digest supplied by a PR or issue author.

## Compare current state

Only after reviewing both files, make the App key available under the configured environment name on that host. Supply the reviewed digest explicitly.

```sh
review=$(jq -er '.reviewSHA256' review.json)
ensemble github-audit acme/product published.json --contact-github "$review"
```

1. Obtain and validate a short-lived [installation grant](https://docs.github.com/en/rest/apps/apps#create-an-installation-access-token-for-an-app) for this repository with contents, checks, pull requests and issues at read scope. No GitHub link from the record becomes a request URL.
2. Check repository and open issue identity and read the base and mission [branch references](https://docs.github.com/en/rest/git/refs#get-a-reference). Inspect the base and each delivered [commit](https://docs.github.com/en/rest/git/commits#get-a-commit) in order. Check each published parent and message, reject incomplete [trees](https://docs.github.com/en/rest/git/trees#get-a-tree) or changes outside approved files, and re-hash the selected [blobs](https://docs.github.com/en/rest/git/blobs#get-a-blob) against each recorded file set.
3. Match a single open [pull request](https://docs.github.com/en/rest/pulls/pulls#list-pull-requests) on the expected branches and repositories, with the expected author, number, commits and body. Require completed successful [checks](https://docs.github.com/en/rest/checks/runs#list-check-runs-for-a-git-reference) from the configured Apps on the final head. Match the exact bot [issue comment](https://docs.github.com/en/rest/issues/comments#list-issue-comments) and its ID. Recheck both references, repository and issue before returning.
4. Attempt to [revoke the validated token](https://docs.github.com/en/rest/apps/installations#revoke-an-installation-access-token) even if comparison fails or is cancelled. A failed cleanup prevents success. If the exchange or cleanup was uncertain, treat the token as potentially active until expiry.

Only `verified` with a check time and confirmed revocation means the comparison passed. A changed base, merged PR, closed issue, moved branch, pending rerun or incomplete listing can all stop it. Review the current state and the original evidence before acting. Avoid repeating a write to fix a failed comparison.

## Limits

These are separate API reads. Later changes are possible even during comparison. The check confirms the latest required results on the delivered head. It cannot prove who ran CI, replay the tests or attest to prior failed check logs. It requires the original configuration binding. Keep a protected copy of the reviewed configuration for this purpose. The tests use simulated GitHub responses, including edited comments, changed results, a branch move during inspection and a delivery with corrections.
