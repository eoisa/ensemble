# Correct a failed check on the same pull request

A protected checker can pass a candidate while a repository check still fails. For example, an invitation can return to the correct workspace with membership and consent intact, yet forget a language preference. A connected mission can keep working on the same issue and pull request if both the operator and the person who starts the mission allow it.

The default is to **stop on failure**. The on-device model, demo and protected evaluation modes have no remote write path. The linked exercise runs against scripted HTTP responses. Validate the App and the CI environment in an authorized test repository before enabling this in a hosted workspace.

## Configure the ceiling

First meet the [publication requirements](connected.md#optional-github-app). The target must have an isolated CI path for untrusted code, a pinned checker, an explicit write list and an approved GitHub App installation. Set the following fields inside the existing `github` object. Replace the illustrative App ID with the identity of the check producer.

```json
{
  "checks": { "invitation preferences": 53001 },
  "repairLimit": 2,
  "repairHints": {
    "invitation preferences": "Preserve the invited workspace language and time zone after sign-in."
  }
}
```

* Set `repairLimit` to 0, 1 or 2. At 0, omit hints. Both positive limits require lead and builder routes. Two corrections also require an independent reviewer route.
* On a second failure, a reviewer inspects the original source before the lead can issue the next assignment. Its model prompt excludes the previous patch, other workers' findings and the forum.
* For corrections, configure one to eight required checks. Keep each name within 120 UTF-8 bytes and each optional hint within 240. The compact Go JSON encoding of `[checks,repairHints]` must fit 720 bytes. Keep hints suitable for the approved providers. Only failing names and their configured hints reach the model. The adapter excludes runner output, annotations, web links, raw logs, IDs of check runs and App credentials.
* Use the deployment [validation and synchronization process](connected.md). The limit, hint text and App bindings are part of the deployment fingerprint. Changing these settings cannot extend an existing mission's authority.

## Authorize one mission

From a freshly authenticated administrator account, select **Connected** and **Verified change** for the approved source. Check the repository, base and issue before enabling publication. In **Follow-up commits after failed checks**, choose the maximum for this mission. The page starts at zero and clears consent when the goal, source, spending limit or execution scope changes.

The API accepts `repairLimit` only up to the configured ceiling. This example body is for `POST /v1/workspaces/{space}/missions` with an authenticated browser session and a unique `Idempotency-Key`. Supply a real approved snapshot ID. The budget is in microdollars.

```json
{
  "goal": "Make onboarding better.",
  "snapshot": "src_reviewed",
  "mode": "connected",
  "deliverable": "change",
  "publish": true,
  "repairLimit": 1,
  "budget": 5000000
}
```

Every correction uses the existing mission, revision, owner, expiration, approved worker limits, turn counters and spending ledger. A correction cannot authorize an increased budget or a new destination. A human can pause or stop at any point. Resuming a paused repair returns it to work on the candidate. A prior check receipt cannot authorize another write.

## What can trigger a correction

1. Confirm the branch, bot-owned open PR and commit. Query [check runs for that Git reference](https://docs.github.com/en/rest/checks/runs#list-check-runs-for-a-git-reference) with `filter=latest`. The response must be complete and fit one page. Require a unique run for each configured name from the exact App on that head.
2. Wait for missing or unfinished requirements. Only a completed `failure` in a complete set of successes and failures can trigger the next assignment. A cancelled, timed out, stale, skipped, neutral, duplicate or untrusted result cannot trigger it.
3. Check current authority and archive the three prior receipts in one database transaction. An unresolved write, hold on a source, pending charge, exhausted mission budget, expired grant or pause prevents this transition. Invalidate the previous dispatch and return the assignment to the same lead.
4. Compose edits against the original snapshot. A different candidate created after the failure must pass a new independent protected check. The lead cannot select a prior approval. The scheduler binds the four existing publication targets to the new round.
5. The broker reconstructs both versions, verifies the previous remote tree and parent, then rechecks the same PR and the same failed run IDs. A successful rerun or changed failure blocks the write. It supplies the existing [Git reference's node ID](https://docs.github.com/en/rest/git/refs#get-a-reference) to [CommittableBranch](https://docs.github.com/en/graphql/reference/git#committablebranch) and sends a single [createCommitOnBranch mutation](https://docs.github.com/en/graphql/reference/commits#createcommitonbranch). The [expected parent](https://docs.github.com/en/graphql/reference/commits#createcommitonbranchinput) is the recorded failing head. Only permitted files that differ between the two candidates are sent. A file changed only by the earlier candidate is restored to the approved original bytes.
6. Verify the resulting single parent, message, complete tree, blob contents and same PR. Check all required runs on the new head before updating the approved issue. The issue step rechecks the PR and checks again. It allows one bot comment. No merge, force push, new PR, issue closure or deployment is available to the correction.

The expected parent guards the branch update. GitHub does not provide one transaction spanning other resources such as an issue, the base branch, the PR and its check runs. Remote state may change after a read. Use repository controls to restrict other writers and protect deployment paths. An ambiguous post or inconsistent read-back starts read-only reconciliation. An inconclusive result can leave a partial mission for an operator. See [interrupted publication](connected.md#interrupted-publication).

## Inspect and reproduce

**Evidence → GitHub publication → CI corrections** shows each failed head, trusted check identities and the prior patch and verdict. **Mission information** shows the approved limit. The current four steps remain in `effects`. Detailed mission responses retain earlier receipts in `mission.repairs` and the current phase in `mission.repairing`. The workspace summary omits the receipt history.

Run `make test` or, after setup and migration, the focused exercise below.

```sh
export PATH="$PWD/.local/tools/go/bin:$PATH"
eval "$(scripts/db env)"
go test -race -count=1 -v ./internal/publication -run '^TestConnectedCIRepair$'
```

The exercise uses PostgreSQL, the ordinary scheduler, two provider protocols, a WASI checker and the GitHub App broker. Model and GitHub replies are scripted. It exercises 24 model requests, 13 accepted tasks, four protected verdicts, a rate limit, two failed CI checks, two commits to one PR, a single issue comment and two lost acknowledgments. The broker rechecks authority at 121 requests. Separate tests simulate changed heads, a concurrent commit, an App mismatch, an altered tree, missing requirements, policy revocation and an exhausted allowance. This establishes behavior under those inputs. Real provider behavior, CI timing and App permissions still need a connected acceptance run.
