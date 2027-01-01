# Trace a model response to a worker

A workspace administrator with one metered output ID can find its recorded cost, mission revision and delegation chain. Use the ID of an [OpenAI response](https://developers.openai.com/api/reference/resources/responses/methods/retrieve) or [Anthropic message](https://platform.claude.com/docs/en/api/messages/create). An HTTP request header, account name, API key, invoice number or provider request digest cannot substitute for this ID.

## In the console

Open **Browse mission history → Trace a model response**. Choose the provider and paste the ID. The browser clears the field when you submit it and sends only the provider name and ID digest. Expand the details to check the account and attempt. Inspect the inputs or follow the mission link to review the resulting work.

## Look up an ID

From a linked administrator's terminal, pass one identifier on standard input. For example, read it from a private file containing just the ID. Keep results private.

```sh
umask 077
ensemble model-response openai - < response-id.txt > match.json
jq '{multiple,more,matches}' match.json
```

For the Messages adapter, replace `openai` with `anthropic`. The CLI hashes the case-sensitive identifier before contacting Ensemble. It never fetches a stored provider response. The identifier must pass the same ID format the gateway accepts.

1. Check the workspace, owner, revision and model on each match. Follow `chain` from the lead through any coordinators to the assignment. The attempt identifies a particular execution, even if a task later retried.
2. Use `ensemble inputs ATTEMPT` to check the recorded [inputs](incident-trace.md). A `requestSHA256` identifies the serialized model request if recorded. The `responseSHA256` identifies the response object ID. Neither is a digest of returned text.
3. Compare the charged amount and reservation with [mission account totals](statements.md). An expired attempt can still incur a charge. An accepted model response can still lead to an unsuccessful task or a rejected edit.
4. If `multiple` is true, examine all listed attempts before reconciling. When `more` is true, the result is limited to 20 of at least 21 matches in attempt ID order. A repeated ID may warrant investigation. It does not prove duplicate billing and never adjusts a charge.

The lookup is confined to the current workspace and provider. Local work, zero-token rejections, unresolved reservations and manual estimates do not have a metered response here. Source restrictions still apply. A miss cannot establish that the account was never charged.

## API and deployment

POST `/v1/workspaces/{space}/model-response` with only `provider` and `responseSHA256`, using the lowercase SHA-256 of the UTF-8 bytes of the ID without a trailing line ending. The handler rejects query parameters. Responses exclude source text, goals, provider keys, model output and the raw reference. The digest remains a sensitive correlation value. Keep request bodies and authentication out of gateway logs.

[Migration 063](../internal/core/migrations/063_response_lookup.sql) adds a [stored generated column](https://www.postgresql.org/docs/17/ddl-generated-columns.html) to the expense ledger, using [SHA-256](https://www.postgresql.org/docs/17/functions-binarystring.html) on eligible ASCII references and a partial [index](https://www.postgresql.org/docs/17/sql-createindex.html). Schedule a maintenance window and rehearse a populated upgrade with sufficient disk space for the table rewrite and indexes. Existing [row-level policies](https://www.postgresql.org/docs/17/ddl-rowsecurity.html) still apply. No extension or new runtime privilege is required.

## Verification

* `make expense-drill` includes a targeted lookup in 35,000 synthetic expense rows. On PostgreSQL 17.12 the measured plan matched one row and reported five shared block visits. That count covers the initial expense lookup, excluding the follow-up checks and delegation history. It is not a forecast of customer latency.
* The populated upgrade in `make scale` creates duplicate identifiers in two workspaces before applying migration 063. Under the runtime login the active workspace can find its own settled receipt. Free work, local work and a manual note containing a backslash have no searchable response digest.
* `make hosted` checks the HTTPS route with simulated responses, including an attempt by a second authenticated customer. The [browser test](../web/tests/response-lookup.spec.ts) checks that the raw ID stays in the browser and that a response for a different scope does not render.
