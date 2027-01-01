# Comparing measured rates

Give Ensemble a workspace-approved CSV of disjoint sample counts and declare the numerator, denominator and grouping columns. The import service calculates the rates before a worker runs. An agent can choose an interpretation, suggest a test or question the data. Its opinion cannot change the measured record.

## Try it locally

The [worked example](../examples/measurements.json) compares first project creation in the first 24 hours. Choose **Workspace → Import JSON snapshot**, review the selected file and click **Import to workspace**. You can also [prepare a Git snapshot](intake.md) with the same aggregate data. On the mission page choose **Practice run → Product source → First project by channel**, then **Compare rates** and the send button. Inspect the two measurement tables under **Evidence**. You can also use the CLI.

```sh
ensemble import examples/measurements.json
# Use the id in the receipt.
ENSEMBLE_SNAPSHOT=SOURCE_ID ensemble run "Compare rates across the measured groups."
ensemble ask MISSION_ID "What are the measured rates?"
```

| Channel | First period | Last period | Both periods pooled |
| --- | ---: | ---: | ---: |
| Search | 8/10 | 36/90 | 44/100 = 44.00% |
| Partners | 63/90 | 4/10 | 67/100 = 67.00% |
| Direct | 26/40 | 32/60 | 58/100 = 58.00% |

Partners has the highest pooled completion rate. Direct leads in the last period alone at 53.33%. The two periods for Search contain very different numbers of starters. Averaging the two percentages equally would report 60% instead of 44%.

The deterministic policy creates one analysis assignment per measure, checks that the returned groups and counts match every recorded input, then reports high and low groups. A single group has no comparison. Ties are preserved. The workspace evidence shows the exact scope, records selected, denominators, ranking and digest of the submitted CSV string. Questions about the rates link to the current revision’s evidence. Ask “Which is the lowest?” or “Which is highest?” for a comparison of both ends of each distribution. The answer uses exact ranks even if the displayed percentages look equal.

## Import contract

Use the usual `POST /v1/workspaces/{space}/snapshots` body and add an optional `measurements` array. An administrator with a current login can supply up to four entries. Their names must be distinct. Each entry contains the following fields.

| Field | Meaning |
| --- | --- |
| `name` | Short name for the rate |
| `csv` | UTF-8 count table up to 256 KiB with a header and 3 to 16 distinct columns |
| `group` | Column of cohort labels |
| `successes` | Unsigned whole number of observed outcomes |
| `trials` | Positive whole number of eligible observations |
| `filter` | Optional exact equality test, such as `{"column":"period","equals":"late"}` |

Use different columns for each input. A name, header, filter value or group label has up to 48 UTF-8 bytes. Use letters, numbers, underscores, dots, spaces, slashes or hyphens. Begin with a letter, number or underscore. Column selection and filtering are case-sensitive. CSV blank lines are ignored. Invalid counts, incomplete quotes, ambiguous headers or a missing selected population reject the submission. Rows outside the filter are checked too. A numerator may never exceed its denominator. At most 12 selected groups and 9,000,000,000,000,000 cumulative trials per group are supported. The overall request cap is 4 MiB including escaped text.

The [calculator](../internal/project/measurements.go) adds successes and trials within each selected group, compares fractions exactly by cross multiplication and rounds percentages half-up to two decimal places. Two distinct rates may display the same percentage. Equal exact fractions share a rank. The service cannot check that populations are disjoint, that counts came from a representative sample or that the outcome was caused by the proposed change.

## Data handling

Submit **aggregate counts only**. Never upload event-level personal data. Group labels, counts, small cells, filter values and input digests can be sensitive. Apply the workspace’s privacy policy before submission. The demo is for synthetic material only.

The server receives the CSV over the snapshot import request. It stores a command digest, aggregated baselines and source metadata. The retained measurement has no raw CSV field. Configure proxies and telemetry to discard request bodies. Do not copy the same rows into `files` or `brief`. Those are ordinary source and context fields, which are retained and may be sent to model providers.

Measurement inputs are separate from repository files. A checked change cannot edit the metric, put its CSV into source control through the import path or modify the historical result. A new measurement needs a new import. Approved workspace members and authorized agents can see the aggregate results. A model could refer to them in prose or a proposed change, so use only output that is cleared for every configured destination.

The server attaches new evidence records to each mission revision and records their IDs on eligible attempts. Measurements remain available to a lead after the latest 32 ordinary artifacts fill up. For a complete server measurement, a local or connected model also receives the [highest and lowest groups](comparison.md#follow-up-with-explicit-extremes) when space permits. The summary preserves ties and never replaces an original table. If space is tight, the service drops that extra line first. A connected model can retrieve a complete table by ID when a small context cannot fit it. Independent reviewers and protected verifiers receive no peer results or workspace measurements. The device report separates measurements from generated interpretations. Inspect [the chosen table and proposed check](recommendations.md) in the result and confirm it covers the requested period.

## Sources behind a local report

The service links only complete observations and workspace tables in the reporting lead’s final approved request. A source may appear among team records, in a separate list of verified measurements, or in the fixed two-record invitation exercise. For the exercise, the adapter checks the whole question and choice list before assigning each of the two facts to its original source. For local tables, the first issued record with each title owns that title. A clipped body, a copied finding and an identically titled later observation receive no credit.

`ensemble inputs ATTEMPT_ID` shows `request.observations` for local observations and `request.measurements` for structured tables. Both identify the artifact, unescaped UTF-8 byte count and SHA-256 digest. The body excludes the title. A ranked measurement includes its one-line summary. A sample from untrusted product code remains a sample even if all its bytes match.

A proposed check requires its own cited observation. The service fixes the list of choices before filtering by the final request. If the first of two tables drops out, `rate_1` becomes unavailable and `rate_2` still means the second table. A source excerpt alone can support a free-form interpretation. The service identifies the exact byte range and rejects a measurement choice based on the omitted table. Approved analysis results have their own receipts. A report lacking any of these inputs must obtain a source or stop.

Run `make pilot-reports` and `make pilot-rates` on a supported device. The trials compare the bytes in the delivered report with the receipts in the last request. The [lead’s working assumption](assumptions.md#compare-the-observations) has a separate source list for the planning turn.

## Sources behind a connected report

For a connected mission that ends with a report, the service checks the last approved model request. The lead must have received at least one complete server-created table or a nonempty excerpt of a supplied source file. Having permission to read the source, seeing an ID, getting a partial table or mentioning a value in a previous turn cannot satisfy that check. The lead can ask for the relevant file or the measurement by ID and retry within the normal limits.

The result starts with the complete measurement tables supplied to that request and links to their records. Server-calculated rankings accompany the tables. Any cited file ranges use zero-based offsets into the original UTF-8 bytes. The lead's interpretation appears separately. These checks establish what material was in the authorized input. They cannot establish that the model understood it, that a selected excerpt was sufficient, or that its conclusions are true.

An authorized reviewer can open **Inspect inputs** or run `ensemble inputs ATTEMPT_ID`. Each `request.measurements` entry has an artifact ID, byte count and SHA-256 digest of the displayed table. `ranked` means the request also included the server's ranking summary. `turn` records the retrieval turn for an explicit complete evidence read. A missing or null list means that the adapter supplied no measurement trace. An empty list means no complete table matched. The on-device recommendation exercise has its own [evidence rules](recommendations.md).
