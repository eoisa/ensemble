# Stage one customer workspace

`ensemble stage` renders a Kubernetes JSON List for review. Each workspace has its own existing namespace, policy, API, worker pool, database identities and customer credentials. Repeat with distinct values for each customer. No credential lookup, cluster access, provisioning, database change or paid request occurs during rendering.

The default example below uses two roles. For publication isolation follow the [three-role example](separate-publication.md#kubernetes). It adds a publisher Deployment, ServiceAccount and NetworkPolicy. In that plan, only the publisher has the GitHub App key. The task worker never mounts the extra owner examples.

## Compare deployments before sharing a cluster

Use [the offline review](stage-review.md) to compare the complete set of independently prepared workspace policies and plans. Two deployments can both validate individually and still compete for the same resources.

## Try the example

After [setup](../README.md#run-locally), use the local executable or put `.local/bin` on `PATH`.

```sh
umask 077
ENSEMBLE_CONFIG=examples/staging/workspace.json .local/bin/ensemble stage examples/staging/plan.json > .local/staging.json
make stage-check
make stage-admission
make stage-smoke
```

The [policy](../examples/staging/workspace.json) and [plan](../examples/staging/plan.json) contain **placeholders**. The image digest, product snapshot, account fingerprints, models, addresses and checker digest are illustrative. No associated image, identity service or database is supplied. The two API replicas and two eight-slot workers reserve up to 32 database pool connections in steady state. That gives the operator 16 worker slots. Actual activity still requires assignments and execution evidence.

| Check | What it establishes |
| --- | --- |
| `make stage-check` | Renders both examples without inherited credentials. Checks the seven and ten objects respectively against the [published Kubernetes v1.35.0 schemas](https://github.com/kubernetes/kubernetes/tree/v1.35.0/api/openapi-spec/v3) and rejects an unknown field in each. The first run downloads three digest-checked files and installs `jsonschema` 4.25.1 into a private Python virtual environment. |
| `make stage-admission` | Starts a disposable Kubernetes v1.37.0 API server and etcd on loopback. Admits the seven objects and both pod templates under strict validation. Rejects anonymous API access, unknown fields, mismatched selectors and privilege escalation. |
| `make stage-schedule` | Linux on arm64 or amd64. Also checks [pool placement](#reserve-a-workspace-and-role-on-separate-nodes), including denied node relabeling, with the actual scheduler and simulated nodes. |
| `make stage-publisher` | Linux. Exercises all ten objects, the three separate process templates and their placement on reserved nodes. |
| [`make stage-cluster`](cluster.md) | Starts three temporary kind nodes on a disposable Linux Docker host and tests separate API and worker pods, login, networking and pod replacement. |
| [`make stage-cluster-calico`](cluster.md#require-isolation-on-the-first-attempt) | Repeats the cluster checks with a pinned Calico configuration. Even one observed forbidden connection at startup fails the trial. |
| `make stage-smoke` | Builds the console and worker. Creates a disposable loopback PostgreSQL cluster with a fresh test certificate, SCRAM logins, separate socket-only administrator access and the actual migrations. Renders a derivative of the example with ephemeral credentials, no checker volume and one pod of each type exercised. Checks a changed and an omitted CA. Runs both a normal worker and a second [private policy exercise](policy-checks.md) with the API, worker and child built into the same race-instrumented test executable. The latter must identify all six incorrect permissions through the signed-in HTTPS API. |
| `make hosted` | Exercises a connected change with protected checks and two customers. Model and GitHub transports are simulated. See the [handoff drill](connected.md#rehearse-without-credentials). |

The smoke test resolves the rendered Secret references from temporary test values. The API runs in the test process. A loopback listener substitutes for the pod socket and a temporary directory stands in for the policy mount. The worker runs as a separate `ensemble worker` process. A local HTTPS proxy and signed OIDC issuer exercise sign-in. Two identical submissions produce one local onboarding mission with eight accepted tasks and four simulated GitHub effects. The test checks `pg_stat_ssl` for both logins, retires the worker login, waits for worker exit and probes the API again. The split variant adds the third login and a separate publisher process. It waits for the task handoff, starts the publisher and then retires it. A second mission reaches publication with only the task process running. See [the split test boundaries](separate-publication.md#evidence-and-limits) for its simulated effects and checker relocation. Kubernetes admission and actual network enforcement require separate tests.

### Local Kubernetes admission

The [admission test](../scripts/stage-admission) needs Python 3.12+, OpenSSL 3 and curl. Its first run downloads a [Kubernetes project envtest release](https://github.com/kubernetes-sigs/controller-tools/releases/tag/envtest-v1.37.0) for macOS or Linux on arm64 or amd64. It checks the archive against the SHA-512 pinned from the [release index](https://github.com/kubernetes-sigs/controller-tools/blob/HEAD/envtest-releases.yaml) before extracting either executable.

`make stage-admission` accepts no context, credentials or manifest arguments. It sends the synthetic sample by HTTPS directly to its own loopback API server with a fresh test CA and client certificate. It never uses `kubectl`, a kubeconfig file or the operator's usual cluster. Only the test namespace and its two service accounts are created by the script in the temporary store. All other submissions use [server-side dry-run](https://kubernetes.io/docs/reference/using-api/api-concepts/#dry-run) and each successful dry-run is followed by a read that must return 404.

Pod security enforcement applies to [pods at admission](https://kubernetes.io/docs/concepts/security/pod-security-admission/). Submit each template separately as a Pod to exercise that boundary. The original pods pass. A second submission that requests privilege escalation must return 403. The two mismatched Deployment selectors must return 422 and seven intentionally misspelled field names must return 400.

The admission-only [test control plane](https://book.kubebuilder.io/reference/envtest) has no running nodes, scheduler, network plugin, storage driver or gateway. No workload is started and no customer service is contacted. Test actual routing, volume mounts, replica replacement and encrypted storage on the intended platform before release.

### Reserve a workspace and role on separate nodes

For larger worker pools, [check the cost of losing a whole node](stage-capacity.md#check-a-node-outage-against-actual-placement) and consider the optional `workerMinDomains` spread rule. Dedicated nodes separate roles and tenants. Several task replicas can still share a node.

The example sets `dedicatedNodes` to `true`. Each Deployment needs a Linux node whose `node-restriction.kubernetes.io/ensemble-pool` label matches that workspace and role. Its single pool toleration uses the same key and value with `Equal` and `NoSchedule`. The value depends on the namespace, tenant, workspace and role, so rotations and replica changes preserve placement. Omit the option for the original shared Linux placement.

Read the assignments from the rendered list before provisioning either pool.

```sh
jq -r '.items[] | select(.kind=="Deployment") |
  [.metadata.name,.spec.template.spec.nodeSelector["node-restriction.kubernetes.io/ensemble-pool"]] |
  @tsv' .local/staging.json
```

Have the infrastructure owner set the label and the matching `NoSchedule` taint on **each** node before admitting work. A [selector](https://kubernetes.io/docs/concepts/scheduling-eviction/assign-pod-node/) keeps these pods on the chosen pool. A [taint](https://kubernetes.io/docs/concepts/scheduling-eviction/taint-and-toleration/) keeps ordinary unscheduled pods out. Draining existing workloads remains an operator step. Enable the Node authorizer and [NodeRestriction](https://kubernetes.io/docs/reference/access-authn-authz/admission-controllers/#noderestriction). Restrict who can change nodes, grant tolerations, bind pods or set `spec.nodeName` directly. A shared administrator, gateway, database, storage system or model account can still affect both services. Validate host separation and peer latency on the intended hardware.

On Linux, `make stage-schedule` adds the [Kubernetes scheduler](https://kubernetes.io/docs/reference/command-line-tools-reference/kube-scheduler/) from the matching release, checked against a pinned SHA-256. It uses a temporary client configuration for the loopback test server. The test stores synthetic Nodes and Pods in disposable etcd. It marks each simulated node Ready and clears only its automatic startup taint because the node controller is absent. A simulated kubelet can change an ordinary label on itself and receives 403 for the reserved pool label. The API lands on its control pool. A shared worker lands on the open spare. The dedicated worker stays pending with an open spare and a different customer's pool, then lands once its own pool arrives. A worker missing the matching toleration stays pending. This tests scheduling without launching any containers.

## Check network separation before service startup

The optional `startupCheck` in a [deployment plan](../internal/staging/plan.go) starts a credential-free init container before the API, worker and any publisher. In [one cluster experiment](cluster.md#guard-the-trial-application), five of six newly created pods could initially reach a forbidden address. Use this extra check only with a reviewed network configuration and dedicated, continuously monitored test listeners.

For example, the following fragment assumes three private role-specific gateways. The example addresses stand for approved TCP test listeners, one for each role. Translate them to the operator's own **test listeners** inside the existing policy ranges. Omit `publication` inside and outside `startupCheck` for a deployment without a separate publisher.

```json
{
  "identity": ["10.47.21.15/32"],
  "providers": ["10.47.22.15/32"],
  "publication": ["10.47.23.15/32"],
  "startupCheck": {
    "identity": "10.47.21.15",
    "providers": "10.47.22.15",
    "publication": "10.47.23.15"
  }
}
```

Keep the actual service destinations in the corresponding lists. Each check address must be a distinct private IPv4 value, in exactly its own approved range, with a working listener on TCP 443. Do not direct it at an unrelated service. The command performs no DNS lookup and sends no application data. The renderer leaves the existing NetworkPolicy and service credentials unchanged. A useful deployment needs the positive controls to be healthy **throughout** the check. Test listener health independently. A dead host that drops packets could otherwise look isolated.

[The check](../internal/staging/startup.go) uses the same pinned image, identity restrictions, resource limits and read-only filesystem as its role. It receives only the list of test listeners and its role from the manifest. It has no volume mounts, service account token, secret references or application configuration. Restrict permission to modify pod templates, [mount Secrets](https://kubernetes.io/docs/concepts/configuration/secret/#information-security-for-secrets) and create workloads in the namespace.

The check requires **two consecutive rounds** separated by 250 ms. Each round tries the disallowed roles first. Each must time out on its specific target. Refusal or another transport error fails the attempt. The role's own connection must succeed. Each [connection](https://pkg.go.dev/net#Dialer.DialContext) has a 1.8-second timeout and the whole command has a 16-second deadline. Every failure exits unsuccessfully before the service starts. Kubernetes can [restart a failed init container](https://kubernetes.io/docs/concepts/workloads/pods/init-containers/). Inspect restart counts, events and `kubectl logs POD -c check-isolation --previous`, and treat any retry as a rollout failure pending investigation. A later successful attempt can start the service.

A successful check covers those addresses at that time. The check cannot authenticate a listener, establish [continuous network isolation](https://kubernetes.io/docs/concepts/services-networking/network-policies/#pod-lifecycle), detect every possible destination or stop an active service when enforcement fails. Require independent monitoring and a stop procedure. Without `startupCheck`, deployment rendering retains the original behavior. The [Calico exercise](cluster.md#require-isolation-on-the-first-attempt) uses this option and rejects any retry.

## Prepare a reviewed plan

For matrix deployments, [check worker loss and retry capacity](stage-capacity.md) against the exact workload before reserving cluster resources.

1. Follow [connected setup](connected.md) and [image deployment](deployment.md). Choose a unique origin, issuer and subject mapping. Use the same reviewed configuration for installation, rendering and startup. Keep the file and generated list private. The list includes infrastructure names and a policy digest, and the mounted policy includes account metadata and key fingerprints.
2. Build and verify the image, then pin its fully qualified registry path and SHA-256 digest. Use a pre-provisioned namespace with restricted admission, resource quotas and no untrusted writers. Only the operator should be able to create pods, attach storage, alter network policies or change deployment settings. Check the [Restricted pod standard](https://kubernetes.io/docs/concepts/security/pod-security-standards/#restricted).
3. Provision a separate database for the customer or an equivalent reviewed isolation boundary. Configure the workspace offline. Register **two different dedicated logins** using the [database identity procedure](database-identity.md). The API and worker registry entries bind the same customer scope. Both inherit the runtime role. The database restricts customer scope, while the process configuration and available credentials separate the jobs. Keep both administrator and unrestricted bootstrap credentials outside the namespace.
4. Set CPU, memory, replicas, worker slots and pool sizes. Budget the sum of replicas times connections across both pools. Reserve additional database capacity outside this limit for administration, draining sessions and failures. `Recreate` can interrupt service during a rollout and does not guarantee a single instance during manual replacement. Review [Deployment lifecycle](https://kubernetes.io/docs/concepts/workloads/controllers/deployment/#recreate-deployment) and [worker retirement](database-identity.md). A replica count never authorizes a mission to expand.
5. Supply reviewed, canonical CIDRs for the destinations below. Test the actual post-routing addresses. Use tightly controlled egress gateways or dedicated addresses for domains with changing or shared IPs. The generator cannot infer or verify their ownership.
6. Generate the list again with the real plan and inspect the diff. The two service accounts have token mounting disabled. The two deployments run non-root with read-only filesystems, the runtime default seccomp profile, no added privileges and explicit resource limits. A single ClusterIP service targets the API. Review the two network policies with the cluster operator.

## Mount each input separately

Create uniquely named, [immutable, versioned Secrets](https://kubernetes.io/docs/concepts/configuration/secret/#immutable-secrets) through the operator's secret manager. The list contains references only. Supply registry access separately if needed.

| Plan field | Required contents |
| --- | --- |
| `configSecret` | `config.json` mounted at `/run/ensemble/config/config.json` for both roles. Optional `database-ca.pem` in the same directory if `database.caSha256` is set to the SHA-256 of its exact PEM bytes. |
| `api.secret` | `ENSEMBLE_DATABASE_URL` for the API login and the key named by `oidc.secretEnv`. |
| `workers.secret` | `ENSEMBLE_DATABASE_URL` for the worker login, every distinct route's `secretEnv` and the GitHub App `keyEnv` only if publishing. |
| `workers.slots` | 1–512 per replica, or up to 4,096 for a [dedicated policy pool](checker-process.md#larger-policy-pools). All replicas together must fit the workspace cap. |
| `workers.matrixChildThreads` | Optional parallelism from 1 to 512 for a [dedicated matrix checker](checker-process.md). Requires a configured matrix budget. Mandatory for [CEL](policy-checks.md). The API rejects this option. |
| `checkersClaim` | Read-only files directly under `/run/ensemble/checks` for the worker only. Required exactly when there are WebAssembly modules to mount. A built-in CEL evaluator alone uses no volume. Match each module's digest, allow the worker UID to read it and select storage compatible with the intended placement. |

Set each database URL to a single host with the exact database name, port, user, `pool_max_conns` and `sslmode=verify-full`. Use the system roots or set `sslrootcert=/run/ensemble/config/database-ca.pem` with `caSha256`. For a pinned CA, the process checks the mounted file and compares the resulting trust pool with the driver's configured roots. Protect hostnames as well as credentials when rotating. The service validates `ENSEMBLE_STAGE_BINDING` before opening a pool. This detects drift in the mounted policy, component, limits and database destination. Anyone who can replace the deployment can also replace this binding. It is not a signature.

For a [connected portfolio](connected-portfolio.md), the same read-only worker mount must also hold the detached tests. Pin the suite and source review independently. The API has the policy digests but carries no suite volume.

## Check the network and release gate

| Workload | Inbound | Outbound |
| --- | --- | --- |
| API | TCP 7310 from pods labelled `app.kubernetes.io/name` with the configured gateway application **in the specified gateway namespace** | DNS over TCP and UDP 53, configured PostgreSQL port and identity endpoints over TCP 443 |
| Worker | No ingress rule | DNS, PostgreSQL, and approved provider or GitHub destinations over TCP 443 if needed |

Use an enforcing network plugin and review every policy selecting these pods. Permissions from multiple policies add together. Address rewriting, node traffic, DNS and service routing can change the observed boundary. Test forbidden as well as allowed destinations, including access to the other customer's namespace. A destination CIDR does not authenticate a website. See [Kubernetes NetworkPolicy semantics](https://kubernetes.io/docs/concepts/services-networking/network-policies/) and apply independent destination controls.

Terminate HTTPS at the approved gateway. Preserve the public Host and support unbuffered event streams. Protect the internal HTTP hop or use an independently configured encrypted service network. This profile uses database polling without NATS and has no WebRTC route. Web chat, the API and authenticated CLI are the client paths.

Before a release, review the target context and the cluster's [OpenAPI version](https://kubernetes.io/docs/concepts/overview/kubernetes-api/#openapi-v3). Run strict server-side dry-run against a designated staging cluster only after authorization to share the manifest. Check policy admission, actual Secret projections, gateway login, worker registration, stop and recovery, and a cross-customer denial. Validate provider limits and GitHub repository controls before enabling live writes. Keep the prior configuration and an independent restore path. Follow the [launch gates](status.md).
