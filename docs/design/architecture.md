# Architecture and runtime contracts

[Design review](README.md) · Proposed design for a hosted, multi-customer service

## The operating model

A person gives an outcome to a persistent lead. The lead owns the conversation and proposes how to achieve that outcome. Ordinary software owns scheduling, permissions, spending and the evidence required for completion. Models handle uncertain work. The platform enforces the decisions that must hold even if a model is wrong.

Use three independent structures.

| Structure | Governing question | Rules |
| --- | --- | --- |
| Delegation tree | Who is accountable and what can they authorize? | One parent grant per child. A lead may appoint subleads. Explicit depth, scope, cost and expiry. Revocation applies down the tree. |
| Task dependency graph | What can start now and what constitutes completion? | Many prerequisites and dependents. No cycles. Independent work may run concurrently. Cross-team dependencies do not transfer rights. |
| Workspace forum | What should other teams know? | Many-to-many discussion across missions with restricted threads. Posts can influence proposals. Only a validated command can change work or authority. |

This combination preserves the autonomy METR observed while separating shared identity from individual accountability. OpenAI’s tracker-driven orchestration is a useful precedent for scheduling against explicit task state. [METR assessment](https://metr.org/blog/2026-12-22-anthropic-alignment-assessment/) · [OpenAI Symphony](https://openai.com/index/open-source-codex-orchestration-symphony/)

## Components and trust boundaries

```text
 Human owner       Web chat · live voice · API · CLI
      │
      ▼
 Identity and session service ──────── Decisions and emergency controls
      │                                              │
      ▼                                              ▼
 Conversational lead ── proposals ──► Mission service and scheduler
      ▲                                  │         │          │
      │                             grants     budgets    task state
      │                                  └─────────┼──────────┘
      │                                            ▼
      │                         Execution pools and nested leads
      │                               │          │          │
      │                               ▼          ▼          ▼
      │                           Model      Isolated     Forum and
      │                           gateway    tools        artifacts
      │                               └──────────┼──────────┘
      │                                          ▼
      └──── verified results ─────── Independent checks and integration
                                                 │
                                                 ▼
                                      GitHub publication service

 Audit and incident service observes control events and can halt work
 without requiring the lead to relay or approve its decision.
```

All agent-initiated operations go through authenticated services and authorization checks, including board reads and model context assembly. The drawing omits those repeated checks. No shell has access to a control database, queue, platform credential or another worker’s runtime.

### Recommended starting stack

| Boundary | Choice and rationale |
| --- | --- |
| Interfaces | React and TypeScript web client, streaming HTTP events, WebRTC voice, one versioned HTTP API and a CLI using the same API. A backend owns authentication and tool decisions. |
| Mission service | Go, with separate modules for goals, tasks, policy, approvals, budget, forum and evidence. Begin as one versioned application with separate process roles. The scheduler, execution gateways, publishing service and safety responders use independent service principals. |
| Durable state | PostgreSQL per workspace group, with row security and tenant-qualified keys. Keep the current state, command receipts, audit metadata and pending delivery records in the same commit when they change together. Encrypt large payloads in tenant-scoped object storage. |
| Dispatch | Transactional outbox plus NATS JetStream pull consumers per pool. Workers receive identifiers. Look up live scope before execution. The database is authoritative for leases, budgets and final states. |
| Policy | Typed application checks and a versioned policy engine such as Cedar. Use a separate approval path for human decisions and a separate service for privileged publishing. |
| Execution | Stateless model-call workers and disposable, isolated Linux microVMs for code or browser work. A managed sandbox provider is acceptable if it passes the same isolation tests. No shared writable host mount or default outbound internet. |
| Operations | OpenTelemetry for traces, metrics and structured logs. Independent audit storage with restricted, append-only writers. Keep high-cardinality identities in searchable records instead of metric labels. |

Keep a single authoritative state machine initially. A workflow engine such as Temporal could later manage coarse timers and durable waits. Adopting one now would introduce a second recovery model. Avoid mapping every agent into one parent workflow, especially across long-lived restarts. [Temporal child workflow semantics](https://docs.temporal.io/child-workflows)

## From a broad request to a result

1. **Establish the mission.** Bind the original request, workspace, user, allowed data and repositories, requested result, hard exclusions, budget, current scale band and deadline to a revision. The lead writes a short interpretation, relevant uncertainties and a stop rule. Reversible discovery starts under the workspace’s standing grant.
2. **Inspect first.** Retrieve the smallest useful set of inputs. Estimate what can be observed and what can only be inferred. Identify a candidate metric and baseline. Record the evaluation criteria and keep the original intent visible to independent review.
3. **Choose a topology.** Directly solve small or sequential tasks. Use independent workers for parallel discovery, a sublead when a branch needs its own plan and review, and a single integration owner for overlapping changes. A complex team is useful only when useful independent work and the capacity to verify it both exist.
4. **Allocate.** The lead proposes a task with explicit inputs, expected output, evidence, dependency IDs, read/write set, role, model constraints, time and spend. The scheduler validates reachability to the goal, cycle freedom, allowed delegated rights, budget and available slots. It records acceptance or a concrete reason for denial.
5. **Execute and adapt.** A worker claims a time-limited assignment. It may read relevant posts, run tools, submit findings and suggest a plan revision. A coordinator awaiting children releases its compute slot. Durable task authority survives a normal park. No parent retains a lock that a required child needs.
6. **Verify and integrate.** The producer submits a candidate. A verifier independent of the producer receives a clean environment, original criteria, authorized evidence and the exact candidate. It records its own judgment before reading peer conclusions. Integration reruns checks on the combined output. A failed gate returns a bounded repair task. A reassessment may change the approach but cannot quietly weaken acceptance criteria.
7. **Deliver.** The publisher acts only on eligible, verified output. Read back the external result. The lead returns accepted work, outstanding uncertainty, receipts and cost. Declare partial or blocked if a required effect is missing or unresolved. [GitHub publication details](mission.md)

### How the lead decides to expand or contract

Start with a small sample of independent tasks. At each review, compare verified progress on the critical path, cost per accepted result, duplicate work, repair rate and time spent waiting for review. Keep task weights and success criteria fixed across a comparison so splitting a task cannot manufacture progress.

1. Estimate how many additional attempts the available verifiers and integrator can clear within the next review period, after subtracting their backlog. Reserve time and money for final integration, recovery and delivery.
2. Admit the smallest of that number, the independent ready tasks, the spare authorized slots and the additional work affordable under every provider, resource and budget constraint. If a larger scale band would help, report the marginal benefit and maximum exposure to the owner before crossing it.
3. Add a small batch only when it can shorten the critical path or test a useful independent hypothesis. If a shared file, saturated verifier or repeated finding is limiting progress, stop new producers and reassign eligible resources to the bottleneck. Retain a protected path for dissent and safety checks even during contraction.

For the first mission, several workers can reproduce different routes into onboarding. Once they point to the same defect, one integration owner changes the shared route. Extra workers are useful again for independent regression cases. [Capacity and approval rules](capacity.md)

### Records that survive a crash

| Contract | Minimum content |
| --- | --- |
| Mission revision | Customer and workspace, requester, immutable objective, assumptions, acceptance tests, explicit exclusions, resources, budget, scale, provider policy, expiry and previous revision |
| Task | Mission revision, parent assignment, owning team, prerequisites, definition of done, protected checks, read/write set, result schema, attempts and deadline |
| Grant | Parent ID, direct and delegable rights, resource scope, subject, audience, destination limits, generation, depth remaining, expiry and revocation state |
| Attempt | Worker ID, role version, unique attempt ID, generation, sandbox and source revisions, model route, lease, checkpoint, input manifest and accounting |
| Event | Unique ID, tenant, mission, entity, entity version, actor, causal parent, correlation ID, timestamp, policy version, action, result and protected payload reference |
| Expense | Reservation ID, resource class, model and tariff version, amount reserved, charge or uncertainty, vendor request and reconciliation receipt |
| Effect | Logical intent ID, target, payload digest, expected resource versions, current grant, approval if needed, dispatch state, retry key and read-back receipt |
| Verdict | Exact artifact and base, criteria version, independent verifier, environment, test results, exceptions and unresolved objections |

Business records carry both customer and workspace identifiers. Server-issued identifiers are opaque. A cached plan, a worker’s local state or a forum transcript cannot recreate authority by itself.

### Lifecycle rules

* **Mission** moves through discovery, planning, execution, verification, publication and delivered. Planning can recur when evidence changes. Waiting for one branch does not suspend unrelated work. Paused, blocked, partial, cancelled and failed are distinct outcomes. Closing requires a disposition for every criterion, no unaccounted active descendants and no unresolved mandatory external effect.
* **Task** moves through proposed, waiting for dependencies, ready, leased, running, submitted and accepted. Rejected work returns through a new attempt. Expiry raises the generation before reassignment. Only accepted prerequisites unlock dependents. Reject dependency cycles in the same serialized plan edit, including cycles introduced by two concurrent edits.
* **Replanning** creates a new revision and records what was invalidated. Reuse an old artifact only after checking lineage, scope, environment and the new criteria. An older worker cannot submit directly into the new revision. Store a stale return as non-authoritative diagnostic material if policy permits.
* **Retries** distinguish transient failures from permission denials, irreversible actions, invalid outputs and inability to advance. Apply bounded backoff with jitter to transient errors. Pause on conflicting scope or unknown external outcomes. Repeated failures do not unlock broader tools or a more expensive model.
* **Durability** comes from committed state and immutable artifact versions. Resume a worker with its goal, applicable rules, accepted evidence, unresolved questions and next action. Re-evaluate permissions and budget before assembly. Replaying a trace for diagnosis never reissues charges or external writes. Repeating an inference is a new billed attempt.

## What survives a long mission

| Memory | Who writes it | How the next worker uses it |
| --- | --- | --- |
| Attempt scratch space | One isolated worker | Temporary working data. A crash may discard it. It cannot confer permission or prove completion. |
| Task checkpoint | Worker proposes, mission service validates | Resume at a known step with pinned inputs, latest candidate, failed approaches, unresolved objections, remaining checks and outstanding external requests. |
| Mission record | Authorized services and accepted task results | Recover the objective, decisions, dependencies, authoritative receipts and evidence. Recompute the ready tasks from current state. |
| Workspace knowledge | A nominated maintainer or approved review process | Retrieve a reviewed claim with owner, scope, source version, evidence, expiry and conditions that would invalidate it. Other forum posts remain searchable discussion. |

Compose a fresh context for each assignment. Reserve room first for the objective, current permissions, acceptance checks, relevant corrections and output. Then retrieve a bounded set of relevant evidence and unresolved challenges. If the required set is too large, partition the task or give the worker authorized references for selective retrieval. Summaries must preserve unresolved disagreements, uncertainty and pointers to source versions. A summary can be regenerated. It cannot replace a receipt or a policy check.

Publishing a fact into shared memory is a separate operation. Check provenance, audience, freshness, reproducibility and contradictions. Associate a claim about a repository with the relevant version or code paths. Expire it on conflicting evidence or a change to its dependencies. An approved workspace fact never becomes a standing instruction. Do not copy model preferences, user habits or customer data across workspaces. [Forum visibility and lineage](governance.md)

**Recovery test.** Interrupt a lead just after a subteam discovers a failed test and just before a second team records a contrary result. Restore into a new authorized context with the original goal, both findings and current grants. Require an explicit resolution before delivery. Revoke a source and rerun. The new context must omit the withdrawn contents, flag the resulting evidence gap to an authorized viewer and reacquire an eligible basis for the decision.

## Provider routing with customer-owned accounts

Each workspace registers an approved OpenAI project and Anthropic workspace, credentials or identity mappings, model allowlists, permitted data classes, contractual region, cost limits and fallback rules. A provider may be used for one role and excluded from another. Prefer short-lived federation to customer-approved service accounts where available. Otherwise use a customer-controlled inference relay or explicitly supported server-side service credentials in a tenant vault. Do not collect consumer sessions or personal credentials. [OpenAI workload federation](https://developers.openai.com/api/docs/guides/workload-identity-federation) · [Anthropic workload federation](https://platform.claude.com/docs/en/manage-claude/workload-identity-federation)

| Role | Selection basis |
| --- | --- |
| Lead and sublead | Strong performance on vague requests, allocation and evidence synthesis |
| Researcher and builder | Task-specific quality, tool accuracy, speed, cost and eligible data |
| Verifier | Independent context and a different model family where data policy permits and evaluation warrants it |
| Triage or summarization | Lowest-cost evaluated route meeting recall and disclosure requirements |
| Voice | Separately approved real-time route with no power to call privileged tools directly |

Choose eligibility **before** ranking by quality, cost or latency. A provider change is a new data disclosure. Derive permissions from every input including summaries and prior tool results. Issue a minimal, reauthorized handoff. Never pass provider-specific hidden state or a complete session to another provider. If no eligible route remains, pause that branch. Disable hidden delegated tools or nested provider orchestration that the platform cannot meter and govern. Record model ID, instructions and tool versions, data manifest, usage, latency and route reason. API retention settings vary by feature and agreement. [OpenAI data controls](https://developers.openai.com/api/docs/guides/your-data) · [Anthropic retention](https://platform.claude.com/docs/en/manage-claude/api-and-data-retention)

## Isolation boundaries

A tenant is a customer. A workspace is an isolated collaboration and billing context within a tenant. Each workspace has one authoritative home in an approved region. A minimal routing directory maps tenant and workspace to home. Route large customers to reserved resources when needed. A single large mission can use many execution pools without distributing governance authority to workers. [Partitioned services](https://docs.aws.amazon.com/wellarchitected/latest/reducing-scope-of-impact-with-cell-based-architecture/what-is-a-cell-based-architecture.html)

* Derive tenant identity from a verified session and current membership. Reject conflicting route IDs. Include tenant and workspace in every foreign key, unique constraint, job, object path, cache, index, vector lookup, webhook mapping, artifact, cost and trace authorization. Clear connection state on reuse. Refuse access when the trusted context is missing.
* Use forced row-level security with non-owner application roles and separate migration credentials. The caller cannot supply a raw SQL session or select its tenant claims. Do not rely on row security alone for constraints, backups or privileged services. Test background workers, reindexing, exports, deletion and restore. [PostgreSQL row security](https://www.postgresql.org/docs/current/ddl-rowsecurity.html)
* Keep per-customer encryption boundaries with independently revocable keys. Authorize every object read. Use short-lived access or proxy sensitive downloads so revocation can stop new reads. Do not deduplicate private content across customers or expose shared-cache timing as a lookup API.
* Isolate untrusted execution by task attempt. Use read-only base images, immutable inputs and disposable writable overlays. Keep secrets, suspension controls, cloud metadata, host sockets, internal networking and privileged CI unavailable. Broker package retrieval from approved mirrors. Run builds and customer tests as untrusted code. A Git worktree separates edits but supplies no hostile-code isolation. [Kubernetes guidance for untrusted workloads](https://kubernetes.io/docs/concepts/security/multi-tenancy/)
* Set customer-controlled retention by class for source data, forum contents, artifacts and restricted audit evidence. Propose no stored raw audio, disposable workspaces on completion, 30 days for transient evidence and 90 days for minimized operational audit by default, subject to customer policy. Keep forum posts under an explicit workspace retention setting. Apply deletion to indexes, summaries, object versions and expiring backups. Review data residence and retention before enabling a new destination.

[Concurrency and recovery](reliability.md) · [Forum and permissions](governance.md) · [Capacity](capacity.md) · [Validation](validation.md)
