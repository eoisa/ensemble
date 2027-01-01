# Follow work across processes

Open a mission's **Activity → Inspect worker processes** as a workspace administrator or security reviewer. An entry covers all task attempts from one service instance during this revision. Use the same ID under **Inspect inputs → Identifiers and digests** to follow a particular forum post or expense.

```sh
ensemble executors MISSION_ID
ensemble executors MISSION_ID NEXT_PROCESS_ID
ensemble inputs ATTEMPT_ID
```

The HTTP route is `GET /v1/missions/{id}/executors?after=PROCESS_ID`. Each response covers at most 16 processes. Send the exact `next` value on the next request. Each read checks the role, revision and any withdrawn sources again. The operator view loads on demand. Refresh from the beginning during an active run because a new process may sort before the current page.

* **Issued** includes planning, unsuccessful attempts and retries. Every issued attempt is settled, held or uncertain. A settlement can cost zero. Cost is in millionths of a US dollar in the API. Uncertain calls retain their maximum reservation.
* **Expired** records leases encountered by the scheduler's expiry handler. In a connected mission, the first expired lease triggers a pause and unresolved calls retain their reservations. Related attempts invalidated by that pause may also have reached their deadlines.
* **Graded** counts accepted protected evaluation jobs. **Timing records** include closed observations from a model stream or protected test, including planning turns. A recording may be too short to earn any time under the [activity rules](capacity.md).
* One process runs many assignments. Adding processes or dividing work into smaller assignments cannot by itself increase the measured active worker count.

With [separate publication](separate-publication.md), `ensemble fleet` includes `separatePublisher` and reports recent publisher capacity separately under `publisherSlots`. Zero slots may be omitted. `exclusiveSlots` then counts the dedicated task slots. Each sample has a `processRole` of `tasks` or `publisher`, omitted on combined pools. A missing publisher report means its status is unknown. A recent sample may still belong to a retiring process.

## Identity and failover

The runtime creates an ID at store startup and derives a distinct process ID for each customer and workspace. A process using a [dedicated login](database-identity.md) also has a pool ID that the operator can match to `ensemble db-access show LOGIN`. A restart changes the process ID. Replacing the database grant also changes the pool ID. `shared` identifies the broad runtime role. `legacy` means earlier records contain no process attribution.

The [database migration](../internal/core/migrations/032_executor.sql) assigns a random UUID per registered grant. A restrictive insert policy checks the pool ID on new input records against the active database login. PostgreSQL documents [session identity](https://www.postgresql.org/docs/17/functions-info.html), [random UUIDs](https://www.postgresql.org/docs/17/functions-uuid.html) and [restrictive policies](https://www.postgresql.org/docs/17/ddl-rowsecurity.html). The API discloses neither login names nor case records through this route. The runtime can still see the workspaces it serves. Process identity is an application control, with no attestation of the host or protection from a compromised service or database administrator.

At dispatch, heartbeat, report, grade and cost settlement the service checks the execution identity against the issued input record. A different process cannot settle a copied job, even if it has all the same inputs. A late charge can still be recorded by the original process after a pause. The result is discarded. Publication also binds the dispatch to its process. When another worker recovers an unresolved step it must acquire a new read-only reconciliation attempt before contacting the remote service.

After a crash, local unpaid work becomes eligible for reissue at lease expiry. The scheduler generates a new attempt on the same assignment. A delayed result cannot displace the new lease. Paid missions pause for [charge review](connected.md#provider-waits-and-hard-limits). The process ID itself grants no right to resume work.

**Upgrades.** Drain running services before applying the migration and updating all binaries. Prior input records remain readable. A pre-upgrade attempt has no execution identity, so a new worker cannot inherit its authority. Wait for expiry and resolve uncertain charges or writes under the ordinary recovery process.

The [sustained recovery exercise](resilience.md) covers a different failure mode. It withdraws four workers in the middle of a measured half hour and checks the remaining coverage down to individual interval endpoints.

## Repeat the interruption

```sh
make fleet         # 2,048 jobs and 16,384 checks
make fleet-scale   # 35,000 jobs and 280,000 checks
```

These commands use the repository's private socket-only PostgreSQL cluster. The [driver](../scripts/fleet.py) creates a disposable database, synthetic identities and temporary database logins, then starts an API-only service. Three eight-slot worker processes serve the evaluation customer. A separate two-slot process serves the other customer. The test owner opts into [suggestions up to 24 slots](scale-reviews.md) for a new synthetic evaluation. Once all 16 initial slots have leases and the next eight jobs fit, the scheduler requests 24. A separate synthetic owner response approves that step through the actual API in the loopback drill. Hosted deployments require a real human decision.

The lead divides a [waitlist corpus](evaluations.md) into unique jobs. After real checks are underway the test kills one of its processes, verifies that some attempts are still open, retires that login, runs the other customer's onboarding mission and launches a replacement. Remaining processes can claim work at once, subject to the 24-slot limit including unexpired leases. A predeclared 25,000-worker target stays unchanged.

The test compares every interrupted job with its final grade. It requires the same task and pack, a different process, pool and attempt, zero timing credit for the expired attempt and no unresolved reservations. It independently recounts both timing windows and reruns the entire corpus outside the service. Missing or switched grades fail replay. The evidence files stay under `.local/corpus-*/` without credentials.

One small local run completed 2,103 assignments, including 55 planners. Eight interrupted jobs moved to different processes. Both passes agreed on all 16,384 checks. The second customer delivered in 1.535 seconds including CLI polling. Whole-mission overlap peaked at 15 over 31.073 seconds. The minimum was zero. This exercises process loss on one machine. A host failure, regional outage and production capacity remain separate validation requirements.

## Full interruption drill

In [one recorded run](results/fleet.json), 35,000 distinct waitlist jobs and 903 planning assignments settled in 36,811 attempts. The worker we stopped had returned three grades and still held five attempts. All five jobs finished on different processes under new grants. The second customer delivered in 0.777 seconds including CLI polling. An independent replay agreed with every grade across 280,000 invitation checks. The recorded run interrupted as soon as all three processes contributed. To make the test more repeatable on slower machines, the current driver also waits for 80 completed jobs across the pool.

| Window | Seconds | Jobs with timed work in window | Mean active | Peak | Minimum |
| --- | ---: | ---: | ---: | ---: | ---: |
| Whole run | 223.253 | 34,999 | 6.066 | 20 | 0 |
| Predeclared | 1,800 | 34,195 | 0.738 | 20 | 0 |

One accepted job earned no timing credit. Another 804 intervals were outside the declared window starting ten seconds after launch. **The run never reached 25,000 simultaneous active workers.** The 24-slot cap was deliberately small. The purpose was to check correctness across a crash and measure how much work overlapped on one machine.

During this run a separate local client made 50 pairs of reads about 2.5 seconds apart, from 7,033 through 27,796 completed jobs. On the same connection it read process totals for the active mission, then the second customer's overview. Median, p95 and maximum were 115.405, 229.579 and 231.670 ms for process totals and 1.175, 8.587 and 18.330 ms for the other customer's overview. These are exploratory timings, with exclusive quantiles and no network between hosts. Run `python3 scripts/fleet.py` without flags to check the published aggregates and recompute those statistics. Replaying individual grades requires a fresh run or the original full local trace.
