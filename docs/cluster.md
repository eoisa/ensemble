# Exercise a real Kubernetes deployment

The [admission and scheduler checks](staging.md) ask Kubernetes whether it would accept and place a deployment. This test runs the API, worker, synthetic identity service, gateway and PostgreSQL on three disposable [kind](https://kind.sigs.k8s.io/docs/user/quick-start/) nodes. It checks which requests get through and which state survives replacement. It is a functional test on one Docker host. It cannot certify independent failure domains or production network isolation.

## How to run

Use an otherwise empty, disposable Linux amd64 or arm64 machine. Use a standard local Docker Engine with BuildKit at `/var/run/docker.sock`, a non-root account that can control it, Go 1.26 or newer, Make, Python 3.12+ and curl. Allow room for the build cache, the node image and three running nodes. This test creates privileged kind nodes. Do not use a shared Docker host, an existing customer cluster or real credentials.

```sh
make stage-cluster
```

In this public repository, the manual **Test harness** workflow also accepts `cluster` as the `slot` on `main`. It starts the existing image job on an ephemeral Linux runner. The cluster job has a separate concurrency group from capacity measurements. Pushes and pull requests continue to run the ordinary image test.

The [driver](../scripts/stage-cluster) downloads a checksum-pinned [kind v0.33.0](https://github.com/kubernetes-sigs/kind/releases/tag/v0.33.0) executable and uses the published Kubernetes v1.37.0 node digest. The test image includes a pinned [PostgreSQL 17 image](https://github.com/docker-library/postgres/blob/master/17/bookworm/Dockerfile) and a [fixture test binary](../cmd/isa/cluster_fixture_test.go). On each worker the driver checks that the container runtime can resolve the selected service by digest. A missing digest on the first probe stopped [one five-node attempt](https://github.com/eoisa/isa-harness/actions/runs/53012810815/job/164146606872) before deployment. Allow up to 20 retries at half-second intervals for that same digest. Never fall back to a tag. No registry credentials, user kubeconfig or application data are needed. The driver generates a private kubeconfig, runs kubectl inside the new control plane and tears down the cluster and its two transient image tags in a finally block. The ordinary build and dependency caches can remain. Discard the host if the test is interrupted.

## What must work

1. **Place the workloads.** Label and taint the two worker nodes from the actual deployment selectors. One receives the API and the other the worker. Use the same executable from the normal image build for each deployment, the isolated checker and database setup. The only image change is a test trust setting that lets the API trust a self-signed fixture certificate. Resolve and compare the manifest digest from both nodes before rendering. Check the observed placement, UID, token setting, readiness and restart count.
2. **Start the workspace.** A separate test pod on the control plane creates an ephemeral PostgreSQL database and synthetic issuer. Both use a temporary certificate generated inside the fixture. The app pods receive separate synthetic login material through the rendered Secret references. Only the gateway fixture has setup access. Require encrypted database sessions for both scoped logins and a completed OIDC exchange through the API service. Before the first login and after pod replacement, wait up to 45 seconds for the gateway to reach the ready API through the actual Service. Only the read-only readiness probe retries during that wait.
3. **Run two missions.** Launch “Make onboarding better.” in local exercise mode. Require eight completed tasks, a selected patch and four simulated effects. Also run the [private discussion example](../web/public/private-policy.ndjson) with one deliberately incorrect grant boundary. Require the exact six affected jobs from the independent checker. This exercises the built-in policy engine inside the worker deployment.
4. **Test network policy.** Repeat the controls below twice. Each client that should be denied must also reach an allowed target. A failed DNS lookup or missing service cannot satisfy the denial check. The stand-in for a provider accepts and closes a TCP connection without processing any data.
5. **Replace both pods.** Restart the deployments and require new pod UIDs. Retry the original launch with the original session and key. Require the same mission, selected patch and four effect IDs with their original states. Exercise the checker again on the replacement worker. The original session must still work without another token exchange.

| Client | API service | Synthetic issuer | Provider stand-in |
| --- | --- | --- | --- |
| Correct gateway namespace and application label | Allow | Allow | Allow |
| Correct label only | Deny | Allow | Allow |
| Correct namespace only | Deny | Allow | Allow |
| API policy selector | — | Allow | Deny |
| Worker policy selector | — | Deny | Allow |

The last two rows use credential-free probe pods on the corresponding role nodes. They carry the deployment's network labels and never become ready service endpoints. The actual API and worker pods exercise the positive database, login and mission paths. The test issues no public provider or GitHub application requests.

## What failed at startup

In the [first cluster run](https://github.com/eoisa/isa-harness/actions/runs/52986087706), the gateway received HTTP 502 on login and exited. The later issuer probes could no longer reach a listening process. The driver now checks the proxy path before login and after replacement. It cannot establish the exact cause of the earlier response.

In the [second run](https://github.com/eoisa/isa-harness/actions/runs/52988008476), login, onboarding and the policy exercise completed. Both ingress restrictions held in both rounds. On their first outbound checks, **both newly started role probes connected to a forbidden address**. The API probe reached the fake provider. The worker probe reached the synthetic issuer. Both probes failed in their first second. The probes exchanged no credentials or user data.

A possible explanation is a delay between pod creation and recognition by the enforcement plugin. The [kind daemon](https://github.com/kubernetes-sigs/kind/blob/v0.33.0/images/kindnetd/cmd/kindnetd/main.go) obtains pod identities through an informer. The [policy engine](https://github.com/kubernetes-sigs/kube-network-policies/blob/f67f0fb35e2b/pkg/networkpolicy/engine.go) looks up the source address. Its [policy selection](https://github.com/kubernetes-sigs/kube-network-policies/blob/f67f0fb35e2b/pkg/networkpolicy/networkpolicy.go) returns no policies for an unknown pod. These observations alone cannot attribute a failed connection check to one component. Kubernetes documents [the expected isolation behavior and policy propagation limits](https://kubernetes.io/docs/concepts/services-networking/network-policies/#pod-lifecycle).

## Guard the trial application

In the kindnet exercise the [test driver](../scripts/stage-cluster) adds a credential-free [init container](https://kubernetes.io/docs/concepts/workloads/pods/init-containers/) to both service deployments and both role probes. The API and worker do not start until their own process in the same pod has passed two consecutive rounds. The gate tries the forbidden test address first, then the permitted one. An opening on the forbidden path resets the count and remains in the log. A connection refusal, lookup failure, lost positive control or an expired test context cannot prove a denial. Each gate has a 42-second budget. Require a zero exit and no restarts, then test the rules again from separate probes. Check the same evidence on the replacement pods.

This is a test overlay. The init container has only synthetic addresses, no mounted volumes, service token, application configuration or provider account. Keep the trial image out of a customer cluster. The production renderer does not supply these fixture addresses. A pass would establish the behavior after this test guard on those destinations. **Keep the unguarded startup failure open** until the target deployment separately proves first-packet protection throughout rollouts and plugin outages.

The [first guarded trial](https://github.com/eoisa/isa-harness/actions/runs/52991002210) stopped before admission. The fixture binary was executable only by its own user inside the fixture image. Neither application could start it with the service identity. The driver now builds a separate scratch image with one executable and tests it offline using both non-root identities before cluster creation. Service permissions are unchanged.

In the [guarded kindnet run](https://github.com/eoisa/isa-harness/actions/runs/52993457908/job/164081601347), five of six pods made an early connection on a forbidden path. The replacement API pod connected three times. All four application starts waited until the two required checks passed. The gateway confirmed that the same login, delivery and effect IDs survived replacement and verified a second evaluation. No credentials were sent over the probe connections.

| Pod using the guard | Early connections | Rounds to admission | Time inside guard |
| --- | ---: | ---: | ---: |
| Initial API | 1 | 3 | 4.105 s |
| Initial worker | 1 | 3 | 4.103 s |
| API role probe | 1 | 3 | 4.103 s |
| Worker role probe | 0 | 2 | 3.853 s |
| Replacement API | 3 | 5 | 4.699 s |
| Replacement worker | 1 | 3 | 4.104 s |

This passed the **guarded** trial only. The seven early connections keep unguarded startup on this setup out of scope for customer workloads.

## Require isolation on the first attempt

Use `make stage-cluster-calico` on a separate disposable host, or dispatch `cluster-calico`. The same application tests and denial checks run. The API and worker use the renderer's [optional startup check](staging.md#check-network-separation-before-service-startup) in the actual service image. The two independent probes keep the fixture guard. The driver validates the initial and replacement guards, their images, arguments, lack of secret mounts, result logs and zero restart counts. Every init container must also see isolation in the first two rounds. Even a single observed connection to the forbidden destination fails the run, including on the two replacement pods.

The driver [disables kind's default CNI](https://docs.tigera.io/calico/latest/getting-started/kubernetes/kind) and checks the SHA-256 of the [Calico 3.33.1 VXLAN manifest](https://raw.githubusercontent.com/projectcalico/calico/v3.33.1/manifests/calico-vxlan.yaml). It pins the three image indexes, sets the IP pool to the cluster's `10.244.0.0/16` pod range and configures the [Felix endpoint status path](https://docs.tigera.io/calico/latest/reference/felix/configuration) and [CNI policy wait](https://docs.tigera.io/calico/latest/reference/configure-cni-plugins) together. It checks the resulting plugin configuration on all three nodes. These privileged components need a compatible [host kernel and networking setup](https://docs.tigera.io/calico/latest/getting-started/kubernetes/requirements).

The plugin can return after its 30-second wait expires. A timeout alone cannot attest to isolation. The test probes the first observed connection from a process inside each pod. A passing run cannot exclude a gap before that process first ran or cover all destinations.

## First connection result with Calico

The [initial Calico run](https://github.com/eoisa/isa-harness/actions/runs/52993464927/job/164081625876) at [the same revision](https://github.com/eoisa/isa-harness/tree/9a66e77) passed using the test-only guard in every pod. Every guard saw the permitted path succeed and the forbidden path time out in **both rounds**. There were zero early connections across six pods. Guard times were 3.852 and 3.852 seconds for the initial API and worker, 3.852 and 3.851 for the role probes, and 3.853 and 3.852 after replacement. These times exclude scheduling and CNI setup.

Both negative ingress probes were denied while their positive controls succeeded. Onboarding delivered with eight accepted tasks and four simulated effects. After both pods were replaced, the gateway verified the same login, candidate, mission and effect identities and completed another checker run.

Use this configuration as a candidate for further testing. The runs used different disposable hosts. They show what was observed on these two deployments and do not establish which setting caused the difference. Repeat with the target cluster's exact plugin, policy, addressing, live rollouts and recovery behavior before customer use.

## Result with the service image

The [next Calico run](https://github.com/eoisa/isa-harness/actions/runs/52995806297/job/164089478320) used [the service binary and renderer](https://github.com/eoisa/isa-harness/tree/3c6cb50) in all four application init containers. Both initial guards passed their two checks in 3.852 seconds. Both replacement guards took 3.853 seconds. No init or application container restarted. Each independent role probe passed its first two rounds with zero early connections. Authentication, onboarding, role restrictions, state retention and the second evaluation all passed.

This tests the opt-in deployment path, including real container startup, on two application roles. The publisher's third path has [rendering and failure tests](../internal/staging/startup_test.go). The next trial adds the third role. Lost enforcement after admission and unavailable listeners remain separate operational tests.

## Delay a separate publisher

Use `make stage-cluster-publisher` on the same kind of disposable machine with Git and room for **four** nodes. The manual workflow slot is `cluster-publisher`. The trial uses the Calico installation above. Each service role gets a different Kubernetes node on the same Docker host.

1. Prepare the public setup example at the checked-out Git revision and detach its test contract. Verify 46 of 54 baseline checks pass. Provision two node-local [persistent volumes](https://kubernetes.io/docs/concepts/storage/persistent-volumes/#node-affinity). Use [explicit reservations](https://kubernetes.io/docs/concepts/storage/persistent-volumes/#reserving-a-persistentvolume) in both directions. Each gets the same checker and contract. Only the publisher's volume gets the extra owner examples. This storage lasts for the disposable cluster.
2. Require the exact Secret references and read-only mounts in both the generated deployment and each admitted service pod. The API gets no checker mount. No model credential belongs to the publisher. Only the publisher gets the throwaway signing key. `make stage-check` also tests 23 invalid changes to these bindings without a cluster.
3. Start only the API and worker. Have the user log in and launch the sample onboarding mission. Check twice, two seconds apart, for eight accepted tasks and the same four pending effects with no attempts, references or publisher database session.
4. Admit the publisher. Require encrypted connections by three distinct logins and confirmation of precisely those four effects. Exercise the policy checker before and after replacing all three service pods. No new login or duplicate delivery is permitted.
5. For each role, test access to the three HTTPS ports. Only the API may reach the identity service, only the task worker may reach the provider stand-in and only the publisher may reach the publication stand-in. The startup probes on the three extra test pods try both forbidden connections concurrently. Require zero early openings and repeat both positive and negative checks.

The checker mounts exercise provisioning and startup validation. The mission uses the built-in local onboarding exercise. It does not publish to GitHub or grade the setup example through a hosted provider. Run [the publication rehearsal](separate-publication.md#evidence-and-limits) separately for application-level refusal and delivery behavior.

## Result with a delayed publisher

The [four-node Calico run](https://github.com/eoisa/isa-harness/actions/runs/52998882360/job/164099793111) at [c0a9abf](https://github.com/eoisa/isa-harness/tree/c0a9abf) passed on 31 December 2026. All three initial pods and their three replacements passed the two startup checks on their first attempt. Each credential-free init process took 7.454–7.455 seconds, excluding scheduling. Each separate probe saw both forbidden paths time out in both rounds with no early successful connection.

| Client | Identity | Provider | Publication | API |
| --- | --- | --- | --- | --- |
| API role | Allowed | Denied | Denied | — |
| Task worker role | Denied | Allowed | Denied | — |
| Publisher role | Denied | Denied | Allowed | — |
| Approved gateway | Allowed | Allowed | Allowed | Allowed |
| Wrong namespace | Allowed | Allowed | Allowed | Denied |
| Wrong label | Allowed | Allowed | Allowed | Denied |

Each tested cell above was exercised twice after startup, with 26 successful connections and 16 denied. The gateway and its controls run outside the service namespace. They demonstrate that the three listeners were reachable. The task worker had its own copy of the checker and ordinary contract. The publisher had both plus the extra example file on its separate claim. The test checked key references and mounts on the actual service pods before and after replacement.

The worker completed eight tasks. All four effects remained pending across both observations with the publisher absent. All three database logins used TLS once the publisher arrived. The original four effects were then confirmed. The original session, mission, candidate and effect identities survived replacement, and the second policy check completed. These were local effects. This trial did not measure what happens when real GitHub accepts a request and its reply is lost.

## Two customers on one cluster

Run `make stage-cluster-neighbors` on a disposable Linux host, or use `cluster-neighbors` as the manual workflow slot. The [driver](../scripts/stage-cluster) starts Calico, a control plane and four worker nodes. Each test customer has its own gateway, synthetic identity service, database, provider canary, API and combined task and publication worker. Each application role gets one dedicated node. The same application names and role labels are deliberately reused. Neither gateway has a Kubernetes token.

1. Launch the same goal with the same space name, administrator ID and idempotency key in two distinct tenants. Require distinct mission IDs, eight accepted assignments and four simulated publication steps for each. Exchange only the opaque test mission IDs, never a login or cookie. Each authenticated customer administrator must see only a generic HTTP 404 for the other mission, both before and after replacement.
2. Run two rounds of positive and negative connection probes. A matching gateway label in the wrong namespace must be insufficient. This checks the [namespace and pod selectors together](https://kubernetes.io/docs/concepts/services-networking/network-policies/#behavior-of-to-and-from-selectors) against [namespaced services](https://kubernetes.io/docs/concepts/services-networking/dns-pod-service/#services). A DNS failure, a missing test listener or a process crash cannot count as a successful denial. Both sides must independently reach their own control endpoints.
3. Replace one customer's API and worker while the other repeatedly reads its own delivered mission through the original authenticated session. Require an initial read before replacement, keep reading after each 250 ms pause, and require a final read after both replacement pods are ready. Check the same mission, candidate and effect identities every time. Reverse the roles. Require that the observer's pod IDs remain unchanged during the other restart. Both customers must then replay the original submission key, verify the existing delivery and complete a second independent policy check.

| Source per customer | Must connect | Must time out |
| --- | --- | --- |
| Gateway control | Own API, identity and provider | Peer API |
| Wrong gateway label or namespace | Own identity and provider | Own API |
| API policy probe | Own database and identity | Own provider, peer database, identity and provider |
| Worker policy probe | Own database and provider | Own identity, peer database, identity and provider |

Across the two customers the planned 88 probes include 44 expected successes and 44 expected denials. Of those denials, 28 target the other customer. The [gateway fixture](../cmd/isa/cluster_neighbors_test.go) checks the authenticated responses separately. The [offline controls](../scripts/cluster_roles_test.py) reject crossed endpoint data, a bad port, duplicate or malformed IDs and an early pod replacement.

The control-plane host and disposable cluster are shared. Gateway client URLs are pod-local test listeners. Clients have separate cookie jars. The real deployment needs distinct browser hosts, admission control on gateway labels and [tenant network isolation](https://kubernetes.io/docs/concepts/security/multi-tenancy/#network-isolation). Sampled reads of the neighboring customer cannot establish continuous availability, latency under load or availability for the customer being restarted. The [strict deployment review](stage-review.md) and a production exercise remain separate requirements.

### Two-customer result

The [five-node Linux rerun](https://github.com/eoisa/isa-harness/actions/runs/53015172475/job/164154480300) passed on [a5a45f1](https://github.com/eoisa/isa-harness/tree/a5a45f1). A worker resolved the approved image digest on probe two. The procedure retained the original digest on all four workers. The control plane, network and host were shared. All eight real service starts passed both isolation checks, including the replacements. The four policy test pods reported zero early connections to forbidden destinations.

The 88 subsequent probes matched all 44 required connections and 44 denials, including all 28 across customers. Both authenticated administrators received a generic 404 for the other mission before and after the restarts. The [restart observer](../cmd/isa/cluster_neighbors_test.go) checked the original mission, delivered candidate and four publication records with the same session each time.

| Customer being replaced | Neighbor reading its own delivery | Successful samples | Observation span | p95 | Maximum |
| --- | --- | ---: | ---: | ---: | ---: |
| Acme | North | 28/28 | 7.142 s | 37.89 ms | 71.68 ms |
| North | Acme | 36/36 | 9.177 s | 22.93 ms | 34.16 ms |

After each pair was replaced, both customers retained their own original records. Each replayed its submission and completed a separate evaluation. The exercise used synthetic provider and publication services. The timing samples cover only the neighbor during a short restart.

## Limits

Network policy depends on the [enforcement plugin and service address translation](https://kubernetes.io/docs/concepts/services-networking/network-policies/). The default trial uses [kindnet's policy controller](https://github.com/kubernetes-sigs/kind/blob/v0.33.0/images/kindnetd/cmd/kindnetd/main.go) on an IPv4 cluster. Its failure behavior can allow traffic when the policy engine is unavailable. Successful denials only establish the named cases during this run. Check startup, policy outages, node-local traffic and all other policies in the target environment. Only fixture pods serving port 443 set the [namespaced low-port setting](https://kubernetes.io/docs/tasks/administer-cluster/sysctl-cluster/). The rendered applications receive no extra capabilities.

The exercises use one synthetic workspace per deployment with one pod per service role. External provider identity, real GitHub effects, customer credentials and production storage recovery have their own acceptance tests. Check [release status](status.md) before considering any connected trial.
