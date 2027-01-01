# Can equally sized workers survive two simultaneous losses?

A fleet of 20 processes with 1,300 slots apiece would expose as many as 2,600 live assignments to a two-process loss. The [matrix input](matrices.md) can authorize at most 1,000 retries. The [first interruption trial](policy-loss.md) deliberately interrupted two smaller processes. In this experiment **every** task worker process has the same 500-slot limit.

## Protocol

This is a new protocol. Keep the results of every earlier trial under its original criteria. Use the same on-device lead, two choices of program, owner approval at each scale band, one host and synthetic workspace fixtures as the first interruption trial. Admit only the intended private-thread policy. The lead makes the selection. The assignment workers run the checker.

| Setting | Rehearsal | Half hour |
| --- | ---: | ---: |
| Positions on each clock axis | 432 | 912 |
| Distinct access decisions | 5,159,780,352 | 48,547,233,792 |
| Jobs | 35,000 | 35,000 |
| Maximum seconds per job | 900 | 3,600 |
| Start after mission creation | 150 s | 150 s |
| Measurement duration | 60 s | 1,800 s |
| Interrupt after creation | 165 s | 300 s |
| Required minimum active | 25,000 | 25,000 |

* Use 54 processes with distinct identities and one checker thread each. The 27,000 slots leave 8,000 more jobs to take up capacity as the first ones finish. Two stopped processes leave 26,000 slots before replacements. This arithmetic gives no activity credit.
* Stop the first two task worker children inside the declared interval. Require 500 live, unexpired assignments on each and signals less than one second apart. Save the original attempts, task IDs, ranges, deadlines, progress, process ledger, signal times and retirement receipts. Retire both identities before starting replacements.
* The original protocol required zero grades on the two stopped processes. Here a stopped process may already have returned **other, completed jobs**. Save each such job at interruption, join it to its single accepted attempt and require a return by the first signal. Require exact agreement with both process totals and no overlap with the 1,000 interrupted assignments.
* Verify every interrupted attempt expired before a different process took exactly its job. Do not count the discarded progress. Allow exactly 1,000 reassignments and no other retries. Require complete settlement, matching job totals and independent replay of every assignment. A missing grade or failed replay invalidates the activity claim.
* Retain the original 500 ms progress limit and the complete fixed window, including interruption and recovery. Report startup and drain separately. A gap at any instant misses the minimum. The active count measures time-shared jobs in verified tool execution. It does not imply a dedicated core, a model request or a production service per job.
* Score the staff warning separately using the [same two snapshots](policy-loss.md#timing-the-warning). The view shows up to 32 individual pools. Require the unnamed remainder to reconcile with the mission totals. Only an individually identified pool can earn a warning.
* Check the other workspace on this host during recovery. For the half-hour run add the three scheduled follow-ups. Score each sample against both read limits, 1.2 times baseline and 100 ms at the 95th percentile. The pause command must finish within two seconds. Report a miss independently of the activity target.

## Run locally

Prepare the [on-device lead](model-lead.md) first. Use an otherwise idle development host and a disposable database. Budget substantial CPU, memory, process and database capacity. These commands start synthetic work, interrupt two children of this run and perform offline verification. They do not connect to a customer's cluster, GitHub or model account.

```sh
make policy-loss-uniform
make policy-loss-uniform-window
```

The [runner and verifier](../scripts/loss_trial.py) share named profiles. The rehearsal can expose process, database and recovery limits before a long run. Even a successful rehearsal cannot establish sustained half-hour capacity.

## First rehearsal on 1 January 2027

At [43c39d4](https://github.com/eoisa/isa-harness/tree/43c39d4), the on-device lead selected the private-read check. All 27,000 slots were leased 75.436 seconds after the mission started. We signaled the first two 500-slot workers at +165.011 seconds, 0.135 ms apart. Both held 500 unexpired grants. One process had a positive provisional count for every grant. The other had 468 positive counts and **32 zeroes**. The first evidence check stopped the rehearsal before replacement. The 66,141,760 reported provisional checks earn no credit. There is no activity measurement for this run.

`make policy-audit` rechecks the [saved interruption](results/private-read-uniform-gap.json.gz) against the original profile. It cannot say whether the 32 had recently started. Each stored expiry can move at renewal and we did not save the original grant times. On subsequent runs we also retain those times. The worker [samples progress](../internal/execution/engine.go) at each renewal, normally every ten seconds. An assignment granted less than ten seconds before interruption may have had no renewal yet. A grant time alone does not establish that work began. The positive-count requirement applies at every age.
