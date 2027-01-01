# Supply files from a Git commit

Use a trusted local checkout to select the minimum source material a team needs. The two `ensemble snapshot` commands run offline. The service never receives your checkout path or repository credentials. Preparing a snapshot does not submit a mission, grant permission to publish, fetch missing objects or modify the checkout.

## Review a selection

From a built checkout of this repository, try [the sample plan](../examples/intake/plan.json). It selects one invitation handler and includes a synthetic comparison of direct and invited users. Use a private directory outside source control for real plans, snapshots and receipts. The demo accepts synthetic material only.

```sh
export PATH="$PWD/.local/bin:$PATH"
ensemble snapshot prepare examples/intake/plan.json
ensemble snapshot prepare --out .local/selection.json examples/intake/plan.json > .local/selection-receipt.json
ensemble snapshot check examples/intake/plan.json .local/selection.json
```

The first command prints a preview. The second creates a new file with mode `0600` and refuses to replace an existing file. The third rebuilds the selection and requires an exact byte match, including the final newline. The receipt contains a commit ID, paths, byte counts and SHA-256 digests, with counts for measures and protected examples. It omits source text, the brief, counts from the CSV and test inputs. Filenames and digests can still be sensitive.

To work on another checkout, pass `--repo /path/to/checkout` before the plan. By default the command resolves HEAD once. Pin `--commit FULL_ID` on prepare and check to use a specific commit even after the branch moves. Use the complete 40-character lowercase ID. Staged and uncommitted changes stay out. The receipt's `filesDigest` covers just the sorted JSON file map. The receipt's `sha256` covers the entire import file including the brief, measurements and checks. Compare against a separately retained receipt from a trusted review. A digest on its own cannot establish the author or authority of a plan.

### Plan format

```json
{
  "name": "Workspace setup",
  "brief": "Check when the last required step becomes reachable. Preserve invalid states.",
  "paths": ["src/setup.js"]
}
```

* Use 1 to 500 distinct repository-relative paths with exact case. Select regular, non-executable files (`100644`). No globs, directory expansion, symlinks, Git links, LFS pointer files or submodule traversal. No case-insensitive duplicates.
* The [path policy](../internal/project/project.go) admits letters A–Z and a–z, digits and `._@/+=-`. Use up to 200 bytes per path, 128 KiB per UTF-8 file and 2 MiB for all paths and file contents combined. The plan and the encoded submission each have a 4 MiB limit. Exclude secrets, credentials and personal information before preparing a file. Pattern checks cannot identify all sensitive data.
* Add [measurements](measurements.md) next to `paths` for disjoint aggregate counts. A [protected JavaScript function](function-checks.md) may also have `checks` in the local demo. Keep test cases outside the selected source. For the latter workflow, take [the setup example](../examples/setup.json), replace `files` with `"paths":["src/setup.js"]`, omit `base`, and use a commit containing that file. Keep its brief and examples together.
* Use a trusted Git executable and a trusted local SHA-1 checkout. Test coverage includes Git 2.34.1, packed objects and linked worktrees. The [reader](../internal/intake/git.go) discovers paths and the commit with [rev-parse](https://git-scm.com/docs/git-rev-parse). It uses a temporary bare repository pointing at the local [object database](https://git-scm.com/docs/gitrepository-layout), enumerates [literal tree entries](https://git-scm.com/docs/git-ls-tree) and reads [raw blobs in a batch](https://git-scm.com/docs/git-cat-file). The read ignores replacement refs, worktree filters, user config and credentials. It rejects missing objects. This is data selection for an operator's own trusted checkout. It is unsafe to point a local Git process at an untrusted repository.

For several competing hypotheses, [run a local portfolio survey](portfolio.md#compare-without-starting-a-mission) with `ensemble snapshot prepare --portfolio`. It tests and ranks every area and emits only the winning submission.

For a small JavaScript module, select the [standalone named export](function-checks.md#a-standalone-named-export) and set the exact function name in the suite. Keep the importing app out of the selected paths unless the worker needs the source and you have approved it. No import graph is followed.

For a product function that expects a single signup event, declare [`objectFields`](function-checks.md#test-an-event-object) on its protected checks. The selection receipt records `objectInput`, and a different order changes the approval digest.

## Import and use

In the browser, sign in as the workspace administrator. Choose **Workspace → Import JSON snapshot** and select the file. **Review product source** displays the destination, exact Git base when present, file list, counts and SHA-256 computed [in the browser](https://www.w3.org/TR/webcrypto/). Paste the receipt's `sha256` in **Expected SHA-256**. If it differs, the import button stays disabled. Selecting or cancelling a file sends no source bytes. **Import to workspace** [submits](https://fetch.spec.whatwg.org/) the same reviewed buffer. The service checks the complete document, including ambiguous fields and forbidden paths, before storing a new source. A hosted workspace requires a recent administrator sign-in. [Terminal credentials](terminal.md) cannot import.

For a local demo running in another terminal, copy the digest and returned source ID into the commands below.

```sh
ensemble import --sha256 REVIEWED_DIGEST .local/selection.json
ENSEMBLE_SNAPSHOT=SOURCE_ID ensemble run --team-only "Compare rates across the measured groups."
ensemble ask MISSION_ID "Which is lowest?"
```

The worked example reports 140/400 invited users and 390/600 direct users opening a project within 24 hours. Treat these as sample rates. They do not measure an effect of changing the invitation handler.

A real [GitHub publication](connected.md#source-and-verification) requires explicit configuration. The broker supports at most 100 selected files and checks each against the approved remote base. A local verified change ends with a downloadable patch. Check the original source again before applying it.

```sh
ensemble patch MISSION_ID > .local/review.patch
git -C /path/to/checkout apply --check "$PWD/.local/review.patch"
```

## One command after review

To let Ensemble prioritize one of several approved areas, use [a portfolio of measured outcomes and protected checks](portfolio.md). The single-plan form below begins with a known target.

Start [the on-device demo](on-device.md) on a supported Mac. In a second terminal at this repository's root, try the [setup example](../examples/intake/setup.js). This exercise uses the current committed version. It reads one JavaScript file. The [plan](../examples/intake/setup-plan.json) gives the product brief and 54 examples. Read both before using the approval digest.

```sh
export PATH="$PWD/.local/bin:$PATH"
review_dir=$(mktemp -d)
revision=$(git rev-parse HEAD)
ensemble solve --repo . --commit "$revision" --plan examples/intake/setup-plan.json \
  --out "$review_dir/setup.bundle" --team-only "Make onboarding better." \
  > "$review_dir/preview.json"
cat "$review_dir/preview.json"
```

This first step checks the active account and local checker, reads the commit with Git, and prints an approval digest. It sends no project data. Confirm the origin, workspace, actor, goal, source paths and digest, discussion choice and model limit. The digest covers all of those fields. This is a local confirmation of scope. An authenticated demo administrator is still required. Use only synthetic material.

After review, use the same arguments with `--approve`. The following example accepts the digest from the saved preview.

```sh
ensemble solve --repo . --commit "$revision" --plan examples/intake/setup-plan.json \
  --out "$review_dir/setup.bundle" --team-only \
  --approve "$(jq -er .approval "$review_dir/preview.json")" "Make onboarding better." \
  > "$review_dir/receipt.json"
cat "$review_dir/receipt.json"
```

The client rebuilds the exact snapshot before sending it. A mismatch stops the upload. The server checks the account and device profile again for both import and launch. The lead can use up to 96 local model calls. The client prints a mission link to standard error, waits for delivery and applies the same checks as `ensemble review` below. It accepts only the original revision, same selected product and same checker. A pause, stop, change of objective or missing approval leaves the bundle unreleased. The original checkout stays unchanged.

* `--team-only` opens a workspace-visible discussion with retrieval limited to that thread. Omit it on both invocations for no discussion. The source and mission are visible to the workspace either way.
* If the terminal disconnects, repeat the approved command. Separate stable keys recover the same import and mission from the server's receipt ledger, including after a lost response. The client leaves pause and resume decisions to the operator. This recovery requires the original service data, account and matching profile.
* To export another copy, choose an unused output path outside the checkout. The local destination is excluded from the approval and existing files are never overwritten. For an independent new attempt, add a new `--run-id NAME` to both invocations and inspect the new preview. The default name is `first`.

## Review a delivered Git commit

Use `ensemble review` for an on-device [function change](function-checks.md) made from a real `ensemble snapshot` selection. The original, unchanged selection and the full local Git commit are required. A plain text patch remains available for other verified changes. The example below assumes a checkout outside Ensemble and a running service. Run it at Ensemble root with the approved selection digest from the original review.

```sh
make checker
umask 077
mkdir -p .local/reviews
ensemble review --repo /path/to/checkout --snapshot .local/selection.json \
  --sha256 REVIEWED_DIGEST --out .local/reviews/change.bundle MISSION_ID \
  > .local/reviews/receipt.json
```

1. The CLI checks the exact local SHA-256 before contacting the service. It requests the mission's selected patch using the current login. It sends no files, repository paths, test cases or Git credentials. A second authenticated read after all checks must return the same selection, including its verdict. A withdrawal after that last read cannot recall an exported file.
2. The service and CLI independently compute a review digest over the name, brief, base commit, all selected files, protected suite identity and measurements, including source CSV digests. The imported source ID is assigned by the service. It is checked separately. Two checkouts can have the same selected files and different histories.
3. The CLI reconstructs the permitted edits, checks both file digests, then runs the protected WASI checker built in this checkout. At least one baseline check must fail and the candidate must pass all checks. This is a repeatable regression result. Live conversion impact, review of unrelated files and production readiness remain open.
4. Two disposable bare repositories build and independently import the [incremental Git bundle](https://git-scm.com/docs/git-bundle). The original checkout, index, refs and objects stay untouched. The only commit has the selected commit as its parent. The import must change exactly the approved paths and reproduce the selected file bytes. A new private output file is created only after the final permission check.

**Keep the bundle private.** It contains the new commit and changed files. Like other Git commits it also needs the trees above those files. Those trees reveal sibling filenames, modes and object IDs, including unselected names. The [pack writer](../internal/intake/bundle.go) includes only the explicitly listed objects and omits the original commit message, prior history and unrelated file bodies. Both receipt and bundle may be sensitive. Use a private destination outside the checkout and its Git directory. Existing files are refused. The local Git operation allows 45 seconds, 8 MiB of directory listings and a 16 MiB pack. The checkout must be trusted, complete and use SHA-1 object names. No network Git protocol, clean or smudge filter, checkout hook, signing key or customer author identity is used.

The CLI requests `GET /v1/missions/{id}/patch?stamp=verdict` for each authorized read. It refuses to release a bundle if the verifier timestamp is missing or changes during review. Update the local CLI and server together. The standard patch response and existing delivery pins stay unchanged.

The receipt's `verdictUnix` is the verifier's recorded time, in whole seconds. The exporter uses that instant in UTC as the review commit's author and committer dates. A retry no longer picks up the current time. See [Git commit dates](https://git-scm.com/docs/git-commit-tree#_date_formats). The time identifies the decision. It does not record when a person exported a copy or authenticate a machine clock. Repeated exports of the same selection should have the same commit and tree. Compare the bundle digest for the specific export. Different Git versions may encode the same objects differently.

To inspect the one-commit branch in a throwaway local copy, first compare the bundle SHA-256 with `bundleSHA256` in the receipt. The following commands need `jq` and do not check out any files. They use a trusted source repository and a private empty destination.

```sh
set -eu
receipt="$PWD/.local/reviews/receipt.json"
bundle="$PWD/.local/reviews/change.bundle"
test "$(shasum -a 256 "$bundle" | cut -d' ' -f1)" = "$(jq -er .bundleSHA256 "$receipt")"
review_dir="$(mktemp -d)"
git clone --no-hardlinks --no-checkout /path/to/checkout "$review_dir/copy"
cd "$review_dir/copy"
git bundle verify "$bundle"
git fetch --no-tags "$bundle" "$(jq -er .ref "$receipt")"
test "$(git rev-parse FETCH_HEAD)" = "$(jq -er .commit "$receipt")"
test "$(git rev-parse FETCH_HEAD^)" = "$(jq -er .parent "$receipt")"
git diff --no-ext-diff --no-textconv FETCH_HEAD^ FETCH_HEAD
```

The receipt is a local integrity check. Anyone able to replace both files could change the pair. Keep it through a trusted channel. The bundle does not authorize a push, open a pull request or modify an issue.

## One goal, two repositories

Run `make pilot-handoff` after setup on a [supported Mac](on-device.md). This uses a local model and two temporary Git repositories. The script supplies two different product snapshots and the same user message, **“Make onboarding better.”** It only approves the built-in synthetic sources. Each team gets its own workspace-visible discussion with retrieval limited to that thread. The second team cannot read suggestions from the first thread through this route.

| Product | Model calls | Assignments | Original checks | Extra checks | Review commit |
| --- | ---: | ---: | ---: | ---: | --- |
| [Workspace setup](../examples/setup.json) | 16 | 8 | 46 → 54 of 54 | 36 → 48 of 48 | `2eb3d02afd09` |
| [Return from sign-in](../examples/return.json) | 20 | 12 | 23 → 48 of 48 | 24 → 48 of 48 | `869032314ee7` |

The first team corrected the final step of setup. The second combined edits in two files. Both membership and consent must be present. The invitation expires at exactly 30 minutes. The 48 additional inputs for each example are generated separately after delivery and checked for overlap with the original inputs. They test the same product rules. None of these counts measure conversion or retention.

The live trial checks source previews, protected verdicts, task receipts and downloaded patch bytes. It calls `ensemble review` and opens the returned bundle in a fresh copy. Applying the patch to an independent index must produce exactly the same tree as the exported commit, including a control file that the team never sees. Git checks the parent, object connectivity and original checkout. Look under the printed output directory in `setup/` and `return/` for the repository, `change.bundle`, `receipt.json` and `inspection/`. The exercise never touches a remote repository.

`make product-report` includes an offline check of the [two archived handoffs](results/handoffs.json). It reconstructs the base commits, checks the prepared inputs, reruns the original and additional suites and recreates the exact two review commits from text. The commits belong to the examples, outside this repository's history. This verifies the content without trusting an archived Git pack. Live model-call counts, wall times and bundle file digests are observations from the original run. Replaying a patch cannot attest to them. The supplied briefs and examples define the intended behavior, so the trial demonstrates repair within a bounded scope.

## Identity and upgrades

The browser sends `X-Ensemble-View` with the rendered tenant, space, actor and role on workspace operations. If another tab changes the active cookie, a stale draft cannot silently transfer to a different customer with the same username and space. A valid but different account receives `409 view_changed` before the handler reads the request body and the console discards the old view. This header can narrow a request only. Authentication, session checks, role checks and fresh sign-in requirements still apply to the transaction. Existing API clients may omit the header. Reverse proxies must preserve it and avoid logging bodies and sensitive headers.

Earlier builds did not filter some nested secret paths or common SSH key filenames. The current policy rejects those paths, rechecks older snapshots on use and blocks new admission, worker authorization and publication when a legacy selection fails. A policy change cannot retract data already shared, clean existing evidence or reverse an external write. Review old imports, logs, exports and recipients separately. If a real credential was exposed, revoke it and follow the workspace incident process.
