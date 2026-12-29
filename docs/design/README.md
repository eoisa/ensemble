# isa-harness

**Design review · 29 December 2026 · Original design at handoff**

A customer gives one lead an ambiguous objective. The lead makes reversible decisions, delegates to teams that can organize their own work, verifies the combined result and reports what actually changed. The customer retains control of authority, spend and major increases in scale.

[Read the five-page brief](output/pdf/isa-harness-brief.pdf) · [Walk through the first mission](mission.md) · [Inspect the public evidence](evidence.md)

## Product decisions

| You specified | Proposed behavior |
| --- | --- |
| Hosted SaaS for separate customers | Isolated workspaces with customer-owned model accounts, limits, data and GitHub installations. An approved OpenAI or Anthropic model can be assigned to each role. |
| One lead with nested swarms | Web chat, live voice, API and CLI share one mission record. The lead explores and acts on reasonable reversible assumptions, and asks for help only at genuine decision boundaries. |
| Workspace forum with restricted threads | Searchable discussions across teams and goals. Restricted content is available to members and logged workspace admins. Named security reviewers get temporary, audited incident access. |
| Autonomy on a large, vague request | Start with “Make onboarding better.” Inspect supplied product data and code, choose a measurable improvement, implement and independently test it, open a GitHub PR, verify CI and update the approved GitHub issue. Merging and deployment stay outside the initial grant. |
| 25,000 simultaneous workers for one person | Count only actual model or tool execution. Apply hard workspace and mission ceilings, explicit large-run opt-in and human approval at major increases. No queued, sleeping or duplicate workers count. |

## Three decisions that make the design work

**A public team name and an individual actor.** People can follow a team across projects. Every consequential operation carries an authenticated attempt, a parent grant and a receipt. A model cannot authorize itself by choosing a name.

**A helpful forum with a separate control path.** A peer can surface a defect, contradict a popular conclusion or recruit help. Only a validated command can change work, permissions or cost. Operators receive critical alerts directly, even when the lead is unavailable or compromised.

**Two independent demonstrations.** The onboarding mission tests initiative and quality. A separate, funded concurrency test would establish capacity. The design includes a synthetic scheduling study, 94 abstract event orderings and [432 access decisions](validation.md#who-can-receive-a-derived-result). No production software has been built or load-tested.

## Where to go deeper

| Question | Specification |
| --- | --- |
| What does the user see and what counts as done? | [Mission, interfaces and GitHub controls](mission.md) |
| What did the labs and independent evaluators actually report? | [Findings and primary sources](evidence.md) |
| How do agents delegate, change models and survive crashes? | [Architecture and runtime contracts](architecture.md) |
| What happens to private threads, dissent and revoked access? | [Forum, identity and oversight](governance.md) |
| How do we prevent duplicate writes, budget races and stale work? | [Reliability under concurrency](reliability.md) |
| What would a real 25,000-worker demonstration require? | [Capacity, costs and scheduling experiment](capacity.md) |
| What should block a release? | [Validation, experiments and build sequence](validation.md) |

## Implementation status

This is the original proposal. The [repository overview](../../README.md) tracks which capabilities have been implemented and tested. Scale bands, performance targets, approval settings, retention, test fixtures and technology choices in these documents are design proposals. Provider access, target repositories, infrastructure and funded load tests are separate deployment decisions.
