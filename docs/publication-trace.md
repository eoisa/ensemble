# Trace a publication link

Who authorized a change and which workers produced and checked it? A workspace administrator or security reviewer can start with one exact link that the publisher recorded. The lookup never opens that link. It returns a snapshot of local records, even if the state on GitHub has since changed.

![A local simulation traces one pull request through its lead, coordinator, builder and independent verifier. The checked examples improved from 22 to 28 of 28.](screenshots/publication-trace.png)

## In the console

1. On the home page choose **Trace a publication link** by the recent missions. Paste a pull request, branch, checks or issue comment link, then choose **Trace link**. For a simulated local change use the `local://` reference in its mission record. The lookup runs only on submission. A draft goal stays in place.
2. Check the owner, revision and mission totals, then check **Matched** on each round. A correction can retain the same pull request. Open **Assignment and receipts** to see the task path, attempt, artifact, execution identity when recorded, and input digest. **Inspect inputs** rechecks access to the original handoff in a fresh request.
3. For an assembled change, compare each component with the combined result. An individually incomplete patch can contribute to a passing submission. Each verifier must have an independent recorded attempt.
4. Choose **Open mission** to see more evidence. Starting from a mission, open **Evidence → Inspect publication record** for its confirmed pull request or another confirmed step.

## From the terminal

Use an authorized administrative or security profile. Read the link directly from a local run without putting it into shell history.

```sh
ensemble status "$mission" | jq -er '
  .effects[] | select(.target == "2-pull-request" and .state == "confirmed") | .reference
' | ensemble delivery - > .local/delivery.json

jq '.rounds[] | {number, matched, candidate: .change.hash, steps}' .local/delivery.json
ensemble inputs "$(jq -er '.rounds[-1].change.patch.attempt' .local/delivery.json)"
```

`ensemble delivery LINK` also accepts a literal link. Use the complete recorded URL including `#issuecomment-…` for issue updates. Remove site navigation suffixes, query parameters and tracking codes. Keep the output private. The CLI shows microdollars. The console converts them to US dollars. Per-attempt amounts are a subset of mission activity. The held and spent amounts are the mission totals at the time of the lookup.

API clients can POST a JSON object with the single field `reference` to `/v1/workspaces/{space}/delivery`. The body keeps copied URLs out of route names and search parameters. This read-only operation creates no work, external requests or idempotency receipts. Disable body logging on the ingress.

To check whether the delivered change still matches its live PR, CI and issue comment, an administrator can [export the record for a read-only comparison](github-audit.md).

## Meaning and limits

- Each round links an accepted publication candidate to its exact verdict. Source and candidate digests describe the reviewed trees. GitHub's head is the commit from publication readback. The two kinds of digest serve different purposes. An issue update belongs only to a round that reached that step.
- A match can appear before the mission is delivered. Read the state of each operation separately. A passing candidate may still fail CI. An unknown publication outcome still needs reconciliation. Local simulation references establish no external action.
- A digest cannot recreate a discarded prompt or prove why a model chose an action. Use [the input record](claims.md#inspecting-a-specific-turn) for the recorded sources and [incident tracing](incident-trace.md) for a reported post.
- The database looks up links in the actor's current customer and workspace, including earlier repair records. It rejects ambiguous matches, mismatched identities and cross-revision joins. It checks the source eligibility of the mission again. An open incident blocking this mission or a withheld revision suppresses the result, including for administrators. The lookup grants no thread access.
- Ordinary members and service accounts cannot use this endpoint. A valid but inaccessible or missing reference gives the same 404. Unsupported links give 400. Raw messages, patch text, file contents, topic names, publication response bodies and credentials stay outside the result. Stored snapshots and copies cannot be recalled after export.

Apply [migration 060](../internal/core/migrations/060_delivery.sql) during a planned upgrade. It adds two indexes to existing workspace records. It creates no new source of truth. Run `make hosted-portfolio` to recheck the link, candidate, provider inputs, separate verification, budget and cross-customer denial through the HTTPS rehearsal. `make e2e` exercises the simulated publication and the mobile layout.
