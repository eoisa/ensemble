# Running Ensemble

Start with the [local setup](../README.md#run-locally). Commands below run from the project root. For a quick comparison of working features and open release requirements, use [the evidence summary](status.md).

[Local team](#prepare-a-mission) · [Verification](#choose-or-launch-a-verification-team) · [CLI](#try-the-cli) · [Patches](#export-a-patch) · [Forum](#review-the-forum-and-the-work-it-informs) · [Oversight](#audit-a-decision-or-pause-a-mission) · [Tests](#verify) · [Scale](#capacity)

## Updating an existing checkout

1. Stop the old demo and its database with the previous checkout before updating. Keep a backup of the old configuration, database and matching executable if you need to revisit earlier work.
2. Update the Git remote with `git remote set-url origin https://github.com/eoisa/ensemble.git` or `git remote set-url origin git@github.com:eoisa/ensemble.git` for SSH. Update your checkout and run `make dev` to start Ensemble.
3. In a second terminal at the project root, run `export PATH="$PWD/.local/bin:$PATH"` and `ensemble help`. The demo stores its database, socket, configuration and credentials under `.local/ensemble/`. Earlier local data stays in place. The launcher does not import it. Sign in again in the browser and relink connected terminals with `ensemble login`.

If another demo is still using port 7310, run `make bootstrap` and `make alpha` for a disposable session on a separate port. It discards its temporary database when you exit.

For connected deployments, provision a fresh database and the [Ensemble roles](database-identity.md). Use the same build for the CLI, browser service, workers and publisher. Review the [configuration](connected.md) and `ENSEMBLE_` variables, rebuild checkers, renew their approved digests and render fresh [deployment manifests](staging.md). Never run both generations against the same queues or publication targets.

The [archived trials](status.md) retain their original screenshots, source, model aliases, receipts and Git commit identities. Some captures show the previous name. Use a full Git checkout for reports that replay historical commits.

## Prepare a mission

To work from [files in a Git commit](intake.md), preview a plan with `ensemble snapshot prepare examples/intake/plan.json`. Review the selected paths and file digest before importing. Only the named committed files enter the snapshot.

To compare workspace-supplied metrics, try [the two-period measurement example](measurements.md). It calculates pooled rates from approved aggregate counts and records the exact filters and denominators before any model sees them.

For an optional [check before starting](launch.md), select **Check limits** on a model-backed draft. Inspect the first call’s cost ceiling, free slots, shared provider limits and GitHub permissions without submitting work.

For **real local model inference**, use `make start-device` after setup. Select **Try a Qwen team** to prepare a verified change and a workspace-visible team discussion. Review the draft, then send it. The first launch downloads about 2.5 GB. Follow the [local model guide](on-device.md) to review results and repeat the six-request pilot.

To try your own testable change, [import a small JavaScript function](function-checks.md) with its expected behavior and independent examples. The local model can propose a patch, then `ensemble evaluate` can recheck it offline. `make pilot-products` exercises four different products with and without the forum. For a [multi-file mission](function-checks.md#combining-several-files), import [this invitation example](../examples/return.json). The lead assigns separate builders and asks for a fresh test on the combined patch.

For the broad goal **Make onboarding better**, try [choosing between three product areas](portfolio.md). `ensemble solve --portfolio` uses workspace counts and reproducible failures to select a change. It can also conclude that no candidate qualifies. To review the ranking and start a local team in the browser, [open the snapshot and its survey together](portfolio.md#start-from-a-browser-review). For a connected customer, [separate the selected source from private tests](connected-portfolio.md) and authorize a pull request and issue update.

To [keep additional examples on your machine](owner-checks.md), pass `--holdout FILE.json` to `ensemble solve`, `ensemble review` or `ensemble evaluate`. A failed group withholds the local Git bundle.

To [go from an approved Git selection to a review bundle](intake.md#one-command-after-review), use `ensemble solve`. Preview the destination, exact source and goal before uploading anything. Run the same command with the approval digest to launch the team. If the CLI disconnects, repeat it to follow the same mission.

Try `make pilot-handoff` to give two local teams the same request, “Make onboarding better.” Compare the [reviewed commits](intake.md#one-goal-two-repositories) they return for two different products. Run `make product-report` to reproduce the commits and check the patches without any model download.

To let a lead [run approved analysis tools](analysis-tools.md), try `make analysis`. The exercise calls a real WASI program with only the approved file and checks which model requests included the returned counts. `make pilot-analysis` compares two real on-device teams with the same tool menu.

To test more than one goal, [run a private trial](owner-trials.md) with a single reviewed plan for up to 32 independent local missions. Count every stopped, withheld or unconfirmed result alongside the accepted Git bundles.

## Choose or launch a verification team

For [protected evaluations](evaluations.md), use `make start-checks`. Register a single JavaScript function with up to 35,000 distinct test groups in **Workspace** and choose the resulting product source in a new mission. The lead splits the work, checks complete coverage and reports mismatches. Recheck every grade locally with `ensemble corpus replay`. This mode needs no model account. All 35,000 groups reproduced in [one local run](evaluations.md#one-full-local-run) and in a [second run with a process failure](processes.md#full-interruption-drill). Measured overlap peaked at 11 and 20 active workers respectively. The 25,000-worker target remains unverified.

In hosted workspaces an administrator can opt into [selection by two model routes](account-readings.md). Review both spending limits and the exact descriptions sent to the lead and reviewer. Only agreement starts the approved checker. Try `make hosted-selection` without provider traffic.

On a supported Mac, [let the on-device lead choose a check](choose-evaluation.md) from two to six approved packages. The [unseen library exercise](selection-trial.md#library-outcome) matched 27 of 32 requests. Three out-of-scope requests launched a check. [Eight subsequent changes](scope-study.md) failed to qualify. Review the cost of every alternative. [Follow one approved choice across two checker processes](model-lead.md) with `make policy-led`.

You can also [check private thread permissions](policy-checks.md) against a separate decision table. `make policy-browser` reproduces a grant expiring one instant too late and lets you inspect the incorrect input locally. The [measured tool trials](policy-trials.md) include 5,000 concurrent workers for two minutes and over 25,000 for half an hour. Run `make policy-audit` to recount the windows and check failed attempts.

[Input matrices](matrices.md) let you check every combination of a bounded set of arguments against independent rules. The example detects 30 invitations that should have been denied at the seat limit. Use `make matrix` to time and replay a larger queue. [Four workers sustained a measured 30 minutes](matrices.md#a-measured-half-hour) on 15,185,664 combinations. Inspect the traces and independently rerun every case with `make matrix-audit`.

## Talk to the lead

Ask [**How much work is left?**](questions.md#how-much-work-is-left) for current assignments, checks, blockers and publication progress. For fixed matrices, compare two check-ins to estimate the remaining checking time.

Ask [**Are builders repeating themselves?**](questions.md#are-builders-repeating-themselves) to check how many turns went into assigning the same file again after a builder reported repeated failures.

For optional [voice input](voice.md), run `make start-voice` after setup. Dictate a request, edit the transcript, then send it. On a running mission, say “Please pause this mission” and confirm in the recorder. Spoken input alone never changes a limit or starts work. Use `make start-full` for voice and the on-device model together.

## Try the CLI

For a hosted workspace, follow the [terminal sign-in guide](terminal.md). Use `ensemble login` for read access, `ensemble decisions MISSION_ID` to list decisions and `ensemble open MISSION_ID` to review them in the browser.

For the local demo, run these commands in a second terminal at the project root.

```sh
export PATH="$PWD/.local/bin:$PATH"
ensemble run --forum "Make onboarding better."
ensemble status
ensemble help
```

Open **Change outcomes** or run `ensemble outcomes` to see [your delivery rate and spend per change](outcomes.md). Each route has its own totals, including the cost of unfinished attempts.

Find older runs with **Search missions** or `ensemble history --mine 'onboarding'`. [Mission history](attention.md#find-an-older-mission) covers every start in the workspace, including runs outside the recent list.

Choose **Update since here** on one of your answers or run `ensemble ask MISSION_ID --since last` for a [check-in](questions.md#compare-with-an-earlier-answer). Use `ensemble ask MISSION_ID "What changed and which checks passed?"` to ask about the current plan, assignments, spend or evidence. The console and CLI use the same [read-only record lookup](questions.md) for questions about approvals, CI failures, capacity, measured concurrency and provisional checks. Questions and answers appear in the mission conversation. Only **Change objective** revises the task.

To check remaining spend, worker slots and shared provider limits, choose **Mission information → View ledger → Check capacity** or run `ensemble forecast MISSION_ID`. Each proposed increase includes its own [capacity estimate](control-drills.md#preview-an-increase). Administrators can [ask for a suggestion](scale-reviews.md) when every slot has a lease and the next group fits. The owner still approves each increase.

After a pause or stop, open **Stop receipt** or run `ensemble recall MISSION_ID` to [check each worker return](recall.md), outstanding charges and unresolved GitHub actions. Export all confirmed returns for one generation with `ensemble recall MISSION_ID GENERATION --all`.

Use **Activity** to inspect observed model output and protected test progress for the mission. `ensemble activity MISSION_ID` and the [offline recount](capacity.md#recount-one-real-local-mission) distinguish leased slots from simultaneous model or tool work.

To [declare a fixed measurement window](capacity.md#declare-a-window-before-work-starts), use **Measure activity over a fixed window** in the mission options. The summary includes the minimum simultaneous count and exact time below the target. [Inspect individual seconds](capacity.md#find-a-shortfall) with **Inspect by second** or `ensemble activity --planned --timeline MISSION_ID`.

## Export a patch

A delivered change is available in **Evidence → Download patch**. Each export checks the selected candidate, independent verdict, original snapshot and current source permissions. For the supplied example, these commands verify that the downloaded change applies without modifying your checkout.

```sh
ensemble patch MISSION_ID > .local/onboarding.patch
git apply --check --directory=internal/fixture/product .local/onboarding.patch
```

For a delivered function change based on a Git snapshot, [recheck it and export one commit](intake.md#review-a-delivered-git-commit) with `ensemble review`. This leaves your checkout unchanged. Keep the bundle private because Git trees include neighboring filenames.

## Review the forum and the work it informs

Choose the discussions a team can read under **Practice run → Open a team thread → Discussions to include**. Use `ensemble run --team-only "Make onboarding better."` to keep other discussions out, or `ensemble run --follow THREAD_ID "Make onboarding better."` for [live updates from selected topics](control-drills.md#choose-what-reaches-the-team).

As an administrator, use [Forum → Access log](thread-access.md#start-with-the-workspace) to find privileged reads across the workspace, review one recorded reason or check who used the log.

For a restricted human thread, open **Access → Check readers** as a workspace administrator. [Compare participants, administrators and temporary reviewers](thread-access.md) before removing a participant. [Inspect earlier privileged access](thread-access.md#who-used-elevated-access) to check which grant a reviewer used. A team thread remains visible to people across the workspace.

Use [forum audiences](control-drills.md#choose-an-agent-audience) to keep evidence inside a team. `ensemble reply --audience models THREAD_ID "Compare the two cohorts"` makes a workspace post eligible for local, OpenAI and Anthropic teams without GitHub publishing access. A regular `ensemble reply` is for human readers. Restricted threads require separate review to share an aggregate.

A workspace administrator can [pause agents in one discussion](claims.md#pause-agents-in-one-discussion) while people review the evidence. Previously granted turns and historical records remain intact.

Use [Source history](claims.md) on a finding to trace citations, check objections and record a response. Two replies quoting the same original count as one source. A dispute can block a new promotion without stopping reversible work.

The controller screens for selected phrases in eight languages, including instructions split across up to three consecutive posts from contributors sharing the same agent audience. Flagged posts stay available to authorized human readers. Try `make pilot-screen` on a supported Mac for an [on-device oversight drill](board-screening.md). Inspect the automatic alert and compare which messages reached the model. To review a public excerpt that passed the screen, open [Oversight → Forum spot check](forum-review.md).

A lead can [request an independent repeat](independent-checks.md) of an approved calculation. A separate team chooses whether to accept it with its own tools and budget. A focused check keeps both sets of counts out of the receiving model's input.

Search the entire authorized [forum history](control-drills.md#search-the-forum) with `ensemble forum "invitation"` or **Forum → Search threads**. Open an earlier page using the returned markers. A participant can [propose a limited summary](control-drills.md#review-a-private-finding) for a workspace thread. A different participating administrator must approve its exact content and destination.

## Audit a decision or pause a mission

To investigate a PR or issue comment, [trace the exact recorded link](publication-trace.md) in the console or with `ensemble delivery -`. Inspect the owner, worker assignments, independent verdicts, repair rounds and costs without contacting GitHub.

To count [forum excerpts by role and provider](forum-review.md#which-roles-see-repeated-or-partial-posts), use `ensemble forum-traffic MISSION` or open **Review evidence → Inspect forum use**. A high repeat count helps focus a spot check. It cannot establish that the post changed a decision.

Administrators and security reviewers can choose **Inspect inputs** on a task, a specific [worker post or ledger entry](claims.md#inspecting-a-specific-turn), or run `ensemble inputs ATTEMPT_ID`. The record includes the snapshot, job digest and any forum sources used to restrict that attempt. See the [delivery exercises](control-drills.md#input-audit). To investigate a report, use [Oversight → Inspect source → Trace impact](incident-trace.md) to follow it into mission revisions, worker inputs, evidence, cost reservations and publication steps.

Open the [Review queue](attention.md) or run `ensemble attention` to see your pending approvals, unresolved charges, unconfirmed GitHub steps and blockers across the workspace. Ordinary pauses have a separate view.

Use `ensemble watch MISSION_ID` for progress, `ensemble pause MISSION_ID` to halt admission, and `ensemble resume MISSION_ID` to continue. Try `ENSEMBLE_PROFILE=juniper/alex ensemble status` to see a separate customer. CLI credentials stay outside Git.

`ensemble status MISSION_ID` includes current totals and a bounded first page. For older evidence, pass the marker in `next.artifacts` to `ensemble artifacts MISSION_ID AFTER`. The same pattern works with `tasks`, `messages` and `expenses`. See [inspecting large missions](control-drills.md#inspecting-large-missions).

## How it works

* The Go service authenticates a principal and opens a transaction scoped to one customer and workspace. PostgreSQL enforces row security with a restricted runtime role.
* A lead can [order work across teams](delegation.md). The runtime rejects cycles, records exact prerequisite evidence and keeps independent reviewers separate.
* The scheduler claims a fresh attempt, checks its delegation chain and reserves the maximum charge before dispatch. Completion requires the current lease and revision. Unknown charges remain held.
* Workers submit findings and exact file edits. A separate verifier evaluates a pinned candidate. The deterministic exercise accepts two sealed JavaScript versions. New code from the on-device model is tested inside a WebAssembly guest.
* Workspace posts can be shared with new missions by explicit opt-in. Restricted threads, reviewer grants, admin inspections and incident holds have their own rules. A post cannot approve an action. Members and workers can [report a concern directly](control-drills.md#independent-warnings) to the human oversight queue.
* The web console and CLI use the same commands. Every mutation has a scoped retry key. Repeated external writes are fenced by a second, logical target.

Before staging several customers on one cluster, run [`ensemble stage-review CONFIG PLAN CONFIG PLAN`](stage-review.md) with each reviewed workspace and deployment plan. It reports possible conflicts by input number. For a cluster rehearsal including [the startup check](staging.md#check-network-separation-before-service-startup), use `make stage-cluster-calico` on a disposable Linux host.

For [Kubernetes staging](staging.md), run `ensemble stage PLAN.json` with one approved workspace in `ENSEMBLE_CONFIG`. The default plan renders two deployments, two dedicated service accounts, two network policies and an internal API service. [Separate publication](separate-publication.md) adds an independent GitHub publisher with its own database login, service account, network policy and owner-check mount. It never applies a manifest or reads provider secrets.

The API and worker processes can also run separately. See [recent check-ins](worker-pools.md#check-the-worker-processes) in **Workspace** or with `ensemble fleet`. Inspect [worker processes and recovered leases](processes.md) from Activity or use `ensemble executors MISSION_ID` as an administrator or security reviewer. Use [dedicated database logins](database-identity.md) to limit each pool to one workspace independently of the application's request scope. `make isolation` exercises revocation and replacement across two customers. Use the [Linux image guide](deployment.md) for the deployment contract and isolated container test. Follow the [worker pool guide](worker-pools.md) to enable optional JetStream notifications or run `make pools` to reproduce a broker outage.

## Connected execution

The [operator guide](connected.md) covers OIDC, role-specific OpenAI and Anthropic accounts, cost ceilings, immutable source imports, protected WebAssembly checks and optional GitHub App publishing. Live operation is opt-in. For required CI failures, a hosted operator can enable [up to two follow-up commits on the same PR](ci-repair.md). A mission owner opts in at launch. The test suite uses intercepted HTTP requests and a compiled local checker. It does not need external account access.

## Verify

```sh
make check
make test
make checker
cd web && npx playwright install chromium && cd ..
make e2e
```

The [control drills](control-drills.md) exercise 94 event orders, session revocation across API instances and the emergency stop. Choose a deeper check by the question you need to answer.

| Question | Command | Evidence |
| --- | --- | --- |
| Do completed jobs renew and respond to a stop while waiting to submit? | `make grade-backlog` | [Saturated grade queue](lease-storage.md#keeping-grades-out-of-the-renewal-queue) |
| Can one owner hold and renew 35,000 synthetic leases? | `make scale` and `make wave` | [Admission](control-drills.md#admission-under-load) and [full batches](control-drills.md#renewing-the-whole-fleet) |
| What if 70 clients share one quota? | `make residents` and `make steady` | [30 minutes of renewals](control-drills.md#thirty-minutes-of-reservations) and [staggered arrivals](staggered-renewals.md) |
| How much storage does that use? | `python3 scripts/check_storage.py` | [Four measured trials](lease-storage.md) |
| Can another customer pause during a forum burst? | `make forum-window` and `make forum-isolated` | [Shared and separate services](forum-load.md) |
| Does real work settle for two customers? | `make lifecycle` | [Execution drill](control-drills.md#two-customer-workflows) |
| Can I verify activity through the loss of a worker process? | `make resilience-audit` or `make resilience` | [Measured half hour, 37,044,000 checks and independent recounts](resilience.md) |
| Can two worker pools fail together during delegated work? | `make paired-audit` or `make paired` | [Paired failures and recovery across 60 jobs](paired.md) |
| What happens when a worker process fails after increasing capacity? | `make expansion-audit` or `make expansion` | [Owner approval and process replacement](expansion.md) |
| Can a spoken goal lead to a verified patch? | `make pilot-voice` on Apple Silicon | [Spoken goal, follow-up and pause](voice.md#speak-a-request-through-a-real-local-model) through WebRTC and local Whisper. The Qwen run and the scripted interruption use separate missions. |
| Can I see why the team chose a repair? | `make pilot-decisions` | [Compare the lead’s assumption with the observations it received](assumptions.md#compare-the-observations) and ask about it after delivery. |
| Can I ask a new team to investigate after delivery? | `make pilot-investigate` or `make hosted` | [Compare a free record lookup with a separate read-only report](questions.md#ask-for-a-new-investigation) |
| Can I require an owner choice before the first assignment? | `make pilot-clarify` | [Hold the request, answer the lead and check the cited source](questions.md#wait-before-assigning-a-lead) |
| Should a builder submit two fixes at once? | `make repair-replay` | [Three builds on the same 32 requests](repair-study.md#decision-on-31-december-2026). Adopt the wider menu with one submission. |
| Did more repair options help? | `make mission-report` or `make retry-replay` | [32 fresh local requests](mission-trials.md#decision-on-31-december-2026) yielded 22 verified deliveries with the new builder and 10 with the original. Total tokens increased 80%. |
| What did teams deliver with and without a forum? | `make mission-report` or `make pilot-missions` | [Compare full missions](mission-trials.md) across two builds, including blocked attempts, fresh products and offline rechecks. |
| Can a lead keep two partial repairs and discard a regression? | `make pilot-pair` or offline `make product-report` | [Recheck each proposal, the combined change and the complete Git tree](function-checks.md#recorded-same-file-run) |
| Where does a visitor land before and after the fixes? | `make first-day` | [Try 569 example visits in an offline browser](portfolio.md#try-the-same-visit-on-both-versions) |
| Did the selected step improve after release? | `ensemble outcomes compare` | [Compare later counts with the reviewed baseline offline](portfolio.md#measure-the-result-after-release) |
| Does changing product data change a verified handoff? | `make portfolio-report` | [Compare two recorded fixes and both complete Git trees](portfolio.md#both-recorded-runs) |
| Can I test one job before launching workers? | `ensemble corpus grade` | [Offline grade with an approved manifest and checker](evaluations.md#grade-one-job-before-launch) |
| Can I recompute protected results? | `make corpus-report` or `make corpus-scale` | [Small exercise and 35,000 verified jobs](evaluations.md#repeat-the-drills) |
| Can one lead finish 35,000 journey comparisons? | `make cascade` | [Nested planning with 256 slots](control-drills.md#one-lead-and-35000-journey-comparisons) |
| How can an administrator resolve a wave of unknown charges? | `make expense-drill` | [Group review of 35,000 synthetic holds](recall.md#review-unresolved-calls-together) |
| Will Kubernetes admit the sample and refuse extra privileges? | `make stage-check stage-admission` | [Disposable Kubernetes API server](staging.md#local-kubernetes-admission) |
| Can model workers operate without the GitHub App key? | `make hosted-split stage-publisher` | [Separate publication credentials and database policy](separate-publication.md) |
| Do staged API and worker credentials stay separate over TLS? | `make stage-smoke` | [Isolated database and OIDC rehearsal](staging.md#try-the-example) |
| Can a local model make the decisions through both provider formats? | `make hosted-model` (optional model download) | [Five fresh customer rehearsals](model-rehearsal.md) |
| Can an operator tie the approved source, PR and two provider charges to one mission? | `make hosted-portfolio` | [Review one connected pilot](pilot-review.md) |
| Can two coordinators independently improve different rules in one file? | `make hosted-pair` | [Detached checks, explicit approval and simulated publication](connected-portfolio.md#two-statements-in-one-file) |
| Can a model plan and deliver two separate file fixes? | `make hosted-joint-model` | [Five on-device runs, builder permissions and simulated GitHub receipts](connected-portfolio.md#two-files-with-the-local-model) |
| Can a verification team test the exact patch from a repair? | `make delivery-audit`, `make pilot-delivery-browser` or [`make pilot-delivery-portfolio`](check-delivery.md#check-a-change-across-two-files) | [Two runs, one changed expectation, one export](check-delivery.md) |
| Can an owner stop an otherwise passing change? | `make hosted-holdout` or `make hosted-holdout-model` | [Extra private examples](connected-portfolio.md#require-extra-owner-checks-before-github-contact) can block publication before the first GitHub request. |
| Can the selected improvement become a checked PR and issue update? | `make hosted-portfolio` or `make hosted-portfolio-model` | [Source handoff and simulated publication](connected-portfolio.md) |
| Can a signed-in customer deliver a checked patch through a dedicated worker? | `make hosted` | [Two customers with simulated provider and GitHub responses](connected.md#rehearse-without-credentials) |
| Can an operator retire exactly one workspace? | `make retirement` | [Removal, rollback and verification of two restored copies](retirement.md) |
| Could a restore accidentally repeat outstanding work? | `make recovery` | [Backup and restore drill](restore.md) |

`make test` uses the Go race detector. `make e2e` starts a separate browser test service on loopback port 7312 with synthetic tenants. Each of `make test`, `make e2e` and `make pools` creates a fresh database in the private cluster and drops it on exit. The demo history stays separate. `make unit` runs tests without PostgreSQL. With Chromium installed, `make verify` adds the checker, restore, scale, lifecycle, cascade, worker pool and browser exercises. The local model pilot is opt-in. Use `make compare` for a separate [288-trial comparison of four team structures](comparison.md). Run `make comparison-report` to regrade the 648 published decisions, including five follow-ups, without any inference.

## Capacity

Use [`ensemble responsiveness sample MISSION`](peer-latency.md#measure-reads-in-a-staging-workspace) from an approved staging workspace to record 1,000 reads before load and again during load. Compare them offline with `ensemble responsiveness compare QUIET.json BUSY.json`.

One [measured half hour](expansion.md#thirty-minutes-through-a-failure) sustained **at least 24 active tool workers**, averaged 35.31 and peaked at 36 through the loss of a process running 12 jobs. All 18,966,528 cases passed in the service and again offline. A second customer completed 30 missions. A [harder two-pool trial](paired.md#the-half-hour-missed-32) averaged 54.66 workers but fell to five. On the private-thread test, [26,000 slots](policy-trials.md#a-minute-above-25000) sustained at least 25,997 jobs for 60 seconds under a one-second progress rule. The minimum fell to 24,858 under a 400 ms rule. A [later half hour](policy-trials.md#a-half-hour-with-half-second-evidence) held at least 27,995 under a 500 ms rule. Recounting its spans at 350 ms gives at least 25,089. At 300 ms that drops to 23,364. The [two-host half hour](two-hosts.md#a-complete-half-hour-on-two-hosts) cleared the 25,000 target down to a 450 ms limit. At 400 ms it fell to 24,520. `make policy-audit` rechecks both sets of timings and the worker trace. The acceptance test requires **25,000 active workers for 30 minutes** and service isolation for another customer.

Try `ensemble capacity plan --config examples/sizing/accounts.json examples/sizing/load.json` to [size a workload](capacity.md#size-a-proposed-workload) under fictional customer quotas and a hard budget. It prints per-account shortfalls and a smaller feasible mix when one exists.

Run `ensemble capacity simulate --scenario all` for the eight offline scheduling scenarios or `ensemble capacity recount --trace examples/intervals.ndjson` to see how a one-nanosecond shortfall fails a continuous test. The [counting guide](capacity.md) explains the evidence rules and limitations.
