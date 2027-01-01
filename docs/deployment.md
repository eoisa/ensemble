# Run the Linux image

`make image` builds a local image and saves its ID in `.local/image.id`. No image is published. The build downloads dependencies. The [multi-stage Dockerfile](https://docs.docker.com/build/building/multi-stage/) builds the UI, embeds it in a static Go binary and copies only that executable and the CA bundle into the final image. The build context excludes local configurations, logs, databases, models, VCS metadata and prior output. Update the [pinned base digests](https://docs.docker.com/build/building/best-practices/#pin-base-image-versions) when refreshing the SDK and trust roots. Rebuild and rerun the tests after any change.

## Test without provider credentials

Run `make image-test` on Linux as a regular user with a local Docker Engine, GNU timeout, PostgreSQL 17+ server tools, Git and Python 3. It builds the image, creates a disposable database under a private temporary directory and starts a dedicated initialization container. The test removes database setup access before starting the API and worker containers. All three have networking disabled and use a local database socket. No host database or Docker socket is mounted.

A request from the embedded CLI must remain queued until a separate worker starts. The test checks the compiled console, mission state, simulated receipts, charge ledger, exported patch against the original checkout and rejection of the same request from another customer. The cleanup trap stops those processes and discards test data. Synthetic login credentials and local trust authentication are limited to this isolated drill.

## Connected deployment

For a reviewable staging plan, see [one Kubernetes namespace per workspace](staging.md). The renderer selects distinct database logins, a mounted policy and separate API and worker credentials. The process rehearsal runs locally without a cluster.

Use the [connected operator guide](connected.md) to prepare a protected configuration, an isolated database, an HTTPS origin and OIDC. This is a deployment contract for development and staging. No public SaaS is provisioned by this repository.

The image entrypoint is `/ensemble`. The default configuration path is `/run/ensemble/config.json`. Supply a read-only file accessible to numeric UID and GID 65532. Use the same reviewed configuration and checker digest for the API, all workers and deployment jobs. Run `/ensemble validate` with the configuration and `/ensemble validate --worker` inside the worker environment to [check credentials and account bindings offline](connected.md#model-accounts-and-key-rotation). Inject only the necessary secrets into each process from a secret manager. Avoid shared environment files, build arguments and command-line secret values.

| Process | Arguments | Settings and access |
| --- | --- | --- |
| Initialization job | `init` | Both database URLs. Run once before starting the first replicas. Use `sync` only for reviewed [changes](connected.md#change-an-existing-deployment). |
| API | `serve` | `ENSEMBLE_API_ONLY=true`, `ENSEMBLE_DATABASE_URL` for the restricted role, OIDC client secret. Use `ENSEMBLE_LISTEN=0.0.0.0:7310` **only** on an isolated workload network behind the proxy. |
| Worker pool | `worker` | Restricted database URL, the approved model keys, optional GitHub App key and read-only checker file at the configured path. Set `ENSEMBLE_WORKERS` for the pool. No inbound port. |
| Readiness probe | `probe` | Execute inside the API container with the same configuration. Checks `/readyz` and fetches the compiled UI entry script via loopback, with the public Host and no credentials. |

Set `sslmode=verify-full` and an appropriate CA file for PostgreSQL over a network. Keep the migration URL out of all long-running processes. See [worker pools](worker-pools.md) for optional broker permissions. Cap aggregate connection pools within the database connection budget. Keep replicas for separate trust zones isolated and grant egress only to their required dependencies. Application-level row policies assume a trusted service that sets the authorized workspace for each transaction. [Dedicated database logins](database-identity.md) add an independent single-workspace check. Direct database access and control of the service process are privileged.

Keep the root filesystem read-only, drop all capabilities, disable privilege escalation and set resource limits for each workload. The drill uses [Docker runtime controls](https://docs.docker.com/engine/containers/run/) including `--read-only --cap-drop=ALL --security-opt=no-new-privileges:true`. The image has no shell, local speech recognizer or language model. The packaged API and worker work without them.

Terminate TLS on the proxy, preserve the configured Host, disable buffering for event streams, bound input sizes and rates, and avoid logging credentials or callback parameters. Use `/healthz` for database reachability and `/readyz` for configuration readiness. Check the worker logs and oldest unclaimed work separately. A healthy API can accept requests with zero workers. Budget at least 15 seconds for graceful process shutdown. Drain and review unresolved charges and writes before maintenance or restoration. See the [recovery procedure](restore.md).

## Diagnose a service failure without exposing the request

Shared logs use fixed labels for unexpected API errors, failures to schedule work, failed turns and the HTTP server's fallback log. Service startup failures report the stage and a category. For example, `serve failed during configuration (file_missing)` tells the operator to check the configuration mount without printing a path. Run `ensemble validate` with the reviewed configuration in a private operator terminal for detailed validation.

| Observed category | First check |
| --- | --- |
| `configuration_changed`, `pool_login` | Compare the running component, workspace and installed configuration revision. |
| `file_missing`, `file_permission` | Check file mounts and the service account's read access. |
| `database_connection`, `database_login`, `database_permission` | Review connection settings, TLS, credentials and role bindings privately. |
| `deadline`, `query_canceled`, `connection_limit` | Inspect database load, worker deadlines and pool utilization. |
| `serialization`, `deadlock`, `duplicate` | Check concurrent commands and existing receipts before retrying. |
| `network`, `http`, `internal`, `database` | Review service health, request counts and the affected time range. Reproduce in a controlled environment with synthetic data if more detail is needed. |

The [classifier](../internal/servicelog/service.go) uses known errors and a short list of [PostgreSQL error codes](https://www.postgresql.org/docs/17/errcodes-appendix.html). It never prints SQL text, unknown error codes, connection strings or provider bodies. The [HTTP error logger](https://pkg.go.dev/net/http#Server) records that an error was reported and drops free-form text, including panic details. Keep these records separate from access reviews and the workspace audit trail. They cannot establish which person performed an action.

This covers the API and worker error paths, terminal callback server, process diagnostics for `serve`, `worker`, `probe` and `check-isolation`, and typed PostgreSQL errors in the startup and recovery commands. Interactive output, operator tools, application events, process crash dumps, ingress and third-party logs still need their own controls. Account for these when reviewing [sensitive data in logs](https://cheatsheetseries.owasp.org/cheatsheets/Logging_Cheat_Sheet.html#data-to-exclude).

Run the focused checks from a development checkout.

```sh
go test -race -count=5 ./cmd/ensemble ./internal/servicelog ./internal/httpapi ./internal/execution \
  -run '^Test(ServiceCauses|HTTPServerErrorsStayPrivate|RequestServiceLog|WorkerServiceLog|StartupLog)$'
```
