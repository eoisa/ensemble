# Testing a second workspace on a separate host

Does a second customer stay responsive when the large policy run has its own machine? The [shared API and database](peer-latency.md) remain part of the test. A second copy of the peer exercise runs on a separate host. The comparison measures the value of independent placement for latency-sensitive customers. A good result on a separate host cannot clear a failure on the shared database.

The two programs have no route to one another. Each uses a disposable, socket-only PostgreSQL cluster and loopback HTTP. Each peer starts a synthetic Juniper mission, waits for delivery, reads it 1,000 times, pauses and resumes a different live mission, repeats the reads and checks for publication receipts. These are simulated publications. The half-hour profile repeats the 1,000 reads at minutes 10, 20 and 29. No customer accounts, paid models, repository tokens or live GitHub App writes are involved.

## Schedule and evidence

Both operators receive the same profile and UTC second before either test. A missed start fails the comparison. The observer never receives a primary credential, endpoint or mission identifier.

| Profile | Primary workload | Ramp | Measurement |
| --- | --- | ---: | ---: |
| `reserve` | 27,000 jobs, 26,000 slots, 4,607,442,944 cases | 120 s | 60 s |
| `window` | 30,000 jobs, 28,000 slots, 48,547,233,792 cases | 150 s | 1,800 s |

- The observer finishes its baseline at least ten seconds before the planned launch. The primary finishes its own baseline before starting a mission. It must issue within four seconds of the specified second. No running tool is made to wait for an observer.
- The separate peer starts its pause exercise 15 seconds into the scheduled window. It records all 1,000 latencies, including authentication and HTTP, for each sample group. Each p95 must be at most 100 ms and at most 1.2 times that peer's baseline. The pause command must succeed within two seconds. A missing return, new bill or unconfirmed effect fails the stop check.
- With `--github-clock` the test operator makes two unauthenticated HTTPS HEAD requests to the public repository metadata endpoint at `api.github.com`, one before and one after. It compares each HTTP Date with local timestamps around the request, allowing the full round trip and one second of header precision. Each endpoint must be consistent within three seconds. Wall time and monotonic elapsed time may differ by at most half a second on either host. Six seconds are discarded at each overlap boundary. This screens gross clock disagreement. It cannot certify time between samples, host independence or a trusted clock source.
- The timestamp and original measurement are matched against the completed primary mission after independent replay. The target is 25,000 qualified workers throughout the window under a 500 ms maximum progress gap. Recount the full trace with `make policy-audit` for retained runs. The observer can finish even if the primary fails. Its output alone establishes no overlap.
- Record every attempt. Keep the primary result, its shared customer and the separate customer as three separate conclusions. The clock check affects only the second host comparison. It never grants activity credit.

## Run the comparison

Use two disposable workspaces on separate machines with the same clean source revision. Follow the [local toolchain instructions](../README.md#run-locally). The full primary run and replay are CPU intensive. This is an opt-in test that uses synthetic product data. Use the same literal value of `slot` on both hosts. The start must be less than 15 minutes away and allow time for both baselines.

```sh
slot="reserve/$(( $(date +%s) + 360 ))"
printf '%s\n' "$slot"
```

On the second host, build and start the observer. Use an unused output directory for each attempt.

```sh
go build -trimpath -o .local/bin/isa ./cmd/isa
python3 -B scripts/paired_hosts.py observe "$slot" .local/second --github-clock
```

For the public project, an operator may instead start the second host test manually on the [standard Ubuntu runner](https://docs.github.com/en/actions/reference/runners/github-hosted-runners#standard-github-hosted-runners-for-public-repositories). Check the [billing rules](https://docs.github.com/en/billing/concepts/product-billing/github-actions) for your environment. The manual path in [the test workflow](../.github/workflows/test.yml) is restricted to public repositories on `main`. It runs only the synthetic observer, writes no artifacts or caches, and emits an allowlisted timing record in the public test log. It never runs on a push or pull request. Normal checks are unchanged.

```sh
gh workflow run test.yml --ref main -f slot="$slot"
```

On the primary host, start from the same commit, with the local toolchain on `PATH`.

```sh
export PATH="$PWD/.local/bin:$PATH"
GOMAXPROCS=6 python3 -B scripts/paired_hosts.py primary "$slot" .local/first --github-clock
```

The primary retains a [trial archive](policy-trials.md#recount-the-records) under `.local/first/trial` and records `.local/first/primary.json`. For a manually dispatched observer, take the run ID from the selected test and extract its checked records.

```sh
set -o pipefail
gh run view "$RUN_ID" --log | python3 -B scripts/paired_hosts.py extract .local/peer.json
```

For an observer on a machine you operate, use its `.local/second/peer.json` directly. The next steps check the source digests, mission and plan identities, clock readings, replay totals, raw latencies and stop receipts. A valid measurement can still miss a performance target.

```sh
TRIAL=.local/first/trial/receipt.json
python3 -B scripts/paired_hosts.py combine .local/first/primary.json .local/peer.json "$TRIAL" .local/pair.json.gz
python3 -B scripts/paired_hosts.py verify .local/pair.json.gz "$TRIAL"
```

The code digest covers Go and SQL sources, Go module records, the Makefile and participating scripts. The two binaries can differ by platform. The digest checks consistency and is not an attestation of what ran. Check the source checkout, operator and public test run separately.
