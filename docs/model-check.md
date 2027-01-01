# Review a customer's model routes

A lead and a reviewer can use different providers. A different credential can still draw from the same rate limit. Review one tenant and workspace at a time. This command runs on a trusted operator machine, outside the application pods. It does not open the database or launch a mission.

## Inspect offline

```sh
# Synthetic example. No key needed.
ENSEMBLE_CONFIG=examples/staging/publication/workspace.json ensemble model-check acme/product |
  jq '{mode, reviewSHA256, checks}'
```

This example has five configured roles and two planned lookups. Each check represents one provider, requested model and key fingerprint. Roles sharing all three appear together. A common `pool` number identifies one configured quota within this review. Never add limits across rows in the same pool. Numbers may change between reviews.

For each role verify the request and expected receipt models, input and output limits, and `maxMicros`. The last field is the configured maximum reservation for one inference in millionths of a US dollar. Confirm prices, capacity and account mapping separately with the customer. A successful preview needs no provider credential. It cannot tell whether a key is live.

## Check metadata with the approved credentials

Run `ensemble validate --worker` in the worker environment first. [Configure each credential](connected.md) from the customer's own secret store. Review the offline output and the configuration before authorizing any network contact. The digest binds the service origin, workspace, every configured model role, key reference, fingerprint, account, model, rate and limit. Copy the digest only from that reviewed output.

```sh
export ENSEMBLE_CONFIG=/path/to/reviewed/workspace.json
ensemble model-check acme/product
# Run only after approving the displayed destinations.
ensemble model-check acme/product --contact-models "$REVIEW_SHA256"
```

The operator command validates **all** selected key bindings before its first request, including repeated references. It then makes one authenticated HTTPS GET per planned lookup against a built-in model endpoint. A failed request stops the check. Some earlier providers might already have received their requests. Redirects are refused. Each lookup has a ten-second timeout within a 35-second overall deadline. No automatic inference fallback exists.

Providers see the lookup, model ID, authentication and normal connection metadata. The requests contain no prompts, customer files, role names, issue numbers or forum posts. They can appear in account logs and consume request quota. Output retains model identifiers, local workspace information and policy ceilings. Keep the report private. It omits credentials, their digests, provider account names, environment names and raw response bodies.

| Endpoint | How to read a result |
| --- | --- |
| [OpenAI model](https://developers.openai.com/api/reference/resources/models/methods/retrieve) | Check the returned identifier and any announced shutdown date. The local review rejects a date at or before the current UTC day. `receiptUnresolved: true` means the response repeated the requested identifier while the route expects a different identifier on a usage receipt. |
| [Anthropic model](https://platform.claude.com/docs/en/api/models/retrieve) | Compare the resolved model with every expected receipt, require token limits within the advertised maxima, and inspect [lifecycle status](https://platform.claude.com/docs/en/api/cli/models/list). A retired model fails. A deprecated model needs follow-up even if accessible. Its scheduled date alone does not establish retirement. |

The probe uses the same headers as inference. Use customer keys already scoped to the intended project or workspace. For Anthropic the current integration uses a [workspace-scoped Developer API key](https://platform.claude.com/docs/en/api/overview) via `x-api-key` with version `2026-10-21`. An organization-wide key requiring an extra workspace header or an access token is outside this integration.

## Limits

`mode: metadata` and `checkedAt` confirm a point-in-time catalog read. This does not establish inference access, availability of a required feature, remaining capacity, the billing account, retention terms, current price or an actual receipt model. An inference-only key can lack metadata permission. Diagnose that separately before changing any access. The service continues to check credentials at dispatch, reserve the full ceiling and reconcile the actual usage receipt. A [GitHub destination review](github-check.md) and [mission preview](launch.md) address different questions.

Run `go test ./internal/providers ./cmd/ensemble -run 'TestModel(Review|CheckCLI)'` to repeat the offline tests. They use simulated provider responses. A passing test does not imply live vendor contact.
