# What Ensemble has demonstrated

The [design review](design/README.md) records the original proposal. This page separates repeatable implementation results from the remaining [release requirements](design/validation.md#release-gates-after-implementation-is-authorized). A passing test run is evidence for its own workload and environment.

**Use today** for a [supervised alpha](alpha.md) with synthetic inputs. A clean-session browser walkthrough reached 28/28 checks with the scripted team and 84/84 with the on-device model. Both allowed a follow-up question and a verified patch download. These were automated walkthroughs on a local Mac. Independent tester feedback is pending. Start at the [quick start](../README.md#run-locally). Try the on-device team for real local inference. Inspect the independent verdict, download the patch and compare the files. A separate [connected deployment](connected.md) is available for controlled integration testing.

**Keep customer launch on hold.** No public SaaS instance, hosted model quota, live GitHub installation, production data or 25,000-worker hosted capacity is established by this repository. No equivalence to another company's private system has been measured.

## Evidence by stage

| Goal | Best evidence so far | What remains |
| --- | --- | --- |
| [Isolate customers](#foundation) | Two synthetic tenants, separate logins, race tests and recovery drills | Repeat on the intended storage and infrastructure |
| [Finish an ambiguous mission](#one-mission) | A local model team chose a problem, changed code and produced a [reviewable Git bundle](portfolio.md). The [updated local builder](field-study.md#default-after-the-combined-trial) delivered [29 of 32 reserved synthetic requests](field-study.md#reserved-results), up from 19. | Broader work beyond the supported tasks, live provider charges, an authorized PR and exactly one issue update |
| [Govern communication](#workspace-discussion) | Workspace forum, restricted threads, time-limited review and [sampled inspections](forum-review.md) | Independent privacy review, languages used by customers and real incident response |
| [Control growth](#expansion) | Bounded delegation, advance spending reservations, approval bands and a [26,000-worker recall](recall.md) | Repeat with live accounts, service failures and customer-specific budgets |
| [Sustain 25,000 active workers](#real-capacity) | The [model-led trial](two-hosts.md#letting-the-model-choose-shorter-assignments) measured at least 27,995 active tool jobs under one owner for 30 minutes at a 500 ms progress limit. The separate host met its latency target. The workspace sharing the busy host missed it. A [one-minute recovery test](uniform-loss.md#recovery-during-a-full-minute) sustained 26,618 with 1,000 interrupted jobs at 500 ms, falling to 23,775 at 450 ms. A [full half hour with interruption](two-hosts.md#recovery-with-longer-assignments) missed the continuous target for 1.34 seconds. | Repeat on the intended fleet with tenant isolation, independent instrumentation, interruption and cost reconciliation |
| [Offer hosted service](#customer-launch) | [Two synthetic customers on five Kubernetes nodes](cluster.md#two-customer-result), separate publication, identity and recovery checks | Live operations, security sign-off and customer-specific acceptance tests |

The mission and capacity rows measure different abilities. The team that changed the onboarding code was small. The tens of thousands of workers each checked distinct inputs to a policy. Combining both numbers into a claim about 25,000 coding agents would be misleading.

### Foundation

[Two customers, 94 persisted event schedules, races and restore](control-drills.md#local-evidence). Run `make test recovery isolation`. The [restore drill](restore.md) quarantines work before a service starts.

> Rehearse on the intended infrastructure, backup medium and access roles. Document acceptable data loss and time to recover.

### One mission

The [local four-file team](calendar.md#calendar-results-on-1-january-2027) delivered 10 of 18 calendar changes, up from five. It used 613 calls instead of 528, lowering calls per delivery from 105.6 to 61.3. Eight requests still stopped. The result is specific to the three calendar features and the supplied checks.

Across [three synthetic products](questions.md#would-stopping-after-two-findings-help), the team delivered 29 of 54 repairs. An experimental limit on repeated assignments saved calls but lost one prior success. We kept the existing team.

On a [getting-started checklist](check-delivery.md#check-every-combination-after-a-repair), one disagreement in 32,768 additional examples withheld the local bundle. Changing the owner's expectation allowed export on the same mission. A second run reproduced both decisions and the same bundle bytes on retry.

[Separate processes with two on-device models](connected-portfolio.md#two-local-models-behind-separate-task-and-publisher-processes) passed a two-file repair and withheld two others. [Losing two model replies](connected-portfolio.md#losing-two-replies-before-publication) preserved both reservations. The [workspace check](worker-pools.md#find-missions-without-a-reporting-worker) distinguishes missing task workers from missing publishers.

[Pre-launch checks](launch.md), [two account routes selecting a protected check](account-readings.md), [on-device inference](on-device.md), [five authenticated model rehearsals](model-rehearsal.md), [approved tool use and model receipts](analysis-tools.md), [Git commit intake](intake.md), [two measured choices with complete Git trees](portfolio.md#both-recorded-runs), [owner acceptance checks](owner-checks.md), [separate verification of a two-file delivery](check-delivery.md#check-a-change-across-two-files), [extra examples before GitHub contact](connected-portfolio.md#require-extra-owner-checks-before-github-contact), [model selection and separate checker processes](model-lead.md), [nested delegation](delegation.md), [two builders with separate file assignments](connected-portfolio.md#two-files-with-the-local-model), [browser voice](voice.md), CLI and API.

[`make hosted`](connected.md#rehearse-without-credentials) exercises two customers over TLS, OIDC, a dedicated worker login and verified delivery. Provider and GitHub responses are simulated.

In a [local model comparison](model-size.md#result-on-31-december-2026), 4B met 55 of 60 routing expectations but chose a wrong package once and launched three checks outside the requested scope. The 8B reader avoided those errors and missed 11 valid requests. A [revised second reading](scope-study.md#requested-behavior-result) recovered ten correct matches and also launched a duration test for a double-booking question. A [fixed order](scope-study.md#fixed-order-result) met both development criteria, then started 10 checks for 24 unsupported requests on the two fresh catalogs. The original build started 11. Neither qualified. The [whole-request trial](scope-study.md#whole-request-result) refused all 44 unsupported requests but also stopped 66 of 80 valid checks. A [single yes or no question](scope-study.md#single-question-result) recovered valid work but also launched 12 unsupported checks. [Adding examples](scope-study.md#example-prompt-result) reduced that to ten, losing six valid launches overall. Keep the approved menu narrow.

The [plan review](assumptions.md#compare-the-plan-with-the-result) pairs the original hypothesis with the selected change and its independently checked score. It can expose a wrong explanation even when the code passes.

> With authorized accounts, use a dedicated test repo and issue. Check the actual branch, PR, check identity and revision, single comment, provider bills and absence of merge or deployment. Test failure and recovery with the real services.

### Workspace discussion

A worker's [input receipt](claims.md#inspecting-a-specific-turn) links an authored post to the assigned task, the lead and any intervening coordinators. It records the worker's forum, delegation and edit permissions at assignment. Older receipts cannot establish those permissions.

[Repeat and clipping counts by role](forum-review.md#which-roles-see-repeated-or-partial-posts), [independent spot checks of approved excerpts](forum-review.md), [restricted threads and release decisions](control-drills.md#review-a-private-finding), [4,096 private-read decisions checked against the database](policy-checks.md), [independently authorized repeat requests](independent-checks.md), [snapshot limits](control-drills.md#limit-reuse-to-one-product-snapshot), [mixed-provider delivery checks](control-drills.md#exercise-the-boundary), [challenges and attribution](claims.md), [screening and direct escalation](board-screening.md) and [source holds](incident-trace.md). Run `make e2e` and, on supported hardware, `make pilot-screen`.

> Perform independent tenant and privacy reviews across every deployed path, including logs, third-party retention and backups. Test local languages and human incident response. Reassess whenever adding a new delivery channel.

### Expansion

[Worker limits](scale-reviews.md), [stop receipts](recall.md), [account pauses](connected.md#provider-waits-and-hard-limits), [35,000 synthetic leases](control-drills.md#thirty-minutes-of-reservations), [an admission failure and a later pass](lease-storage.md#the-admission-deadline), [HTTP pause under forum traffic](forum-load.md), [simultaneous failures across 28,000 jobs](failed-checks.md#twenty-pools-of-1400-assignments) and [worker loss during real checks](processes.md).

> Validate shared infrastructure under noisy peers, provider failures and sustained churn. Set independent service objectives for each customer and verify prompt emergency control under the production topology.

### Real capacity

[Two lost processes](policy-loss.md) left 48 interrupted jobs. All 48 finished on fresh attempts. The original 31.54 million provisional checks earned no credit. The minimum was 112 workers against 96 required for a minute. A second workspace on the same machine missed its relative read latency goal.

The [54-process rehearsal](uniform-loss.md#second-rehearsal-on-1-january-2027) recovered every one of 1,000 interrupted assignments. The observed minimum was 24,709 workers during the prescribed minute. It fell short for 0.609 seconds. The neighboring workspace also missed its latency target.

[Observed execution intervals](capacity.md), [protected evaluations](evaluations.md) and [a half hour with four workers](matrices.md#a-measured-half-hour).

A [second run](resilience.md) sustained at least eight through process loss and replayed all 37,044,000 outcomes.

A [third half hour](expansion.md#thirty-minutes-through-a-failure) maintained at least 24 through a 12-job interruption. Both passes matched on all 18,966,528 cases.

A [60-job half hour](paired.md#the-half-hour-missed-32) fell below its target of 32 for 146.782 seconds.

A [repeat on the same input](paired.md#a-shortfall-in-the-final-two-seconds) missed for 1.837 seconds. Both passes matched on all 16,384,000 cases.

A [32-million-case follow-up](paired.md#a-larger-workload-lost-coverage-early) missed 32 workers for 32.5145 seconds, all in the opening eight minutes.

A [second 32-million-case attempt](paired.md#a-full-half-hour-through-two-interruptions) kept 40–60 tool workers active through both pool interruptions during the half hour. All 20 jobs were reassigned about 22.95 seconds after the first signal. All grades survived independent replay. All 30 peer probes completed. The machine was quieter during the window and the earlier miss still counts.

A [30-minute policy trial](policy-trials.md#a-half-hour-above-25000) measured at least 27,982 time-shared tool jobs with a one-second progress gap. Both passes matched on 22,330,474,496 inputs. With a 500 ms cutoff the conservative minimum falls to 2,654. The second customer's read p95 rose from 0.885 to 40.421 ms.

A [new minute](policy-trials.md#a-minute-with-half-second-evidence) with the 500 ms limit sustained at least 25,910. All 4,607,442,944 cases matched twice.

A [full half hour](policy-trials.md#a-half-hour-with-half-second-evidence) at 500 ms sustained at least 27,995 and matched twice on 48,547,233,792 inputs. The second customer's p95 rose from 0.731 to 5.455 ms, missing the isolation target.

The [two-host half hour](two-hosts.md#a-complete-half-hour-on-two-hosts) repeated both passes, minimum 27,998 at 500 ms and 24,520 at 400 ms. The separate Linux observer passed all four latency samples. The shared observer missed all four. [Isolation tests](peer-latency.md) continue. The [first half hour with model selection](two-hosts.md#when-the-model-chose-the-full-workload) stopped with only 80 of 30,000 assignments graded. The [larger grid with model selection](two-hosts.md#what-happened-on-the-larger-grid) stopped after 44 of 30,000 grades. Neither run earned concurrency credit. The [model-led trial with shorter assignments](two-hosts.md#letting-the-model-choose-shorter-assignments) and a 12% larger time allowance finished all 33,600, matched the reference twice and sustained a minimum of 27,995 at 500 ms or 26,839 at 400 ms. Again only the separate observer met the latency target.

In the [first half-hour recovery trial](uniform-loss.md#half-hour-recovery-result-on-1-january-2027), all 1,000 interrupted jobs were replaced and all 48.55 billion decisions matched on replay. The minimum fell to **7,978** in the final 97 seconds as jobs finished. The workspace on the same machine missed its latency target. The second machine had no valid observation.

With [longer assignments](two-hosts.md#recovery-with-longer-assignments), all 1,000 interrupted jobs recovered and all 62.48 billion comparisons agreed. Activity fell to **24,323** with two shortfalls totaling 1.34 seconds. The first occurred before process loss. The separate workspace met the latency target, and the workspace sharing the machine missed it.

> At least 25,000 distinct authorized workers must be doing model or tool work at every instant of the target window for one owner. Preserve the second customer's service, reconcile bills, exercise stop and publish independently checkable coverage.

### Customer launch

[Two Kubernetes runs](cluster.md#first-connection-result-with-calico) completed login, onboarding and replacement. On kindnet, five of six guarded pods initially reached a forbidden destination. On Calico with a policy wait, no first-attempt openings were observed. The [rendered startup check](cluster.md#result-with-the-service-image) passed for the API, worker and both replacements. A [third service role](cluster.md#result-with-a-delayed-publisher) kept all four pending effects from being published until the publisher started. All six initial and replacement service pods passed and all 42 subsequent connections matched the policy. These runs used synthetic endpoints. Test the actual environment, including enforcement outages, before releasing credentials.

[Two customers shared a five-node cluster](cluster.md#two-customer-result). All 88 policy probes matched expectations. Neither authenticated administrator could read the other customer's mission. While each service pair was replaced, the other customer completed all 64 sampled reads in total. This does not guarantee uninterrupted availability.

[Cross-workspace review](stage-review.md), [deployment checks](deployment.md), [Kubernetes staging and a TLS process drill](staging.md), [tested node placement by workspace and role](staging.md#reserve-a-workspace-and-role-on-separate-nodes), [dedicated logins](database-identity.md), [separate publication credentials](separate-publication.md), [recovery](restore.md), [one-workspace retirement and backup checks](retirement.md) and [security reporting](../SECURITY.md) are available.

> Resolve earlier gates. Review isolation, secrets, egress, storage, class-specific retention, deletion of external copies, support access, alerts and incident drills. Establish customer-specific acceptance tests and explicit operating authority.

## How to interpret an autonomous result

The [four-file product trial](community.md#first-measurement) raised the difficulty. The first team solved 7 of 18 synthetic repairs and left both healthy versions alone. Each accepted patch passed both suites and matched the full Git tree. The first run’s expense inspection stopped on an invalidated local call, so its token total and discussion audit are incomplete. A [fresh run with complete accounting](community.md#repeat-with-complete-accounting) retained six successes with identical patches and lost one.

The [builder experiment](community.md#decision-on-1-january-2027) delivered 9/18 in the first product. On a separate media editor it delivered 5/18 against an original 4/18. One extra edit could be omitted and two changes replaced a call to a faulty helper. The candidate missed both the required gain and the file-scope goal. The default stays unchanged.

* The default exercise executes deterministic policies against a sealed application. The optional local model handles bounded tasks using real inference. A connected provider or GitHub test that substitutes HTTP responses is labeled as such. An email, production change or paid request is never needed for the default verification suite.
* A passing checker establishes the behavior it tested. For the onboarding fixture, a person returning from sign-in reaches the invited workspace. Improvement in actual customer activation requires a later [product measurement](measurements.md).
* [Change outcomes](outcomes.md) separates verified deliveries, restarts, unfinished work and withdrawals for each route. It includes failed attempts in the cost per delivery. Administrators can [compare all owners](outcomes.md#comparing-all-owners-in-a-workspace) within a fixed start window without exporting mission identities.
* In a [three-way repair trial](repair-study.md#decision-on-31-december-2026), a wider menu with one proposal passed 26 of 32 requests, up from 23. A two-proposal variant passed 27, but the only extra success did not use the second proposal. Keep one proposal per submission.
* In the [matched 4B and 8B trial](repair-study.md#model-size-result), 4B delivered 27 of 32 and 8B delivered 10. The larger lead stopped 20 missions citing safety. Keep 4B as the local default.
* [Brief-informed builder proposals](brief-study.md#development-result) delivered 31 of 32 familiar requests, up from 27. Tokens per delivery fell 17.5%. On [32 different requests](field-study.md#reserved-results) the new local default delivered 29, up from 19. Tokens per delivery fell 35.3%.
* [Filtering routine forum excerpts](forum-study.md#development-result) cut repeated selections from 241 to 10 on 16 team missions. The candidate delivered 14 changes and the control delivered 13. On the [reserved set](field-study.md#reserved-results), repeated selections fell from 222 to 18 and deliveries with discussion rose from 9 to 10. The [combined configuration](field-study.md#default-after-the-combined-trial) delivered 28/32 and missed the efficiency target. The filter remains experimental.
* Compare teams with a simpler baseline. In the [first full-mission comparison](mission-trials.md), giving the team a board increased model calls and reduced the number of tasks completed on a small synthetic set. After developing on those tasks, the team with discussion passed 22 of 22 and the other team passed 21. [Twelve further jobs](mission-trials.md#a-separate-set-after-freezing-both-builds) with the same discussion setting per job gave the original build 4 passes and the revision 7, with two regressions. The [paired pilot](comparison.md) found that adding agents could raise the cost of a correct answer without improving accuracy. The [recommendation experiments](recommendations.md) expose order effects. These small fixtures cannot predict the success rate on a blind backlog of customer work.
* A configured slot, a reservation, an active process, a page of provisional results and a verified interval mean different things. Only qualified intervals count toward simultaneous work. A simulated load test earns zero such credit.

## Before the first funded trial

Use the [pilot checklist](first-pilot.md) to agree on scope, rehearse recovery and check the outcome before expanding access.

Freeze the mission, source digest, acceptable outputs, allowed providers, cost ceilings and stop policy. Review [model assignments and shared limits](model-check.md) offline. Obtain account authorization before checking provider metadata. Verify the deployment with `ensemble validate` and `ensemble validate --worker` in the corresponding environments. For a separate publication pool also run `ensemble validate --publisher` in its own environment. Check [recent worker reports](worker-pools.md#check-the-worker-processes), the [capacity forecast](control-drills.md#preview-an-increase) and the [account plan](capacity.md#size-a-proposed-workload). Start with an isolated read-only trial. Keep a separate operator able to freeze each workspace.

Use [one linked pilot review](pilot-review.md) to check a detached change against its original plan and provider statements. On confirmed delivery, [compare the current GitHub state](github-audit.md) against the exported record. Preserve the result and time of observation.

Record the commit, configuration revision, predeclared workload and every failed attempt. Include unresolved effects, external prices and actual charges. [Compare the operator's statement](statements.md) separately for each model account. Keep raw customer records inside their authorized boundary. Rehearse publication only after separately approving the [repository and CI path](connected.md#optional-github-app). Supply independent review of quality, safety and recovery before widening access.
