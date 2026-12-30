# Choose a reversible onboarding improvement

`isa solve --portfolio` accepts a broad goal with a reviewed list of product areas, a common outcome and independent examples. It tests the current behavior before proposing a change. The intake policy makes the priority decision. A local lead and its team then work on the selected defect. The owner can inspect both decisions separately.

## Try it on this repository

Use [the on-device setup](on-device.md) and leave `make start-device` or `make start-full` running. From a second terminal in the checkout, preview the [sample portfolio](../examples/intake/portfolio.json).

```sh
export PATH="$PWD/.local/bin:$PATH"
umask 077
review_dir=$(mktemp -d)
revision=$(git rev-parse HEAD)
isa solve --repo . --commit "$revision" --portfolio examples/intake/portfolio.json \
  --out "$review_dir/change.bundle" --team-only "Make onboarding better." \
  > "$review_dir/preview.json"
jq '.source.selection // .selection' "$review_dir/preview.json"
```

The preview executes committed JavaScript in the [protected checker](function-checks.md) on this machine. It makes no model calls and uploads no product data. For an eligible choice it reads the local service's account and device configuration to bind the approval. Inspect the portfolio itself, the selected files in the exact commit, the checker, destination, workspace audience and limits.

| Entry cohort | Reached workspace in 24 h | Did not reach it | Tests passing on the base | Decision |
| --- | ---: | ---: | ---: | --- |
| Profile | 600 / 1,400 | 800 | 12 / 12 | No reproduced defect |
| Workspace setup | 387 / 510 | 123 | 46 / 54 | Eligible, second |
| Invitation return | 253 / 405 | 152 | 23 / 48 | Selected |

These are synthetic, disjoint cohorts. The largest observed gap has a passing suite. The policy leaves it alone. The invitation case has 29 more non-completions than the other reproducible defect. The harness selects the two related [invitation](../examples/intake/invitation.js) and [destination](../examples/intake/destination.js) functions. The numbers cannot say why users left or how many would return after a fix.

After deciding to grant this exact scope, run the same command with the digest of the preview. Keep the output directory outside the repository.

```sh
isa solve --repo . --commit "$revision" --portfolio examples/intake/portfolio.json \
  --out "$review_dir/change.bundle" --team-only \
  --approve "$(jq -er .approval "$review_dir/preview.json")" "Make onboarding better." \
  > "$review_dir/receipt.json"
git bundle verify "$review_dir/change.bundle"
```

The command repeats the local survey. If the approval still matches, the service receives only the chosen files, the associated protected suite, and the chosen brief with a short explanation of the selected counts and baseline. The other areas' files, suites, descriptions and raw measurement rows stay local. The owner gets the full comparison in the local preview and final receipt. Protect both files.

[The usual retry and export rules](intake.md#one-command-after-review) apply. The service must verify the combined change. Before writing the bundle, the client checks the original commit, the current mission and patch, the independent checker identity, the selected suite, its original passing count and the corrected result. No checkout, branch, remote or issue changes.

## Supply a portfolio

* Give `name`, one `outcome` using the [aggregate measurement format](measurements.md), and 2–12 `areas`. Use comparable, mutually exclusive groups over the same observation period and exposure definition. The owner is responsible for those assumptions. The supplied counts alone cannot detect overlap, missing records or confounding.
* Each area has one exact `group`, a `brief` and [protected function checks](function-checks.md#write-a-small-contract). Every measured group after filtering must have one area. The entry and helper paths select the files directly. The paths must be disjoint across areas. The harness reads one immutable commit, ignores working files and validates every suite before exercising any area.
* The rule first excludes areas with no recorded gap or no failing test. Among the rest it maximizes total recorded non-completions. A tie favors the lower completion rate, then ascending group name. The rule compares integer counts before rounding. Use this mode only if that rule matches the goal. Use [a single plan](intake.md#one-command-after-review) for a mandatory target.
* A missing file, inconclusive check or invalid measurement stops the comparison. If all areas are ineligible, the command returns `action: "no_change"` locally, with no approval, service request or output bundle. An old approval cannot override that decision. An unrelated area changing also invalidates the approval, even when the selected files are unchanged.
* The command authorizes work on one area. It cannot broaden its editing rights to another area when a fix fails. The normal call and repair limits still apply. The preflight surveys are local work outside the mission ledger and earn no simultaneous-worker credit.

## Test the choice

`make checker` runs the real guest on this example. The test changes one supplied count from 187 to 87, keeping all code and checks identical. Setup now has 223 non-completions and should replace invitation return. It also checks the no-change response, a changed losing brief, dirty working files and the boundary of the selected upload. `go test ./internal/intake` covers exact ties, rounding, reversed order, an interrupted survey and invalid or overlapping areas.
