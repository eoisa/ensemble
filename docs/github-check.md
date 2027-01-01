# Check a GitHub destination before buying model work

An operator can compare a reviewed Git selection with a configured GitHub App destination. Start with the small selection **receipt** from [Git intake](intake.md#review-a-selection). Leave the full submission, checker cases, database credentials and model keys outside the review environment.

This command is separate from `ensemble validate`. Ordinary validation and the first pass below stay offline. It cannot run inside a role-restricted staging container.

Once a mission delivers, [compare the PR and issue with the recorded change](github-audit.md). That uses a separate export and approval.

## Review offline

Use a connected policy with a GitHub block. Supply the actual tenant and workspace IDs. Keep both receipts private. If the selection is already prepared, use its existing receipt or get a new one with `ensemble snapshot check` against the same commit.

```sh
export ENSEMBLE_CONFIG=/path/to/connected-workspace.json
umask 077
ensemble github-check acme/product .local/selection-receipt.json > .local/github-review.json
cat .local/github-review.json
```

Read `mode`, the workspace, configured snapshot, App, installation, repository name and ID, visibility, issue number and ID, branch, commit and file count. Compare `selectionSHA256` with the bytes you authorized for import and the snapshot ID with the import result. The command accepts only a `created` or `matched` receipt. The approved paths must be present in the selected files.

The review digest binds this workspace, the whole GitHub policy and the parsed selection receipt. Changes to required check identities, covered files or destination invalidate it. It is a check against accidental drift. Anyone with the configuration and receipt can compute it. Keep operator access and the App key under separate controls.

## Contact GitHub explicitly

Only after approval, provide the App private key using the configured environment variable in a trusted, isolated operator session. Obtain it from your secret manager. Keep it out of the command line, terminal history and files in the repository. Never give it to the API, task pool or a model. Use the reviewed digest from the saved offline result.

```sh
review=$(jq -er 'select(.mode == "offline") | .reviewSHA256' .local/github-review.json)
ensemble github-check acme/product .local/selection-receipt.json --contact-github "$review"
```

The operator authorizes these operations for this check only.

1. Request a fresh [installation token](https://docs.github.com/en/rest/apps/apps#create-an-installation-access-token-for-an-app) scoped to one repository and read access to contents, issues, pull requests and checks. Validate the returned repository and exact permissions before using it. The broker also accepts read-only metadata.
2. Read the repository, open unlocked issue, exact base reference and one complete issue comment listing. Check the commit, full tree and [blob bytes](https://docs.github.com/en/rest/git/blobs#get-a-blob) of each selected file. Require ordinary files with matching sizes and SHA-256 digests, recompute the aggregate file digest and recheck the branch. For `N` files a complete check uses `N + 7` GitHub resource reads, plus token issuance and revocation. No received links are followed.
3. [Revoke](https://docs.github.com/en/rest/apps/installations#revoke-an-installation-access-token) this verified installation token even after a comparison failure or cancellation. A separate five-second timeout bounds cleanup. A missing revocation acknowledgement fails the check. A lost or invalid grant response can leave a token active until expiry. An unvalidated token is never reused, including for cleanup.

Look for `mode: verified`, `checkedAt` and `tokenRevoked: true`. The output excludes source, file paths, issue text, remote responses and credentials. It contains private repository and issue identifiers. GitHub can observe API activity and charge it against rate limits. No model request, mission, repository or issue mutation occurs. A failed check is safe to investigate using the [publication diagnostics](connected.md#when-github-publication-stops).

## What remains unproved

This compares a local receipt with GitHub at a point in time. It does not read the deployed database, confirm the actual import, validate CI safety, test write permission, check protected branch rules or approve a launch. Publication repeats its own checks under the assignment and cost limits. Verify bills, CI ownership, actual PR and comment readbacks and recovery in a separately authorized trial.

[Transport tests](../internal/publication/review_test.go) cover a second file, changed content, size and digest errors, branch movement, a broader grant, redirects, cancellation and refused revocation. [Command tests](../cmd/ensemble/github_check_test.go) exercise the public example, mismatched reviews and invalid inputs. Automated tests do not contact GitHub.
