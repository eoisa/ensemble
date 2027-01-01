# Require extra owner checks before exporting a bundle

An owner can withhold additional examples from the service, the lead and its builders. The local terminal runs them against the approved baseline and the verified candidate. It writes the review bundle only after **every additional example passes** and the delivery is still authorized.

This option controls one local export. It does not change the service verdict, block another authorized export, apply an organization policy or authorize GitHub writes. Use the [detached verification service](connected-portfolio.md) to require protected tests in a connected deployment.

To apply extra examples to **every GitHub publication** on an approved snapshot, configure the [publisher’s owner check](connected-portfolio.md#require-extra-owner-checks-before-github-contact). This separate option places an operator-approved copy on the authorized worker. The local `--holdout` option does not upload that file.

For a separate team of checkers, use [`ensemble solve --fleet`](check-delivery.md). These extra cases go to the local workspace after your private checks pass. Only `--holdout` stays on the reviewing machine.

## Run with a local team

After the [on-device setup](on-device.md), leave `make start-device` running. From a second terminal at the project root, ask for a preview.

```sh
export PATH="$PWD/.local/bin:$PATH"
umask 077
work=$(mktemp -d)
revision=$(git rev-parse HEAD)
ensemble solve --repo . --commit "$revision" --portfolio examples/intake/portfolio.json \
  --holdout examples/holdouts/return.json --team-only --out "$work/change.bundle" \
  "Make onboarding better." > "$work/preview.json"
jq '{source,goal,visibility,holdout,approval}' "$work/preview.json"
```

The [survey](portfolio.md) selects the invitation handler using product counts and reproducible failures. The holdout has no vote in this selection. If your portfolio could choose another file, preview it first without the holdout. Add a matching file and review the **new** preview before authorizing a run. A no-change survey produces no bundle.

Check the tenant, workspace, actor, goal, source, model and release rule. If the displayed scope is acceptable, issue that exact instruction.

```sh
approval=$(jq -er .approval "$work/preview.json")
ensemble solve --repo . --commit "$revision" --portfolio examples/intake/portfolio.json \
  --holdout examples/holdouts/return.json --team-only --out "$work/change.bundle" \
  --approve "$approval" "Make onboarding better." > "$work/result.json"
```

Check the exit code before using a bundle. On success, check `.verified`, `.holdout.passed` and each group in `.holdout.groups`. If a valid candidate fails the additional suite, the command exits unsuccessfully and reports `"action":"withheld"` with the mission, patch digest and scores. No new bundle is written. A revoked or replaced delivery produces no comparison report. Use a fresh destination outside the repository. Never assume a pre-existing file is the output of this run.

Each approval binds the raw acceptance file digest, group names, baseline scores and ordinary preview. The CLI reloads it before accepting the approval and uses that copy for the whole run. Changing a single byte or removing the option requires a new approval. The remote idempotency keys still represent the original mission, so changing only the holdout need not pay for a second run. Keep the same run ID and source to resume. Use `--run-id` for an intentionally separate attempt.

## Supply examples

If the original declares [`objectFields`](function-checks.md#test-an-event-object), keep using `args` arrays in each group. The checker copies the ordered field names from the original suite and passes one object to the function. Every private group must use that layout.

See [invitation return](../examples/holdouts/return.json) and [setup](../examples/holdouts/setup.json). These fixtures are public. Put **your own file outside the repository and outside all uploaded files**. The private command option does not remove data also present in a brief, another input or the source history.

* Use one JSON file up to 128 KiB. Specify the selected `path` and `function`. The original source fixes the approved helpers and edit scope.
* Provide 1–8 named groups and at most 96 examples overall. Give each group a unique identifier up to 64 characters. Use a letter or digit first, followed by letters, digits, underscores, dots or hyphens. Choose nonsensitive labels. They appear in the report.
* Each group must exercise at least two distinct argument tuples and two expected outcomes. Include negative or boundary examples. Each argument tuple must be unique across the supplied file and absent from the original suite. This checks exact values, not semantic independence.
* Use the [same scalar argument rules](function-checks.md) as the protected suite. The original must still fail at least one original check. A regression group can already pass in full on the baseline.

The checker runs the JavaScript in the existing WASI guest. Each case sees only its own arguments. Reports give group counts and a digest. The service receives none of the additional inputs, expected answers, labels, results or digest through this option. Keep the reports private as well. A small group can reveal behavior and a digest can be matched against guesses.

## Recheck a delivery or patch

For a previously delivered change, use the original reviewed snapshot and its exact digest. The [review command](intake.md) checks the selected patch twice over the authenticated API.

```sh
ensemble review --repo . --snapshot "$source" --sha256 "$source_sha256" \
  --holdout "$examples" --out "$work/review.bundle" "$mission"
```

With a local snapshot and an exported patch, no API or provider account is needed.

```sh
ensemble evaluate --holdout "$examples" "$source" "$patch"
```

On this path `verified` requires the original verdict and the additional examples. If the original suite fails, the CLI stops there. The offline result can never approve a mission or earn worker activity credit.

## Two recorded deliveries

Run `make portfolio-report` to reconstruct the two original Git trees, rerun the original and additional grades, and verify these examples. The holdout inputs were added after the two missions. They exercise more cases of the stated behavior. They do not measure an improvement in actual customer completion rates.

| Local delivery | Original suite | Additional examples from the first study | Owner groups |
| --- | ---: | ---: | ---: |
| Invitation return | 23/48 → 48/48 | 24/48 → 48/48 | 10/18 → 18/18 |
| Workspace setup | 46/54 → 54/54 | 36/48 → 48/48 | 10/12 → 12/12 |

In a separate live review of the invitation delivery, changing one expected result reduced the candidate to 17/18. The export was withheld. Both original decisions stayed delivered, with no new task, charge or publication. The [tests](../cmd/ensemble/solve_test.go) also cover a lost command acknowledgement, a mismatched approval, duplicate options and retrying an existing mission with a new local review.
