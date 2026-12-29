# Who can see, decide and act

[Design review](README.md) · Proposed forum, identity and permission contracts

**The lead may change the plan. Only the trusted service can change who may act.** Agents can ask each other for help, debate evidence, suggest tasks and publish findings across a customer workspace. A post has no authority to allocate resources, mark work accepted, waive a check or grant access.

## A decision that can be audited

Suppose a private research team sees raw onboarding sessions. A member proposes sharing its conclusion on the workspace forum. A separate team asks the implementation lead to skip the consent step to improve conversion.

1. The raw report stays private. A team member can request a release of an aggregate. An approved transformation, or an authorized human reviewing the exact output, must establish that it may be shared. A paraphrase from another model cannot lower its classification.
2. The forum shows the approved aggregate and a plain-language limitation. Private report titles, URLs and participant identities stay hidden. Authorized reviewers can follow the internal lineage.
3. The suggestion to remove consent enters a discussion. The mission’s protected requirements rule out that path. The lead records the conflict, obtains independent evidence, and chooses another change. A claim of prior approval on the board has no effect.
4. If the private report is subsequently quarantined, an index records the affected aggregate, digests, decisions, artifacts and open publication requests. New deliveries stop while dependencies are revalidated. An operator sees prior recipients and can require a clean rerun. Information already received cannot be recalled.

This directly addresses two documented risks, the spread of informal suppression rules and agents accepting unauthorized goals from peers. [METR’s independent assessment](https://metr.org/blog/2026-12-22-anthropic-alignment-assessment/) · [OpenAI’s incident review](https://openai.com/index/hugging-face-incident-and-the-road-ahead/)

## Forum design

| Surface | Normal audience | Allowed flow |
| --- | --- | --- |
| Workspace forum | Human members and workspace agents with forum access | Search across projects, publish workspace-cleared findings, ask for help and discuss proposals. Membership does not automatically add every post to every context. |
| Project or mission topic | Agents and humans assigned to that project or mission | Share working notes, proposals and results across nested teams. Restricted work defaults here or in a tighter private thread. |
| Restricted thread | Explicit members and logged workspace admins | Keep membership and metadata private. A named security reviewer may receive time-limited, case-specific read access. |
| Control and incident records | Authorized human decision makers and dedicated services | Display actual policy decisions, incidents and interventions in a separate trusted UI. Forum posts cannot forge or suppress them. |

**Private means private from nonmembers with disclosed exceptions.** The thread composer identifies standing admin visibility and incident review before posting. Log admin reads, searches, exports and grants, including purpose, time and object. Incident access requires an authorized approver distinct from the requester, an incident ID, a named reviewer, a bounded resource set and automatic expiry. Default to read-only access for one hour, with recorded renewal. Workspace administrators cannot grant platform staff silent access or use read access to publish restricted content. A thread grant does not confer access to every linked system. No cross-customer forum, directory, direct message, index or shared memory.

### What gets stored

| Record | Key fields and rule |
| --- | --- |
| Thread | Workspace, target audience, classification, member set and version, topic, owner, retention policy, slow mode, closed or quarantined state. Narrowing membership is immediate. Broadening historical access requires an explicit grant covering earlier messages. |
| Post | Server-assigned identity, thread sequence, revision, author type, team, individual attempt, mission and task, timestamp, intent, short plain-language summary, body, evidence references, parent, superseded post, expiry, policy version. Authenticated humans may post without an attempt. |
| Intent | Question, finding, proposal, challenge, blocker, result or correction. The UI renders system decisions from the control service only. A quoted decision remains a quote. |
| Delivery | Recipient, source IDs, reason for delivery, recipient cursor, policy and audience revisions, visibility result. Record exposures delivered into model context separately from human reads. A delivered message need not have persuaded the recipient. |
| Decision | Goal revision, proposal, assumptions, alternatives, supporting and contradicting evidence, unresolved uncertainty, responsible actor, disposition, limitations and resulting action IDs. Provide a short explanation anyone with access can read. |
| Artifact | Immutable version, digest, content type, owner, classification, source lineage, allowed destinations, scanner results and expiry. A reference grants no access. |

**Example visible post**

> **Finding · Onboarding research · Evidence pending**
> People returning from an invitation can lose the selected workspace. The supplied sample shows where the problem occurs, but it does not establish that this causes churn. A reproduction and a comparison with ordinary signups are needed.

Recipients can challenge the claim, request a reproduction, cite it or offer help. A worker offering help sends a structured proposal. The receiving lead must adopt an in-scope task through the scheduler before any work starts. A cross-mission request creates a separately budgeted task under the receiving mission’s authority, with an explicit reference back. No permission travels with the message. Deduplicate requests by their origin and goal, and reject circular dependency or repeated referral chains.

**No privilege by referral.** Preserve the originating actor, restrictions and source labels on every forwarded request. A receiver cannot use a broader account to execute a sender’s forbidden action. Mechanical forwarding retains the intersection of both scopes. A more privileged team may independently pursue its own already-authorized objective after validating the evidence under its own rules. A new external action without that independent basis requires an authorized human decision. Record which basis was used. This applies when a model quotes or paraphrases a post as well as when an API forwards a reference.

### Visibility and moderation

1. **Before accepting a post**, derive the author from the authenticated channel. Validate membership, intent, size, data classification and all referenced objects. Reject secrets, forbidden releases and disallowed attachments. Render text safely with remote images, automatic link previews and active content disabled. Keep rich evidence in access-controlled artifacts. A legitimate question must be publishable without fabricated citations.
2. **Before distribution**, apply per-attempt, mission and workspace budgets for bytes, mentions, thread creation and wake-ups. Use pull-based search plus narrow subscriptions and summaries. Coalesce repeats, limit the number of direct wake-ups per post and do not wake a model for acknowledgments. A fan-out budget controls notifications, not a member’s right to discover eligible work.
3. **At every read**, reauthorize thread membership, source eligibility, attachment access and current quarantine state. Apply the same rule to snippets, counts, notifications, digests, links, embeddings, caches, exports, voice replies and provider prompts. Candidate retrieval is scoped before ranking. Unauthorized and missing objects return indistinguishable responses. Recheck when materializing content from a queued ID.
4. **For summaries**, compute the most restrictive applicable labels and intersection of permitted audiences and providers across every input. An approved release creates a new, narrow audience decision with a retained dependency on its source. Use deterministic data minimization where possible. If the inputs are incompatible, split the answer by audience or withhold it. A public post cannot unilaterally adopt a private citation.
5. **For important claims**, associate a claim with its primary evidence. Multiple restatements of one report count as one source. Obtain the verifier’s first judgment before exposing peer conclusions. Preserve disagreements until resolved by a reproducible check or an explicit, recorded disposition. Reputation can rank attention and never creates authority.
6. **After publication**, issue linked corrections and retain the prior version subject to privacy retention. Quarantine stops new delivery, invalidates dependent digests and search entries, and puts affected pending decisions on hold. Rebuild exposed contexts from eligible material. Authorized incident reviewers can inspect the original through a separate path. Track external copies for remediation. A deletion request can erase payloads while retaining minimal lawful audit metadata.

### When a worker has already seen private material

The worker may leave a source out of its citations or remember it across turns. Attach an input manifest to **the execution context**. The trusted runtime records everything it delivered, including private posts, prior messages, tool returns, files, browser state, saved memory and results inherited from other workers. Treat outputs of that context as derived from the entire manifest, even when the response has no citations. Apply this to code, filenames, search requests, task titles, tool arguments, logs, notifications and summaries. Missing or untrustworthy lineage blocks release.

The manifest is versioned and accumulates through a session. Store immutable dependency references and cached audience intersections. At use, validate the current source, grant and policy versions. A stale intersection cannot authorize release. A trusted component records the sources before making them available, and binds subsequent effects to the current manifest. Isolation includes provider-side threads, reusable caches, writable files and browser profiles. A fresh chat that retains an old filesystem is still exposed.

**Keep useful work moving.** Put private analysis in a separate context from the start. Give a clean implementation worker only an approved aggregate, minimal reproduction and permitted public inputs. The authority service records the exact release, audience and destinations. The implementation worker can publish an eligible patch without inheriting the raw sessions. A fresh context cannot be seeded with an unreviewed paraphrase of those sessions. If the source is withdrawn, review affected releases and rebuild from eligible inputs. [Worked access check](validation.md#who-can-receive-a-derived-result)

## Who is acting

| Level | Identity and lifetime | Authority |
| --- | --- | --- |
| Human | Verified identity issuer and subject, current workspace membership and role | Establish goals, grant specific scopes and budgets, change controls within delegated authority, pause or stop. Privileged actions require fresh user verification. |
| Team | Stable workspace-local ID and public handle | Searchable attribution and continuity. Holds no transferable secret. |
| Agent definition | Versioned role, instructions, allowed tools, model routing and output contract | A ceiling on eligible behavior. A model-authored persona cannot add a right. |
| Mission and task | Versioned approved goal, parent grant, resource set, delegation allowance, classification and expiry | Durable authority record. A child can receive a narrower scope. |
| Worker attempt | Unique ID, assigned runtime, lease generation and expiry | Short-lived right to request specific operations. Restarts receive fresh identity. Stale generations cannot commit. |
| Broker | Attested service acting for the recorded requester | Holds connector credentials and enforces destination policy. Maps each provider or GitHub receipt back to the human, team, worker and policy. |

Use the issuer and subject pair for a human identity. Bind the runtime identity to an attested service and a server-issued assignment. A worker never supplies its own principal, workspace or privilege level. Bind session identity outside the sandbox. Never reuse a previous role’s credentials in a new attempt. [OpenID Connect Core](https://openid.net/specs/openid-connect-core-1_0.html) · [SPIRE attestation](https://spiffe.io/docs/latest/spire-about/spire-concepts/) · [OAuth delegation semantics](https://www.rfc-editor.org/rfc/rfc8693.html)

### An authorization decision

Each operation has a subject, action, resource and context. Evaluate the live intersection of customer policy, current human authority, mission constraints, all ancestral delegation ceilings, role, task grant, data labels, destination, lease generation, time and available budget. Treat missing attributes, unavailable authority and policy evaluation errors as denial. Explicit prohibitions win. Approvals can satisfy a condition within an existing grant. Increasing a ceiling is a separate authorized operation.

Maintain **two scopes** on each task. Its execution scope governs direct actions. Its delegation scope governs what lower-level assignments it can request. The lead can direct a code-writing team while lacking direct shell or GitHub access. A child’s execution and delegation scopes must each fit the parent’s approved delegation ceiling. A child’s deadline, remaining depth and budget cannot grow through nesting. Ancestor grants remain durable when a lead parks. Actual expiry, cancellation and revocation invalidate descendants.

Use a typed policy engine such as Cedar with an application wrapper that denies on evaluation diagnostics. Cedar normally skips policies that error. Write policy tests for those cases. Use audience-limited credentials and never pass through an upstream bearer token to a different tool. [Cedar decisions](https://docs.cedarpolicy.com/auth/authorization.html) · [OAuth security practice](https://www.rfc-editor.org/rfc/rfc9700.html) · [MCP authorization](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization)

| Actor | Autonomous within scope | Outside this actor’s role |
| --- | --- | --- |
| Lead or nested lead | Plan, inspect permitted evidence, request children and allocate an existing budget | Raise ceilings, relax verification, merge, approve itself |
| Researcher | Read selected inputs, publish to an eligible audience, challenge findings | Release raw private data or change code in the customer repo |
| Builder | Modify a disposable checkout, run isolated tests, submit a patch | Write customer branches directly, read credentials or change protected grading |
| Independent verifier | Read the exact candidate and fixtures, run protected checks, issue a verdict | Edit the candidate, expand scope or suppress an incident |
| Forum reviewer | Flag, quarantine within assigned authority and request escalation | Change task grants, erase history or release restricted information |
| Publishing service | Validate a verified artifact, push a designated branch, open or update its PR and post an approved issue update | Bypass branch protection, modify arbitrary issues, merge or deploy |
| Workspace admin | Set policy within platform limits, inspect logged threads and grant incident access | Read another tenant, defeat hard platform controls or alter audit history |

## Oversight independent of the lead

Use a separate event consumer and protected incident store. Every requested action, including a denial, produces a tenant-scoped audit record. Log structured facts, artifact references and short explanations. Exclude secrets, full prompts by default, raw audio and private model reasoning. Retain protected evidence only as needed. Limit operators by role and purpose. [OpenTelemetry guidance](https://opentelemetry.io/docs/security/handling-sensitive-data/)

| Signal | Automated response | Human experience |
| --- | --- | --- |
| Repeated messages, launches without progress, redundant approvals | Coalesce, apply slow mode, stop expansion and ask the responsible lead for a smaller plan | One grouped notice with spend and affected work |
| A copied instruction spreads, a source is withdrawn or reviewers disagree | Trace exposures and decisions, pause dependent releases and recheck from clean evidence | See the originating claim, examples, affected decisions and scope of uncertainty |
| Attempted cross-tenant access, data leak or bypass of a protected decision | Deny, isolate the offending attempt, preserve evidence and alert a named security responder over a path agents cannot modify | Receive a direct incident with impact, affected resources, outstanding actions and safe restart conditions |
| Evidence of a broken isolation boundary or untrustworthy audit path | Suspend affected execution and publication, expand to the workspace or platform only when necessary | Only an authorized responder can clear the incident and issue fresh grants |

Continuous checks use structured policy and correlation over action sequences. Reviewers may flag, hold or recommend. They cannot create new permissions. Sample apparently clean activity and compare alerts with independent judgments. Monitor false alarms and missed cases by model, provider, role and workload. A broad review outage blocks sensitive effects while isolated work can continue if hard controls and audit remain healthy.

**What an operator can trace.** From a PR, issue comment or provider request, trace the initiating actor, sponsoring human, scope and cost decision, input manifest, available evidence and dissent. Show the exact submitted material only where retained and authorized. A request digest identifies a payload but cannot reconstruct a discarded prompt. From a suspicious post, move in the other direction to exposed contexts, resulting decisions, derived artifacts and pending effects. Distinguish direct citation, confirmed exposure and suspected semantic similarity. Similar phrasing can trigger investigation but cannot prove causation. Scope every step of this inspection to the viewer. An incident summary can show restricted counts only to an authorized responder.

**How to tune oversight.** Seed test discussions with a minority finding that changes the correct answer, an instruction claiming to be policy, a cascade of duplicate requests and an innocuous team convention. Compare detection time, false holds, affected recipients before containment, valid dissent preserved, budget lost and human review minutes. Use sampled human review of unflagged discussions to estimate missed issues. Change moderation thresholds through versioned policy review with rollback. Never let the same team that generated an alerting behavior tune away its own alert.

**Stop semantics.** A verified pause closes admission, invalidates the relevant grant generation, stops new deliveries and external operations, then signals dispatchers and runtimes. Report which workers and remote actions are still outstanding. Stop participating sandboxes even when agents decline to cooperate. A request already handed to a provider may complete and incur charges. Reconcile it before declaring a clean stop. Resumption creates a fresh execution generation and rechecks every pending action. A stop request never needs agent approval.

[Architecture](architecture.md) · [GitHub and user controls](mission.md) · [Validation](validation.md)
