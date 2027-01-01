# Give publication its own credentials

Use this option when a customer enables GitHub publication and the processes that read product inputs or call models should have no access to the GitHub App key. One customer workspace uses three dedicated PostgreSQL logins. Replicas of a role may use the same login. Each replica still has its own process identity.

| Process | Allowed local inputs | Work it can take |
| --- | --- | --- |
| API | Dedicated database URL and OIDC client secret | Authenticate people, collect scoped approvals, serve the console, inspect the run and request controls |
| Task worker | Dedicated database URL, the workspace's model keys, pinned task modules and ordinary verifier contract | Plan, delegate, analyze, edit, verify and return assignments |
| Publisher | Dedicated database URL and GitHub App private key. Optional extra owner checker files | Check the selected change against any extra owner examples, then handle the approved branch, PR, checks and issue |

All three also need the reviewed policy and any database trust roots. Each process can see configuration metadata such as route names, public file paths and digests. Only its role's secrets should be resolvable. Put an individual key in exactly one secret delivery path. Disable host secrets, unused metadata endpoints, shared provisioner credentials and ambient access to other roles. The checks for mapped environment names cannot detect an unrelated copy of the same secret.

## Set up the three logins

1. Start with [the example workspace](../examples/staging/publication/workspace.json) and [matching plan](../examples/staging/publication/plan.json). They have fictitious accounts, addresses, identifiers and hashes. Pin the real source, allowed paths, exact repo, issue, App, installation, protected checks, provider accounts and limits through [connected setup](connected.md). The [owner gate](connected-portfolio.md#require-extra-owner-checks-before-github-contact) is optional.
2. Set `processLogins.api`, `processLogins.tasks` and `processLogins.publisher` to distinct new dedicated login names. Validate offline with `ensemble validate`. Configure one connected workspace with `ensemble init` or the reviewed [sync procedure](connected.md#change-an-existing-deployment). Use separate offline credentials for migration, initialization and granting access. The long-lived processes refuse `ENSEMBLE_ADMIN_URL`.
3. Create and register each physical role following [database identity](database-identity.md). The operator uses the exact deployed configuration and an attributable case reference. A role name, flag, board message or proposed tool action cannot grant access.
4. Check the three receipts and provision the corresponding runtime secrets. The process opens the connection under the assigned login and compares the active grant against the workspace policy digest. No role-switching pooler or shared runtime login can stand in for these identities.

```sh
# Offline administrator with ENSEMBLE_ADMIN_URL and ENSEMBLE_CONFIG
ensemble db-access allow ensemble_pool_acme_api CHANGE-246
ensemble db-access allow ensemble_pool_acme_workers CHANGE-246
ensemble db-access allow ensemble_pool_acme_publisher CHANGE-246
ensemble db-access show ensemble_pool_acme_publisher
```

Run each command below **in its own environment**, with `ENSEMBLE_DATABASE_URL` matching `ENSEMBLE_POOL_LOGIN`. The sample uses six task slots and two publication slots per replica. On a staged pod the renderer supplies these settings. Run the separate offline validation command from the corresponding secret environment before rollout.

```sh
# API
ENSEMBLE_POOL_LOGIN=ensemble_pool_acme_api ENSEMBLE_API_ONLY=true ensemble serve
```

```sh
# Tasks
ensemble validate --worker
ENSEMBLE_POOL_LOGIN=ensemble_pool_acme_workers ENSEMBLE_WORKERS=6 ensemble worker
```

```sh
# Publication
ensemble validate --publisher
ENSEMBLE_POOL_LOGIN=ensemble_pool_acme_publisher ENSEMBLE_WORKERS=2 ensemble worker
```

Both back-end processes use the same binary. A task poll cannot take a publication lease. A publication poll cannot claim tasks or complete their charges. A blocked or missing publisher leaves publication work in the existing queue. Keep at least one of each role healthy and monitor the original mission deadlines. The workspace check-in panel separates recent task and publisher slots and warns about missing reports. Check-ins are recent process samples. Use the actual execution intervals for concurrency measurements.

With an optional [JetStream bridge](worker-pools.md), the default consumer groups for split workers are `tasks` and `publisher`. Use different groups for those roles if overriding `ENSEMBLE_WORKER_GROUP`. An outbox message can wake the process. It carries no authority and database polling remains available. The example Kubernetes plan uses polling.

## What PostgreSQL enforces

Registration stores an immutable process role alongside the approved database login. The runtime cannot change that column. The serving code verifies [session_user](https://www.postgresql.org/docs/17/functions-info.html) and the grant on connection. Existing tenant, workspace, deployment version and retirement checks still apply. The [migration](../internal/core/migrations/058_process_roles.sql) adds [restrictive policies](https://www.postgresql.org/docs/17/sql-createpolicy.html) and a receipt trigger.

* Only the API among the split roles can read or change browser sessions, one-time login challenges and terminal grants.
* Tasks may enqueue work. Neither tasks nor the API can create a checking, dispatching or confirmed effect. Recording a new extra-check receipt requires the publication role. Pausing an uncertain dispatch can still move it to reconciliation.
* Each task or publication process must report its actual registered role. API processes cannot report worker slots. Process check-ins and launch approvals remain separate.

## Restricted discussions in a split deployment

Apply [migration 059](../internal/core/migrations/059_private_forum.sql) with the other services offline. The API remains responsible for authenticating each person, enforcing thread membership and checking a reviewer's temporary grant. The application cannot pass those privileges to a worker by setting a request field. Database policy uses the registered physical login and [PostgreSQL restrictive policies](https://www.postgresql.org/docs/17/sql-createpolicy.html). A human member cannot use the API to read the entire database.

| In the registered workspace | Task login | Publication login |
| --- | --- | --- |
| Read a restricted thread, its posts and objections, a private release review or a reviewer grant | Denied | Denied |
| Read a public post, including an independently approved summary | Allowed | Allowed |
| Read private audit events, human command receipts or incident records | Denied | Denied |
| Report a public post for a fixed warning category | Allowed | Denied |
| Check whether a mission is under an open hold | Allowed | Allowed |
| Remove a hold or change the affected list | Denied | Denied |

**A private source can still stop publication.** A workspace member may have used an approved public summary in a mission. If a moderator later withdraws its source, the service traces the affected work. Each open case affecting a mission has one record in `ensemble.incident_blocks` with its workspace, case ID and affected mission IDs. It carries no report body, source ID, reporter or decision note. A database [trigger](https://www.postgresql.org/docs/17/sql-createtrigger.html) copies the affected list in the case transaction. It runs with the caller's permissions. A write requires a readable, matching case. Resolution clears that list, preserves the case history and leaves the original material withdrawn. Older open holds enter the same index during migration. Reports without a hold create no entries.

**Reporting stays independent.** Workers can warn a person about content they received. The existing unique index on an open source and category handles concurrent reports. The reporting worker needs no access to the inbox. Only the API can inspect or resolve cases, subject to the member's privileges. Retiring a workspace covers both the original reports and the mission lists.

**What the test checks.** `make isolation` exercises [three dedicated logins](../internal/core/private_pool_test.go). It publishes a reviewed summary, claims an assignment that consumes it, assigns an excerpt for [independent review](forum-review.md), raises the same alert twice, then withdraws the private source and resolves the case. Each role checks its actual readable columns while the stop is open, after attempted changes and after resolution. In a local PostgreSQL 17 run on 31 December 2026 the API process could see all ten private markers, then all eleven including the resolution. Across 47 readable relations each of the other processes saw zero markers. The same drill [upgrades an older database](../internal/core/attention_upgrade_test.go) with overlapping case IDs in two workspaces and confirms that resolving one leaves the other active.

The [same drill](../internal/core/topic_scale_test.go) reads the forum through the registered task login. It mixes 70,000 workspace posts with 35,000 restricted posts. Both generic and custom plans returned the same seven recent, nine followed and one team-only post for those selections. A direct count under the task login returned zero restricted posts. The fixture's API login counted all 35,000.

| Selection | First read | Repeat with source authorization |
| --- | ---: | ---: |
| Recent | 109 | 153 |
| Followed discussions | 137 | 246 |
| Team only | 41 | 74 |

The counts are table rows fetched from posts, threads and objections in one PostgreSQL 17 run. They include permission checks, exclude index page visits, and depend on the plan and data. The test keeps the same ceiling of 256 fetched rows as the combined-login exercise. The followed selection leaves little margin.

These checks reduce direct access to private records. The API, operators and deployed code remain trusted. Workers still have access to mission inputs, approved source files and workspace posts, including people-only posts. The application separately decides what may enter each model request. The test does not rule out inference from timing, visible record counts or [referential integrity checks](https://www.postgresql.org/docs/17/ddl-rowsecurity.html). Never hand a model or evaluated program a database session, raw application environment or cloud credential. Choose independent infrastructure for customers requiring stronger isolation.

Without `processLogins`, the existing combined worker, API and loopback modes remain compatible. The empty process role in the database means a legacy or combined login. The optional deployment is deliberately incompatible with a multi-workspace configuration file. Use independent deployments for customers and workspaces.

## Kubernetes

Render the [ten resources](staging.md) for review. The extra three are a ServiceAccount, NetworkPolicy and Deployment for the publisher. There is one inbound API Service. Never apply the fictitious example directly.

```sh
ENSEMBLE_CONFIG=examples/staging/publication/workspace.json \
  ensemble stage examples/staging/publication/plan.json > publication-list.json
```

* Use different Secret names for the configuration, API, tasks and publisher. The generator enumerates individual keys and disables service account tokens. Follow [Kubernetes Secret access guidance](https://kubernetes.io/docs/concepts/configuration/secret/#information-security-for-secrets).
* `providers` names model destinations. `publication` names GitHub destinations. `identity` names OIDC destinations. The three sets of HTTPS ranges must be disjoint. Use separately controlled gateways where addresses overlap or change. Enforce the expected host and certificate at the outbound boundary. Review [NetworkPolicy behavior](https://kubernetes.io/docs/concepts/services-networking/network-policies/) in the actual cluster, including its network plugin, address translation and other additive allow rules. The rendered CIDRs cannot authenticate a service.
* The task `checkersClaim` holds only its ordinary modules and contract. With extra checks, `ownerChecksClaim` is a distinct read-only publisher volume containing the pinned verifier module, a copy of the same pinned ordinary contract and the extra example file. Never put extra examples on the task volume. Each mount selects a reviewed file by [subPath](https://kubernetes.io/docs/concepts/storage/volumes/#using-subpath). Without extra checks the publisher needs no checker volume. Provision immutable files before startup and roll the deployment when they change.
* The plan accounts for all replicas. In the example the API uses 16 database connections, task replicas 16 and publisher replicas eight. The 12 task slots and four publication slots fit the 16-slot workspace limit. With `dedicatedNodes` each role needs a different reservation and matching taint.

## Rotate or retire

Grant removal stops new work. It cannot retract a request already delivered to GitHub. Keep the existing uncertain-write handling and inspect the remote state before retrying. The operator can revoke a single publisher login with `ensemble db-access revoke LOGIN CASE` without revoking task or API access. If only a password changes, keep the same approved physical role and refresh its credentials. For a configuration change, including a change to the login names, reserve fresh names for **all** three roles. Sync retires the previous grants and pauses unfinished work. Recheck the new grants before resuming. Switching between combined and separated publication changes the mission's authority binding. Renaming the three logins while retaining separation does not by itself change the approved destination.

## Evidence and limits

| Command | What it exercises |
| --- | --- |
| `make isolation` | Database grants, retired identities and structural checks for missing process policies |
| `make hosted-split` | Two API stores, three dedicated PostgreSQL logins, protected change and owner checks, simulated providers and GitHub. Includes rejected and changed owner files, role denials and a successful handoff |
| `make hosted-split-model` | Same three scenarios with the local device model behind the two provider envelopes |
| `make stage-smoke` | OIDC, loopback HTTPS and SCRAM over TLS to a temporary PostgreSQL cluster. Starts a separate task process, deliberately delays the publisher, then retires it before a second local mission. The checker path is relocated and repinned in the temporary test directory |
| `make stage-check` | Strict Kubernetes schemas and malformed-object controls for both examples |
| `make stage-publisher` | Linux control plane admission and scheduler placement of all three roles on synthetic nodes, including denial controls |
| [`make stage-cluster-publisher`](cluster.md#delay-a-separate-publisher) | Four disposable kind nodes, two distinct checker volumes, a delayed publisher and a replacement for each service pod. Synthetic accounts and local exercise only |

In the [four-node run](cluster.md#result-with-a-delayed-publisher), the worker completed eight tasks but could not dispatch any of the four effects. The new publisher confirmed the same four, and replacing all service pods preserved the receipts.

The scheduler exercise has no kubelets, customer credentials or production egress. The process test runs local fixture effects. The connected rehearsal uses simulated outbound transports. A live installation still needs a staging environment with verified volumes, network enforcement, customer model quotas and an approved GitHub destination.
