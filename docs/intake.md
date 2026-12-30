# Supply files from a Git commit

Use a trusted local checkout to select the minimum source material a team needs. The two `isa snapshot` commands run offline. The service never receives your checkout path or repository credentials. Preparing a snapshot does not submit a mission, grant permission to publish, fetch missing objects or modify the checkout.

## Review a selection

From a built checkout of this repository, try [the sample plan](../examples/intake/plan.json). It selects one invitation handler and includes a synthetic comparison of direct and invited users. Use a private directory outside source control for real plans, snapshots and receipts. The demo accepts synthetic material only.

```sh
export PATH="$PWD/.local/bin:$PATH"
isa snapshot prepare examples/intake/plan.json
isa snapshot prepare --out .local/selection.json examples/intake/plan.json > .local/selection-receipt.json
isa snapshot check examples/intake/plan.json .local/selection.json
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

## Import and use

In the browser, sign in as the workspace administrator. Choose **Workspace → Import JSON snapshot** and select the file. **Review product source** displays the destination, exact Git base when present, file list, counts and SHA-256 computed [in the browser](https://www.w3.org/TR/webcrypto/). Paste the receipt's `sha256` in **Expected SHA-256**. If it differs, the import button stays disabled. Selecting or cancelling a file sends no source bytes. **Import to workspace** [submits](https://fetch.spec.whatwg.org/) the same reviewed buffer. The service checks the complete document, including ambiguous fields and forbidden paths, before storing a new source. A hosted workspace requires a recent administrator sign-in. [Terminal credentials](terminal.md) cannot import.

For a local demo running in another terminal, copy the digest and returned source ID into the commands below.

```sh
isa import --sha256 REVIEWED_DIGEST .local/selection.json
ISA_SNAPSHOT=SOURCE_ID isa run --team-only "Compare rates across the measured groups."
isa ask MISSION_ID "Which is lowest?"
```

The worked example reports 140/400 invited users and 390/600 direct users opening a project within 24 hours. Treat these as sample rates. They do not measure an effect of changing the invitation handler.

A real [GitHub publication](connected.md#source-and-verification) requires explicit configuration. The broker supports at most 100 selected files and checks each against the approved remote base. A local verified change ends with a downloadable patch. Check the original source again before applying it.

```sh
isa patch MISSION_ID > .local/review.patch
git -C /path/to/checkout apply --check "$PWD/.local/review.patch"
```

## Identity and upgrades

The browser sends `X-Isa-View` with the rendered tenant, space, actor and role on workspace operations. If another tab changes the active cookie, a stale draft cannot silently transfer to a different customer with the same username and space. A valid but different account receives `409 view_changed` before the handler reads the request body and the console discards the old view. This header can narrow a request only. Authentication, session checks, role checks and fresh sign-in requirements still apply to the transaction. Existing API clients may omit the header. Reverse proxies must preserve it and avoid logging bodies and sensitive headers.

Earlier builds did not filter some nested secret paths or common SSH key filenames. The current policy rejects those paths, rechecks older snapshots on use and blocks new admission, worker authorization and publication when a legacy selection fails. A policy change cannot retract data already shared, clean existing evidence or reverse an external write. Review old imports, logs, exports and recipients separately. If a real credential was exposed, revoke it and follow the workspace incident process.
