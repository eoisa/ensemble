# What the harness has demonstrated

The [design review](design/README.md) records the original proposal. This page separates repeatable implementation results from the remaining [release requirements](design/validation.md#release-gates-after-implementation-is-authorized). A passing test run is evidence for its own workload and environment.

**Use today** for a local development trial with synthetic inputs. Start at the [quick start](../README.md#run-locally). Try the on-device team for real local inference. Inspect the independent verdict, download the patch and compare the files. A separate [connected deployment](connected.md) is available for controlled integration testing.

**Keep customer launch on hold.** No public SaaS instance, hosted model quota, live GitHub installation, production data or 25,000-worker capacity is established by this repository. No equivalence to another company's private system has been measured.

## Evidence by stage

| Stage | Reproducible evidence | Remaining decision or test |
| --- | --- | --- |
| 0 · Foundation | [Two customers, 94 persisted event schedules, races and restore](control-drills.md#local-evidence). Run `make test recovery isolation`. The [restore drill](restore.md) quarantines work before a service starts. | Rehearse on the intended infrastructure, backup medium and access roles. Document acceptable data loss and time to recover. |
| 1 · One mission | [On-device inference](on-device.md), [Git commit intake](intake.md), [nested delegation](delegation.md), [browser voice](voice.md), CLI and API. [`make hosted`](connected.md#rehearse-without-credentials) exercises two customers over TLS, OIDC, a dedicated worker login and verified delivery. Provider and GitHub responses are simulated. | With authorized accounts, use a dedicated test repo and issue. Check the actual branch, PR, check identity and revision, single comment, provider bills and absence of merge or deployment. Test failure and recovery with the real services. |
| 2 · Workspace discussion | [Restricted threads and release decisions](control-drills.md#review-a-private-finding), [challenges and attribution](claims.md), [screening and direct escalation](board-screening.md) and [source holds](incident-trace.md). Run `make e2e` and, on supported hardware, `make pilot-screen`. | Perform independent tenant and privacy reviews across every deployed path, including logs, third-party retention and backups. Test local languages and human incident response. Reassess whenever adding a new delivery channel. |
| 3 · Expansion | [Worker limits](scale-reviews.md), [account pauses](connected.md#provider-waits-and-hard-limits), [35,000 synthetic leases](control-drills.md#thirty-minutes-of-reservations), [HTTP pause under forum traffic](forum-load.md) and [worker loss during real checks](processes.md). | Validate shared infrastructure under noisy peers, provider failures and sustained churn. Set independent service objectives for each customer and verify prompt emergency control under the production topology. |
| 4 · Real capacity | [Observed execution intervals](capacity.md), [protected evaluations](evaluations.md) and a [fixed half-hour window](matrices.md#a-measured-half-hour). | **Open.** At least 25,000 distinct authorized workers must be doing model or tool work at every instant of the target window for one owner. Preserve the second customer's service, reconcile bills, exercise stop and publish independently checkable coverage. |
| 5 · Customer launch | [Deployment checks](deployment.md), [Kubernetes staging and a TLS process drill](staging.md), [dedicated logins](database-identity.md), [recovery](restore.md) and [security reporting](../SECURITY.md) are available. | Resolve earlier gates. Review isolation, secrets, egress, storage, retention and deletion, support access, alerts and incident drills. Establish customer-specific acceptance tests and explicit operating authority. |

## How to interpret an autonomous result

* The default exercise executes deterministic policies against a sealed application. The optional local model handles bounded tasks using real inference. A connected provider or GitHub test that substitutes HTTP responses is labeled as such. An email, production change or paid request is never needed for the default verification suite.
* A passing checker establishes the behavior it tested. For the onboarding fixture, a person returning from sign-in reaches the invited workspace. Improvement in actual customer activation requires a later [product measurement](measurements.md).
* Compare teams with a simpler baseline. The [paired pilot](comparison.md) found that adding agents could raise the cost of a correct answer without improving accuracy. The [recommendation experiments](recommendations.md) expose order effects. These small fixtures cannot predict the success rate on a blind backlog of customer work.
* A configured slot, a reservation, an active process, a page of provisional results and a verified interval mean different things. Only qualified intervals count toward simultaneous work. A simulated load test earns zero such credit.

## Before the first funded trial

Freeze the mission, source digest, acceptable outputs, allowed providers, cost ceilings and stop policy. Verify the deployment with `isa validate` and `isa validate --worker` in the corresponding environments. Check [recent worker reports](worker-pools.md#check-the-worker-processes), the [capacity forecast](control-drills.md#preview-an-increase) and the [account plan](capacity.md#size-a-proposed-workload). Start with an isolated read-only trial. Keep a separate operator able to freeze each workspace.

Record the commit, configuration revision, predeclared workload and every failed attempt. Include unresolved effects, external prices and actual charges. Keep raw customer records inside their authorized boundary. Rehearse publication only after separately approving the [repository and CI path](connected.md#optional-github-app). Supply independent review of quality, safety and recovery before widening access.
