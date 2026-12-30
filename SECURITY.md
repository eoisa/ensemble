# Security policy

Isa Harness is experimental. The active development branch is `main`. There is no production release or supported older version. The [release evidence](docs/status.md) lists what has been exercised and what remains open.

## Report privately

Use [Report a vulnerability](https://github.com/eoisa/isa-harness/security/advisories/new) in this repository. Private reporting is enabled. Keep sensitive findings out of public issues, discussions, pull requests and CI logs. A hosted customer's operator should also use its own incident procedure.

Please include the commit, operating system, deployment mode, roles involved, expected and observed behavior, and whether an external effect or disclosure occurred. A small reproduction using the synthetic workspaces is useful. Remove credentials, cookies, account identifiers, source files, private messages, transcripts, customer data and database dumps. A redacted timeline is usually enough to start.

Use only systems and data you control and have permission to test. Stop if unexpected private data appears. The repository has no public testing endpoint.

## If you operate an instance

1. **Contain.** Pause the affected mission or freeze its workspace. Use the operator's external controls to restrict credentials or egress if a process or identity is suspect. A local stop cannot recall an already dispatched request.
2. **Preserve.** Record the release, workspace, mission revision and generation, relevant event IDs, attempt IDs, provider request references and remote object IDs in the protected incident record. Restrict access to evidence. Never upload the development database or the `.local` directory to an issue.
3. **Trace.** For suspected disclosure, inspect [source propagation](docs/incident-trace.md), hold the affected input and account for material that already left the workspace. A hold cannot retrieve earlier exports or provider requests.
4. **Reconcile.** Check unknown charges against the customer's model account, and confirm GitHub actions by readback before retrying anything. Keep unresolved reservations held. [Retire affected database logins](docs/database-identity.md#retire-access) and review any provider and signing credentials separately.
5. **Recover.** Test the correction against the failing case, a different customer and the affected permission level. Follow [offline recovery](docs/restore.md) if restoring a database. Review every pending action before resuming.

## Boundaries for development

The loopback demo uses synthetic identities and local database trust. Keep it on a trusted development machine. It is unsuitable for confidential source, production credentials or network exposure. The included examples and replay files use synthetic data.

For a connected trial, read the [deployment contract](docs/deployment.md), [trust limits of the database roles](docs/database-identity.md#what-enforces-the-boundary) and [repository requirements](docs/connected.md#optional-github-app). The API, operators, deployment configuration, model and publication brokers, checker supply chain and database administrators are trusted. A privileged service can see customer material within its grants. A shared service identity has a broader reach than a dedicated login. Agent prompts, posts, generated artifacts and model responses are untrusted.

Only grant access to data the selected providers may receive. A secret-pattern filter can miss confidential material. Disable publication until the destination, issue, check identities, permissions, workflow isolation and downstream actions have been reviewed. Pushing a branch can trigger automation even when the harness never merges or deploys.
