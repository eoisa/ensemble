# Bind a process to one workspace

Use a separate PostgreSQL login for a dedicated worker pool, API replica or combined service. Give that process a configuration containing only its own workspace, and inject only its own credentials. The normal application still authorizes each principal, job, attempt and action. The database can independently reject a row for another workspace even if the process selects the wrong tenant and space.

A central API that needs several workspaces can continue to use the broader `ensemble_runtime` login. Keep that identity in its own trust boundary. The loopback demo uses this broader login and local trust authentication for synthetic examples.

To bind the API, task pool and publisher to distinct physical logins, follow [separate publication](separate-publication.md). A split pool receipt includes `processRole`. Each login is assigned exactly one role as part of the reviewed configuration.

## Run an isolated test

After setup, `make isolation` uses a temporary database and randomly named test roles inside the checkout's private socket-only PostgreSQL cluster. It starts the compiled API with two synthetic customers, submits a mission for each and starts a worker that can serve only the first. The second mission must stay queued. Retiring the first worker's grant must fence that process. The second customer can complete while the first waits for a new worker identity. The test removes its database, temporary roles and configuration files on exit.

The Go cases also connect with actual PostgreSQL logins. They cover a different workspace of the same customer, another tenant, incorrect settings, direct reads and writes, an unregistered identity, a dropped and recreated login, old connections, replayed approval, configuration changes and restore. Migration and startup check that every application data table has forced row security and both policies. The drill temporarily removes individual protections, tests the check and rolls those changes back. These are development tests. They cannot establish production isolation.

## Issue a dedicated identity

1. Install the complete deployment with `ensemble init` or the reviewed `ensemble sync` procedure. Use the existing migration owner and the ordinary runtime connection for maintenance. See [connected setup](connected.md).
2. Put the **same origin and sign-in settings** and exactly one of the installed workspaces in a separate configuration file. Preserve the workspace's full approved directory and policy. Changing either affects the deployment fingerprint. Keep passwords, client secrets and provider keys outside these files.
3. Have the database administrator create a new, unprivileged PostgreSQL login in a dedicated database cluster. Use a fresh name beginning with `ensemble_pool_` followed by a lowercase letter, then lowercase letters, digits or underscores. Maximum length is 63 characters. The following example establishes membership only. Use your existing database authentication and secret management procedure to establish credentials.

```sql
CREATE ROLE ensemble_pool_product_a LOGIN INHERIT NOSUPERUSER
  NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
GRANT ensemble_runtime TO ensemble_pool_product_a WITH INHERIT TRUE, SET FALSE;
```

Do not grant extra memberships, administrative options, ownership, direct privileges or the ability to create objects in the application schema. Do not grant the parent `ensemble_runtime` administrative privileges or group memberships. Review [PostgreSQL role membership](https://www.postgresql.org/docs/17/role-membership.html) and [role options](https://www.postgresql.org/docs/17/sql-grant.html).

4. In the **offline administrative environment**, set `ENSEMBLE_ADMIN_URL` to the migration owner's connection. Set `ENSEMBLE_CONFIG` to the single-workspace file. Run the following commands with a non-sensitive change reference.

```sh
ensemble db-access allow ensemble_pool_product_a CHANGE-246
ensemble db-access show ensemble_pool_product_a
```

Check the recipient, database identity match, tenant, workspace, version, approval reference and time on the receipt. Keep the receipt with the deployment review. Repeating the same active approval has no effect. A different target or case conflicts. `show` reports the registry entry and matching database and role identities. It cannot verify current connectivity, login secrets or external network access.

5. In a separate **service environment** with no administrative connection, use the same single-workspace `ENSEMBLE_CONFIG`. Inject `ENSEMBLE_DATABASE_URL` for the new login and set `ENSEMBLE_POOL_LOGIN` to that exact login name. Use certificate-verified transport and a pooler that preserves the actual login. A shared login switched after connection cannot provide this boundary.

```sh
export ENSEMBLE_POOL_LOGIN=ensemble_pool_product_a
ensemble validate --worker
ensemble worker
```

`ensemble validate --worker` checks local configuration, model accounts and checker availability. Starting the process checks the actual login, workspace and installed policy. The name setting deliberately makes a broader database URL fail startup. Never supply the central runtime credential or a different customer's secrets to the dedicated process.

## Retire access

For planned rotation, start a separate worker with a new approved login. Verify it and drain the old worker. For a live incident, use the [workspace pause](control-drills.md) and stop egress immediately. Retire the affected login through the offline administration environment. The command needs the login name and a change reference, even if the old configuration or login no longer exists.

```sh
ensemble db-access revoke ensemble_pool_product_a INCIDENT-812
ensemble db-access show ensemble_pool_product_a
```

Disable the actual credential through the database administrator as well. Stop the old processes and end relevant database sessions on the managed database. Identify any work already dispatched and reconcile unknown writes and charges. The command changes the application database registry. It cannot revoke a provider credential, terminate remote work or recall data.

The next fresh snapshot enforces the retirement even on an already-open connection. An existing transaction can still hold an older snapshot, and external work can have passed its last authorization check. A dedicated worker checks readiness every second and exits on a definite policy or login mismatch. This check is an operational aid. Use the database and service controls for containment.

The [process ledger](processes.md) links each new worker attempt to an opaque pool ID returned by `ensemble db-access show LOGIN`. Neither the login name nor the approval case is sent to the console.

A retired login name remains in the audit history. After [whole-workspace retirement](retirement.md) the name is replaced by an operator-only fingerprint that blocks reuse. Use a new name for a new approval. Otherwise a still-connected old process could regain access. A deployment policy change or entry into restore quarantine retires the affected logins in the same transaction. An unchanged `sync`, a normal freeze and reopening admission preserve the grants. Follow the [restore guide](restore.md) with all old services isolated, even for an in-place restore. Never assume a backup contains later revocations.

## What enforces the boundary

[Migration 028](../internal/core/migrations/028_pool_login.sql) adds a restrictive policy to every workspace data table. The usual transaction scope and the authenticated database identity must both allow the physical row. The additional condition checks `session_user`, which PostgreSQL distinguishes from an effective role selected with `SET ROLE`. See [policy composition](https://www.postgresql.org/docs/17/sql-createpolicy.html), [session identity](https://www.postgresql.org/docs/17/functions-info.html) and [role changes](https://www.postgresql.org/docs/17/sql-set-role.html).

Only the offline migration owner manages the registry. A dedicated login can read selected columns of its own live entry. The entry records database and role object IDs. Recreating the role under the same name with a different object ID does not inherit approval. Treat object IDs as local checks. They do not authenticate a restored cluster or replace credential rotation. The [workspace trigger](../internal/core/migrations/028_pool_login.sql) has a fixed search path, checks its origin and can only retire grants in response to a policy change. See [PostgreSQL function security](https://www.postgresql.org/docs/17/sql-createfunction.html).

On a [split deployment](separate-publication.md#restricted-discussions-in-a-split-deployment), the role check also covers access to private discussions, incident details and the mission hold list. The login drill inspects every readable column in its synthetic workspace under each process role. An API role still needs an authenticated member and a current grant before serving protected material.

**Trust limits.** The operator, database administrator, central API, worker software and services handling credentials remain privileged. A dedicated worker has broad data rights within its assigned workspace. Keep customer code confined to the separate checker and never expose SQL credentials to an agent. The controls assume trusted schema, roles, network admission and PostgreSQL host. They do not isolate resource usage or prevent all side channels. In particular [referential integrity checks bypass row security](https://www.postgresql.org/docs/17/ddl-rowsecurity.html). Use independent databases and service trust zones for customers requiring stronger isolation.
