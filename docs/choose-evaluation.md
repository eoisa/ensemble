# Let a lead select a protected evaluation

Use this local experiment when you have a question and several small, already trusted evaluation packages. A demo administrator can let Qwen3 4B choose **one** registered package to execute or decline the request. Treat every offered package as authorized to run in full. Both calls can agree on the wrong check. On a new library catalog, [27 of 32 choices matched](selection-trial.md#library-outcome), with three launches outside the intended scope. [Read the selection experiment](selection-trial.md) before relying on routing quality.

![A real local lead selected waitlist priority. Two coordinators and 48 analysts completed the approved work. Both readings and the approved description are visible.](screenshots/evaluation.png)

In this [browser exercise](../web/scripts/selection-pilot.mjs), two coordinators split 48 jobs. All 384 examples passed twice. A second request about energy prices stopped after the lead. The model explanation describes the match. The grade counts and a separate replay establish what ran.

## Try it

1. After setup, run `make start-device`. Sign into a local workspace as an administrator. Under **Workspace**, register **Seat availability** and the **Input matrix** sample. Keep the returned fingerprints for any command-line use.
2. Enter **Check whether pending invitations use up remaining seats.** in the mission composer. Open **Local run → Product source → Let the lead choose a check**. Select the two packages. Give each a short description of the rule. For this example, mention that reservations count against capacity on the first, and that membership, consent and expiration affect eligibility on the second.
3. Review both package identities and time limits. Confirm that either can run, then start. Review the choice and the grade as two separate decisions. The selection receipt is visible above the mission tabs. **Evidence** and **Activity** show execution. A refusal leaves a blocked mission with no jobs. Stop it and start a fresh request to change the goal or offers.

With a second terminal and an active local administrator profile, this example creates a fresh pair of synthetic packages. It requires `jq`.

```sh
export PATH="$PWD/.local/bin:$PATH"
unset ISA_SNAPSHOT
dir="$(mktemp -d .local/checks.XXXXXXXX)"
isa corpus example --jobs 4 --cases 8 > "$dir/seats.ndjson"
isa corpus example --waitlist --jobs 48 --cases 8 > "$dir/queue.ndjson"
isa corpus import "$dir/seats.ndjson" > "$dir/seats.json"
isa corpus import "$dir/queue.ndjson" > "$dir/queue.json"
jq '.manifest' "$dir/seats.json" "$dir/queue.json"
```

After reviewing the identities, name every authorized alternative explicitly.

```sh
seats="$(jq -er '.id + "@" + .manifest.digest' "$dir/seats.json")"
queue="$(jq -er '.id + "@" + .manifest.digest' "$dir/queue.json")"
isa run \
  --offer-check "$seats=Count pending invitations against the plan limit." \
  --offer-check "$queue=Use time waiting to break ties within each priority tier." \
  'Check whether pending invitations use up remaining seats.'
```

An API client posts to the usual workspace missions endpoint with `mode` set to `evaluation`, a goal, and `evaluationOffers`. Each offer has a `source`, exact `digest` and optional `description` (one line, at most 384 UTF-8 bytes). A digest for a matrix explicitly approves that entire matrix, including its time and retry limits. Pin a fresh idempotency key to the full request, reuse it only to recover that request. `isa status MISSION` includes `mission.evaluationChoice`. A positive `selected` is a one-based index. A `first` record with no final `attempt` is a proposal only. After a decision, an absent `selected` means the controller started no check. A positive `disagreement` is the other proposal. Use `isa inputs ATTEMPT` on each attempt to review the request fingerprint and field ranges.

## What the boundary covers

* Only the loopback demo can authorize this path. One authenticated administrator pins two through six distinct packages, each with a unique name. The server validates every choice against the evaluator and workspace limits. Any invalid alternative prevents the first call. The goal, owner, deployment, model binding, ordered approved descriptions and full profiles participate in the menu digest.
* The model sees only the goal, public descriptions, names, function names and counts. Keep all of this suitable for the workspace. No file body, case, expected answer, prior conversation, forum, publication destination or API secret is supplied by the harness. A model explanation is unverified. A malicious label can bias the decision. Only offer checks you trust. Use an exact `--corpus` run if the question or cost makes a mistake unacceptable.
* The model first nominates one rule by name or declines. On a nomination, the lead must acquire a new lease and answer a different question about what action the goal requires. The second model call uses the original catalog and goal without the first answer. Its response grammar can decline without naming a package. A different choice, a decline, an expired lease or a repeated request cannot launch a worker. Both calls use the same local model. They may share the same misunderstanding.
* The adapter resolves an exact allowed name to an immutable source ID. The control plane requires distinct recorded provider starts and request digests, the current lead lease and exact agreement. It rechecks the approved profile, source and matrix, creates deterministic ranges and commits them with the decision. A child receives only its own grant and the selected work. The selection cannot create a new program, change the answer key, issue a tool grant or add other packages. Turn limits, scale reviews, revocation and the independent tally check remain in force.
* A choice can run up to three model attempts including retries. The catalog does not authorize changes, publication, tracked issues, updates to the board, provider charges, or a fixed activity plan. Use a preselected [protected evaluation](evaluations.md) for a precommitted capacity test. `--review-slots` is optional and its ceiling must fit every offer. Each larger band still requires the separate authenticated decision.
* Run `make pilot-selection` for the eight tuning requests with a real device and fresh database. Each successful selection triggers an independent replay against the original package. The invitation matrix intentionally includes mismatches. Reproduction of per-job grades and correct routing are separate checks. Run `make pilot-selection-shop` or `make pilot-selection-library` for the two other catalogs, or `make pilot-selection-browser` to exercise real registration, selection, refusal and delivery at desktop and mobile widths. These commands do not contact paid providers or post to a repository.
