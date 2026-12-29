# Proving 25,000 workers are active for one person

[Design review](README.md) · Sizing proposal and offline analysis · 29 December 2026

**Requirement.** One person can direct at least 25,000 distinct workers simultaneously doing model or tool work. The proposed acceptance run uses one mission in one customer workspace and a separate customer running a small control workload. The test should be harder than adding up activity across an hour.

**Status.** The calculations and synthetic scheduling checks below are complete. No infrastructure was provisioned, no production throughput has been measured, and no paid test is authorized by this design.

## What counts

A worker contributes at most one to the count at any instant. Count a unique authorized worker with a current lease, a distinct work assignment and an observed execution interval in an approved model or tool. If replacement and original attempts overlap, count only the current generation. Exclude coordinators, safety monitors, duplicated assignments, parked sessions, queued calls, provider backoff, idle sandboxes, heartbeats, artificial waits and load generators.

* **Model work** starts at a provider execution timestamp if reliable, otherwise at the first streamed output. End at the last output, cancellation or loss of activity. Split intervals across unexplained gaps above a declared tolerance. For opaque non-streamed requests without execution evidence, report in-flight separately.
* **Tool work** requires trusted runner start and finish records plus execution evidence such as CPU, I/O or test progress. Enqueuing a task, waiting for a lock and polling a status page earn no credit.
* **Proof** comes from execution records that workers cannot author. Use a monotonic clock per host and measure wall-clock uncertainty between hosts. Shrink intervals at both ends by that uncertainty. Union intervals per worker, then sweep all interval boundaries in time order, processing finishes before starts at a tie. Use half-open intervals. Report both the minimum overlap over a continuous 30-minute window and its per-second trace. No extrapolation from average RPM. Missing telemetry makes the affected interval unproven.

The sustained 30-minute window is a proposed test duration. It is intentionally stronger than a single peak. Report valid unique outputs and actual quality as separate gates to prevent pointless work from appearing productive.

## Capacity is an explicit choice

A user should be able to request this scale without requiring every task to consume it. A small onboarding fix might need five workers. Large authorized migration studies, independent test matrices or broad evaluations may have tens of thousands of useful partitions. Before a capacity increase, show the next body of work, independent partitions, current bottleneck, forecast, remaining budget, maximum exposure and stopping rule.

**Proposed scale approvals for one person.** A workspace administrator enables large runs. The mission owner selects a maximum worker count, an expiry and a hard financial ceiling. The initial lane allows up to 16 live worker slots, subject to all limits. Expansion to each of 100, 1,000, 5,000, 10,000, 25,000 and 35,000 resident workers needs a fresh authenticated human decision. Each decision grants a ceiling, never a command to fill it. An explicit large-run opt-in is additionally required above 1,000. A mission capped at an intermediate number uses that smaller value for the next gate. Coordinate across missions for the same person to prevent splitting around thresholds. Reducing load is automatic. Resuming within an unexpired, unrevoked grant requires no new decision unless scope or cost limits changed.

The admission controller enforces **resident** slots, which include idle loops, and counts all billable roles against cost and provider limits. The benchmark counts only **active** workers. Coordinators and reviewers have a separate, bounded allocation. Renaming workers cannot bypass a limit.

## Throughput and cost

Let each resident worker make one call per minute with 6,000 uncached input tokens and 500 billable output tokens. Assume 30 seconds in inference, 18 seconds of productive tool execution and 12 seconds of other time. Those durations are hypothetical. Occupancy is 48/60 or 80%. At this occupancy, 31,250 resident workers reach 25,000 active **on average** with no room for variance.

| Resident workers | Average active at 80% | Calls/min | Input tokens/min | Output tokens/min | Model cost/hour at $2 in and $10 out per million |
| ---: | ---: | ---: | ---: | ---: | ---: |
| 25,000 | 20,000 | 25,000 | 150M | 12.5M | $25,500 |
| 31,250 | 25,000 | 31,250 | 187.5M | 15.625M | $31,875 |
| 35,000 | 28,000 | 35,000 | 210M | 17.5M | $35,700 |

At 35,000 residents this is about 583 starts per second, 17,500 simultaneous active model streams and 10,500 simultaneous active tools on average. A 50/50 split by call count with equal token profiles asks each provider for 17,500 requests, 105M input and 8.75M output tokens per minute. Price and limit each real route separately. Leave room for leaders, verification, audio, retries, traffic bursts and other workloads.

Each call at the middle price costs $0.017. Multiplying by the resident count and 60 gives the hourly model estimate. A 30-minute acceptance window alone costs $17,850 in that scenario. Additional work during warm-up, ramp and shutdown also costs money.

| Illustrative uncached short-input mix at 35,000 residents | Input / output per million | Model cost/hour |
| --- | ---: | ---: |
| Small class only, GPT-6 Luna or Claude Haiku 5.5 | $0.10 / $0.50 | $1,785 |
| 70% small, 25% middle, 5% high, equal token profiles | $0.97 / $4.85 blended | $17,314.50 |
| Middle class only, GPT-6.2 Sol or Claude Sonnet 5.6 | $2 / $10 | $35,700 |
| High class only, GPT-6.3 Astra or Claude Fable 5.2 | $8 / $40 | $142,800 |

These are arithmetic scenarios using published standard rates as checked on 29 December 2026. They imply neither equivalent ability nor model access. Model-specific tokenization, cache charges, service tier, regional terms, contracts, reasoning tokens, actual call lengths and retries matter. Excludes tools, leadership, voice, storage, compute, transfer, support and tax. Refresh the rate card at authorization and reauthorize if exposure increases. [OpenAI pricing](https://developers.openai.com/api/docs/pricing) · [Anthropic pricing](https://platform.claude.com/docs/en/about-claude/pricing)

## What the scheduling experiment found

I evaluated a deterministic occupancy model in memory. A worker’s phase is its start second in a repeating cycle. It works for the first 48 seconds of its own 60-second cycle. Staggering the phases avoids a synchronized idle period.

| Scenario, first seed | Minimum active | Mean active | Seconds below target per cycle |
| --- | ---: | ---: | ---: |
| All start together | 0 | 28,000 | 12 of 60 |
| Spread over the minute | 27,851 | 28,000 | 0 of 60 |
| One of 14 equal pools offline | 25,822 | 26,000 | 0 of 60 |
| Two pools offline | 23,833 | 24,000 | 60 of 60 |
| One of two equal providers unavailable without rerouting | 13,842 | 14,000 | 60 of 60 |
| Only 42 productive seconds per minute | 24,361 | 24,500 | 60 of 60 |
| 12 more seconds idle per cycle | 23,224 | 23,333 | 72 of 72 |

**Reproduction.** For worker indices 0 through 34,999, draw one integer phase with Python 3.13 `random.Random(20261229).randrange(period)` from a single generator initialized once per scenario. Pool is index modulo 14. For one or two failed pools exclude indices in pools 0 or 0 and 1 after assigning phases. For a provider outage keep only odd indices. For the last row use a period of 72. At second t count a worker if `(t - phase) mod period < productive_seconds`. Check the sum of all second counts equals residents retained times productive seconds. The synchronized case fixes phase at zero.

I repeated the first three staggered pool configurations over 100 consecutive seeds beginning at 20261229 using a second calculation based on interval boundaries. With all pools present the lowest minimum was 27,688. With one pool lost it was 25,720. Two lost pools missed the requirement in all 100 schedules. The largest one-second burst with all pools was 674 starts.

The model assumes regular work, immediate admission at each assigned second and no correlated interruptions other than those shown. It omits request-time distributions, real queues, startup delays, clock uncertainty, tail latency and provider throttles. It establishes a reason to stagger starts and measure overlap. It cannot certify 35,000 as sufficient.

### Sensitivity to the number of resident workers

I repeated the first-seed calculation for sizes from 20,000 to 50,000 in steps of 250, extending the same sequence of start phases at each size. The first sampled size with at least 25,000 active in every second was 31,500 at baseline, 34,000 with one pool down, 36,750 with two pools down, 36,000 with only 42 productive seconds and 37,750 with 12 extra idle seconds. Neither simultaneous starts nor the assumed loss of half the provider capacity met the target anywhere in that range.

These are sensitivity results for one repeating schedule. Operational sizing needs measured distributions and reserve capacity. To support two lost pools, for example, 35,000 residents would be insufficient under these assumptions. Moving above the proposed 35,000 ceiling needs a new, explicit scale decision and confirmed customer capacity. A forecast in this document grants no authority.

## Operating at this size

1. **Check the customer account before admission.** Verify permitted provider projects, models, spend limits, requests, token budgets, ramp, concurrency and regional availability using customer-authorized evidence. Missing or insufficient capacity produces a specific shortfall and a smaller admissible plan. A customer key alone guarantees no throughput. Stay within provider terms and allocations. [OpenAI limits](https://developers.openai.com/api/docs/guides/rate-limits) · [Claude limits](https://platform.claude.com/docs/en/api/rate-limits) · [OpenAI capacity](https://developers.openai.com/api/docs/guides/reserved-tier) · [Claude service tiers](https://platform.claude.com/docs/en/api/service-tiers)
2. **Split the work.** One possible shape is 35 branches, 40 teams per branch, 25 workers per team. That creates 35,000 worker slots and at most 1,436 lead roles including the root. Leads wake on decisions. Scheduling and aggregation use ordinary software. Pack 100 teams per execution pool across 14 pools, independent of provider identity. A failed pool must not imply a failed provider.
3. **Avoid central fan-out.** One post per worker every five minutes produces about 117 posts/second. Pushing each to every peer would create roughly 4.08 million deliveries/second. A mean of 12 interested recipients produces 1,400 deliveries/second. Keep the workspace forum searchable and pull-based, coalesce notifications and fetch content only on authorized demand.
4. **Budget the physical infrastructure.** At one vCPU and 2 GiB per active tool, 10,500 active tools need 10,500 vCPU and about 20.5 TiB of memory before headroom. Keeping all 35,000 such sandboxes warm would need about 68.4 TiB. Use measured task classes and a smaller warm pool. Keep model-only workers free of shells. Twelve 1 KiB control events per worker-minute imply 7,000 events/second and about 24 GiB/hour before indexes, replication or payloads.
5. **Protect downstream systems.** Materialize a source snapshot once per authorized trust boundary. Run independent tests locally in sandboxes. Aggregate changes to a small number of branches. Serialize GitHub publication by target and obey backoff. GitHub has separate limits on concurrency, requests and content creation. [GitHub REST limits](https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api?apiVersion=latest)
6. **Decline excess work honestly.** Control budgets and suspension messages take priority over new assignments. Preserve independent capacity for another tenant and for verification. If activity drops below target, report actual capacity and the limiting resource. Do not mask a shortfall with duplicate workers, artificial delay or automatic cross-provider disclosure.

### What a capacity test report must include

Before any funded run, freeze the eligible work manifest, quality checks by job class, provider mix, region, account limits, failure policy, comparison workload and exact start rule. Declare the ramp and measurement window in advance. A proposed start is the first qualified minute boundary after the authorized ramp. Record failed starts and every attempt. Do not select the best half hour after looking at the results.

* **Owner and evidence.** Publish an access-controlled run identifier, one sponsoring principal, eligible work count, observed interval coverage, uncertainty bounds, instantaneous minimum, time below target, active model and tool counts, valid unique completions and reconciled spend. Retain the protected inputs needed for an independent recount. A single observed dip below 25,000 fails the continuous requirement.
* **Other customers.** First measure the same scripted small workload in isolation. Repeat it with reserved resources while the large run is active. As a starting target, require at least 1,000 latency samples per condition, no customer isolation violation, no rejected emergency stop, and p95 control request latency within 20% of the isolated baseline. Require an absolute latency objective agreed before the run as well. Split control latency from provider execution time.
* **Stop and recovery.** Exercise pause on the second workspace during the measurement, then on the large mission immediately after the window. Measure receipt to admission closure, time to each worker’s termination and time to reconcile remote requests separately. No fresh release can follow the recorded stop decision. An unconfirmed remote effect keeps the run open for reconciliation.
* **Fault tolerance.** Report steady capacity separately from loss of one pool, two pools or one provider. Do not present an uninterrupted healthy run as evidence of capacity under failures. A fault that prevents trusted counting invalidates the affected measurement.

[Runtime](architecture.md) · [Acceptance tests and rollout](validation.md)
