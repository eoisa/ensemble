# Review several customer deployments together

Use `ensemble stage-review` before staging separate customers on one cluster. This is an optional strict deployment profile. Each plan is first checked against its own policy using the same validation as [the renderer](staging.md).

```sh
ensemble stage-review north/workspace.json north/plan.json south/workspace.json south/plan.json
```

Pass 2 to 32 pairs in deployment order. Each policy must contain one connected workspace. Use canonical hostnames and at most 128 database network prefixes per plan. Run on a trusted machine with local copies. The command needs no service credentials, model requests, database login, DNS lookup or Kubernetes access. It ignores `ENSEMBLE_CONFIG` and reads only the named inputs for this comparison.

The JSON output gives the number of workspaces, total configured replicas, worker and publisher slots, maximum requested database connections, CPU in millicores and memory in MiB. It includes every replica in the plans. Use the [capacity trials](two-hosts.md) to assess actual concurrency. The report uses one-based input pair numbers, never addresses, account names, customer names or token digests.

- Exit 0 means no listed conflicts were found in this input set.
- On a finding, the command writes the report and exits unsuccessfully so that a deployment check can stop. Resolve or separately review every finding.
- If an input is invalid, the command fails without printing a partial report. Validate the indicated pair separately with `ensemble stage`.

## Interpreting a finding

| Reason | What to check |
| --- | --- |
| `workspace` | The same tenant and space appear twice. Include each deployment once. |
| `namespace` | Both renders use the same Kubernetes namespace. They emit identical object names. [Names are scoped by namespace](https://kubernetes.io/docs/concepts/overview/working-with-objects/namespaces/). |
| `gateway_selector` | Both ingress rules allow the same namespace and gateway application label. A matching pod can reach both APIs. Check the [combined selector](https://kubernetes.io/docs/concepts/services-networking/network-policies/#behavior-of-to-and-from-selectors) and use separately controlled gateway namespaces for independent customers. |
| `gateway_in_workload_namespace` | The other workspace occupies a gateway namespace. Check the ingress selectors and the authority to set labels. |
| `shared_nodes` | The plan lacks dedicated node placement. Check the reservation and [node isolation controls](https://kubernetes.io/docs/concepts/security/multi-tenancy/). |
| `origin_needs_canonical_host` | Supply an ASCII DNS name or unambiguous IP literal for the browser host. |
| `browser_host` | The origins share a cookie host even across ports. [Cookies share the host across ports](https://www.rfc-editor.org/rfc/rfc6265.html#section-8.5). Use distinct hostnames and inspect the gateway's routing and cookie policy. |
| `oidc_client` | The exact issuer and client ID repeat. Check callback registrations, logout behavior and customer boundaries. |
| `provider_account` | The provider and declared billing account repeat. Separate per-deployment limits could draw on one quota. |
| `credential` | A configured key digest repeats across policies, including service account and model credentials. Reconcile ownership before provisioning. |
| `github_installation` | The same GitHub installation could authorize both deployments. Inspect the repository and permission grants. |
| `github_repository` | The repository ID or case-insensitive repository name repeats, even if the issues differ. Check the intended destination. |
| `database_host_or_range` | The database host is the same or the configured network ranges overlap. Check the actual server, routing, connections and storage isolation even across ports and database names. |

This profile calls attention to shared infrastructure even when intentionally provisioned. It leaves the original single-workspace rendering path available. The [comparison](../internal/staging/review.go) does not discover additional deployments, credentials supplied under different names, provider-side parent quotas, issuer aliases, DNS aliases, actual mounted volumes or database back ends. Reused environment variable names and Secret names in separate namespaces alone are not evidence of shared keys. Validate deployed identities, policies, storage, billing and incident response separately. Continue to require [cluster checks](cluster.md) and [independent acceptance](status.md).

## Reproduce a collision without secrets

```sh
ensemble stage-review examples/staging/workspace.json examples/staging/plan.json \
  examples/staging/publication/workspace.json examples/staging/publication/plan.json
```

These are two arrangements for the same synthetic customer. Expect a nonzero exit with multiple findings. The [tests](../internal/staging/review_test.go) also cover a separate pair and exercise one conflicting setting at a time in both argument orders.
