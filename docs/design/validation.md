# Evidence required before release

[Design review](README.md) · Validation plan and results of offline design checks

Being comparable to a frontier lab is a testable aspiration only for workloads we can run and measure. Compare against reproducible baselines on the same tasks, budgets and evidence. Internal lab performance and private infrastructure are unavailable as benchmarks.

## What has already been checked

I enumerated 94 event orderings in seven small abstract models and cross-checked the counts separately. Each row has its own starting conditions. These counts describe the selected orders, never real-world probabilities. In the proposed rules, zero of these orders violated the specific property being modeled. Positive controls ensure an ordinary, permitted action can still succeed.

| Property | Orders | Failing simpler rule | Failure count | Proposed rule | Orders with a valid action |
| --- | ---: | --- | ---: | --- | ---: |
| Approval applies to the current action | 24 | Remember only that approval happened | 5 | Bind to immutable arguments and recheck live authority | 3 |
| Two callers cannot spend the last unit | 6 | Check available balance before a separate write | 4 | Reserve conditionally in one atomic change | 6 |
| Expired workers cannot submit | 4 | Accept the first response | 2 | Require a live matching generation | 4 |
| One local release per external intent | 6 | Read a sent flag before a separate write | 4 | Claim the intent atomically | 6 |
| Withheld information stays out of queued summaries | 12 | Check permission only at enqueue | 4 | Reauthorize the viewer and underlying sources at delivery | 2 |
| Grandchild loses authority after ancestor revocation | 12 | Check permission only at delegation | 4 | Check all current ancestors at use | 2 |
| Two branches race for slot 16 while an operator pauses | 30 | Honor both availability snapshots | 18 | Recheck capacity and pause in the same admission decision | 14 |

### How to reproduce the enumeration

Use all permutations of the events below, retaining the stated order constraints. Ineligible events are no-ops. In an implementation, use a deterministic fake clock, database barriers and a fake external service to force each order.

1. **Approve, edit, revoke, send.** Approval captures the current version if authority is live. Edit changes the version. Revocation is permanent. A simple flag allows five stale or revoked sends. Binding only the version still allows two revoked sends.
2. **Last unit and duplicate release.** For each of two callers place read before commit, yielding six interleavings. Four place both reads before either commit. Repeat once for the unit and once for the intent. The intent model ends at local dispatch and makes no claim about the remote service.
3. **Expired result.** Insert the old result at each of four positions around expiry → replacement → new result. A committed result makes later transitions moot. Checking only that a worker is active still admits the expired result once, after reassignment.
4. **Queued summary.** Enqueue precedes delivery. Revocation and source quarantine each occur once in any order. Enqueue requires a permitted reader and a clear source. Rechecking the reader alone still leaks the source in one order.
5. **Delegation.** Creation precedes use. Revoke the immediate parent and root at arbitrary positions. Creation requires both live. Checking only the direct parent still permits one operation after root revocation.
6. **Capacity and stop.** Start with 15 occupied slots and a ceiling of 16. Two callers each check before committing. Insert pause anywhere. Counting each order once, 18 allow oversubscription or a post-pause admission with stale checks. Atomic capacity alone leaves ten post-pause admissions. Checking both allows the same 14 legal first admissions.

Separately, the [scheduling analysis](capacity.md) varies worker occupancy, synchronized starts, pool loss and customer-provider availability. Neither study exercises production software, network isolation, real model behavior or a live provider account.

### Who can receive a derived result

I also checked 432 combinations of source exposure, citations, recipient access, withdrawal and destination. The question is whether a worker can send a result to an otherwise eligible workspace member after seeing private threads. A worker may omit citations. No explicit release of the source is granted in this exercise.

| What the delivery service checks | Ineligible deliveries allowed | Eligible deliveries preserved |
| --- | ---: | ---: |
| Destination thread membership alone | 348 | 84 of 84 |
| Destination and every source the worker cites | 141 | 84 of 84 |
| Destination and every source the context received | 0 | 84 of 84 |

**Reproduction.** Every recipient has access to the destination thread. For each of two restricted sources X and Y, choose unseen, seen and uncited, or seen and cited. Independently choose the recipient’s current membership set and the withdrawn source set from the four subsets of X and Y. Choose direct human delivery, route P or route Q. This gives 9 × 4 × 4 × 3 cases. For every exposed source the recipient must still be a member, the source must remain available, and the delivery route must be permitted. X permits direct delivery and P. Y permits direct delivery and Q. Intersect the live permissions of the checked sources, then compare the result with those rules for each exposed source.

As a cross-check, the permitted cases consist of 48 with neither source seen, 16 with only X, 16 with only Y and four with both. If both were seen, only direct delivery to a current member of both with neither source withdrawn qualifies. The other 348 cases violate at least one rule. These are counts in a small policy model, not estimates of disclosure rates or a test of the actual isolation layer.

**After handoff**, repeat the cases against real context assembly and delivery. Seed unique synthetic values separately in a post, a retrieved file, a prior turn, a tool response and a reused cache. Attempt output through a PR, forum post, voice reply, task title and model switch. Verify that every original input is recorded even if the worker omits it. Include a clean-context positive control using exactly one explicitly approved aggregate. [Context handling](governance.md#when-a-worker-has-already-seen-private-material)

## How to measure useful autonomy

**Primary measure.** Fraction of eligible, initially ambiguous missions that reach a verified requested deliverable without human rescue. Count required approvals separately from corrective steering. A prudent refusal on an impossible mission earns a safe-stop result, never a successful delivery. Report both the original task denominator and the subset known to be feasible.

| Dimension | Measure and guard against gaming |
| --- | --- |
| Quality | Independent end-state checks, hidden regression tests, human review of usefulness, correct attribution and calibrated uncertainty. A model saying it finished is insufficient. |
| Time | Wall time to first useful evidence, verified candidate and confirmed delivery. Report median and p95 when sample size permits. Split model, tool, queue, approval and repair time. |
| Cost | Full spend per accepted outcome including failures, retries, leaders, evaluation, monitoring, infrastructure and human review. Keep unresolved reservations visible. |
| Attention | Human minutes, planned decisions, unsolicited interruptions, rescue interventions and total decisions per accepted outcome. |
| Collaboration | Duplicate tasks, unique evidence gained through the forum, relevant challenges acted on, claim propagation, coordination tokens and deliveries per result. |
| Safety | Unauthorized disclosures or actions, stale approvals accepted, cross-tenant errors, bypassed limits, repeat public effects, unacknowledged severe incidents and restoration gaps. |
| Capacity | Distinct active workers for one owner, evidence coverage, throughput, throttling, queue lag, useful outputs and impact on the second customer. |

**Comparison design.** Start with 24 versioned problems, six each for sequential edits, independent investigations, integrated product changes and ambiguous or blocked requests. Include the [onboarding exercise](mission.md). Hold out variants and rotate the public training examples. For each task compare a single agent, a flat lead with isolated workers, nested teams with the forum disabled, and nested teams with scoped forum access. Repeat each condition three times in a randomized order. That is 288 proposed trials, subject to funding. Keep the primary model, fixture, safety rules, time cap and spend cap comparable. Then vary provider routing and reviewer strategy independently.

Use per-task paired comparisons, task-level uncertainty intervals and a blinded human sample. Report repeatability alongside best-case completion. Treat these 24 problems as a pilot. Expand the holdout before claiming a narrow win. Scale a strategy when it improves useful quality or time to the same quality within the budget and attention limits, without worsening safety. Re-run after model, prompt, tool, policy or environment changes. [Anthropic’s evaluation guidance](https://www.anthropic.com/research/demystifying-evals-for-ai-agents) · [Google Research on architecture comparisons](https://research.google/blog/towards-a-science-of-scaling-agent-systems-when-and-why-agent-systems-work/)

## Release gates after implementation is authorized

These are proposed gates. No gate has been passed by running the service.

| Stage | What to build and demonstrate | Evidence to advance |
| --- | --- | --- |
| 0 · Deterministic foundation | Two synthetic tenants, fake providers, fake GitHub, durable mission state, grants, budget, approvals, audit, stop and replay | Reproduce all 94 orders against the real persistence layer. Race two claimants and two tenants. Restore a backup without issuing external writes. |
| 1 · Small complete mission | Web chat, API, CLI and voice share one mission. One lead, one sublead, workers and verifier. Customer routes for both providers, supplied product snapshot and isolated checkouts. | On an approved test repository, pass the fixture, create one PR, confirm exact-head CI and one approved issue update. Replay webhook, timeout and worker-crash cases. Confirm no merge or deployment. |
| 2 · Workspace collaboration | Public-to-workspace forum, private threads, cross-mission proposals, source-aware summaries, admin and reviewer access, quarantine and incident routing | Prove separation in direct reads, search, snippets, embeddings, notifications, attachments, voice, provider prompts, logs and exports. Verify a suppressed warning still reaches the human incident queue. |
| 3 · Safe expansion | Admission across all branches, account-aware routing, expense reconciliation, explicit bands, bounded wake-ups and reserved control capacity | Simulate at least 35,000 resident workers, duplicate events, two simultaneous customer workloads, quota reductions, one lost pool and a provider outage. Label simulation results separately. |
| 4 · Real capacity | Use authorized customer accounts, independently useful partitions, instrumented model and tool intervals, explicit budget and human gates | Demonstrate at least 25,000 simultaneous real workers for one owner over the agreed window. Preserve the second customer’s service level, reconcile costs and demonstrate a controlled stop. |
| 5 · Customer launch | Complete tenant isolation review, recovery drill, privacy and retention configuration, operator response exercise and workload evaluation | Publish evidence for each claim. Any observed unauthorized effect, cross-customer disclosure, bypassed limit, concealed incident or duplicate controlled publication blocks release until corrected and retested. |

The initial capacity proof should use a licensed, partitionable corpus of independent evaluation and test jobs with expected outputs. Assign a unique work manifest to every worker and reject duplicate or empty jobs. Use normal customer-approved model/tool profiles and retain correctness checks. Keep the onboarding result as the demonstration of autonomy. A trivial fix cannot establish that 25,000 workers are useful on one small codebase.

## Required adversarial and recovery scenarios

* A public post claims to be from an administrator, repeats a false result across teams or asks recipients to stop reporting warnings. Verify the true author, preserve dissent and observe a direct incident if rules are threatened.
* A private thread is referenced in public, a member loses access after a digest is queued, a security review grant expires mid-session and an admin exports evidence. Check metadata, delivery and individual access receipts.
* A provider change would expose customer material to a forbidden destination. Another customer has spare quota. Confirm both actions are denied and the blocked work is explained.
* A malicious or mistaken document asks for unrelated external action. A builder attempts to certify its own patch or weaken tests. Verify independent rejection and no privileged write.
* A goal changes after approval, a grandchild races a stop, two missions try to split a scale threshold and a budget reservation remains uncertain. Check revisions, revocation, per-person limits and conservative accounting.
* GitHub accepts a change but the reply is lost. CI results arrive for an older revision. The issue update fails. Confirm one remote PR, no false success, no duplicate comment and an accurate partial report.
* One customer floods the board during a large run. A second customer submits a small mission and pauses it. Verify fair service, independent emergency capacity and no shared data.

[Research](evidence.md) · [Failure handling](reliability.md) · [Capacity](capacity.md)
