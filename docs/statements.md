# Compare a mission with provider statements

Use this check for the first funded trial. Give each participating provider account a reporting scope that isolates this mission for the entire reporting period. Record the approved models, rates, billing pools and any unrelated use before starting. Include retries and abandoned revisions. If other traffic cannot be separated, keep the comparison open.

A workspace administrator can open **Mission information → View ledger → Review model accounts** for a connected mission or an evaluation with account readers. The summary appears on demand. Check the mission and workspace before copying identifiers. A [paired read-only terminal](terminal.md) with the same role can save the report.

```sh
umask 077
ensemble usage "$MISSION" >ledger.json
jq '{scope, mission, state, comparable, ledgerSHA256, accounts}' ledger.json
```

The server reads the mission and every expense in one repeatable-read transaction. Each `account` combines all models and roles drawing on that provider pool, including prior keys. It is the lowercase SHA-256 of the UTF-8 bytes of `ensemble-account-v1`, a zero byte, provider, a zero byte and the configured `accountId`. This stable identifier can link usage across runs. Keep it private alongside the configuration. The route review uses temporary [pool numbers](model-check.md) instead.

- **Receipts** count metered responses, including a failed action when usage was returned. Token counts follow the [gateway](../internal/providers/gateway.go). Review the first and last reservation times in UTC. Responses can arrive later. Allow the provider to finish reporting.
- **Charged** uses the configured price ceiling and rounds up each request to a whole millionth of a US dollar. Caching, discounts, rates and rounding can produce differences. Investigate any extra charge, including a premium the ceiling missed.
- **Zero usage** counts settled paid-route attempts with neither tokens nor charge. An example is a rejected request before inference. The separate `unpricedAttempts` count covers other work such as the local checker.
- **Held and unknown** both contribute to reserved funds. **Unverified** includes manually accepted maximums. Their amounts contribute to spent funds. The response omits provider references, operator notes, keys, prompts and code.

If you have one response object ID, [trace it across mission attempts](model-response.md). The lookup can show repeated matches in different missions in this workspace.

## Independent comparison

Obtain the usage and monetary totals separately from the authorized account operator. [OpenAI's reporting example](https://developers.openai.com/cookbook/examples/completions_usage_api) distinguishes project activity from charges and credits. [Anthropic's analytics documentation](https://platform.claude.com/docs/en/manage-claude/usage-cost-analytics-api) describes usage and cost dimensions. Never put organization reporting credentials in Ensemble.

Keep the original records and the chosen filters. Normalize the input and output token totals for each account, including cache reads exactly once. Use gross USD inference charges before credits, taxes or infrastructure. Convert exactly to integer millionths for the full account total. Document any rounding. If the records cannot support a comparison, leave the discrepancy unresolved. Do not copy the ledger's amounts into the statement.

Put the mission ID and current ledger digest beside those independently obtained numbers. Use one row per account in any order. Replace all identifiers and numbers in this illustrative file.

```json
{
  "mission": "mission_example",
  "ledgerSHA256": "<digest from the review>",
  "currency": "USD",
  "accounts": [
    {"provider": "openai", "account": "<first account hash>", "input": 800, "output": 30, "micros": 890},
    {"provider": "anthropic", "account": "<second account hash>", "input": 800, "output": 30, "micros": 1780}
  ]
}
```

```sh
ensemble usage "$MISSION" --statement statement.json >comparison.json
```

The CLI sends only an authenticated GET to the configured Ensemble service. The statement stays on the operator's machine. The CLI rereads the ledger, checks the digest and rejects missing, extra or duplicated accounts, partial rows and stale statements. A valid comparison requires a stopped mission, at least one receipt per account and no unsettled charges, unverified charges or repeated receipt references. An accepted maximum still prevents a match even after it releases a reservation.

| Result | Interpretation |
| --- | --- |
| `none` | Read only. No statement supplied. |
| `equal` | Each account's input, output and USD amount match. Preserve both digests. |
| `different` | The report gives signed differences per account in `statementMinusLedger`. Positive means the provider statement is higher. The CLI exits unsuccessfully. |

An invalid or incomplete comparison also exits unsuccessfully and produces no comparison report. Do not pipe the command through a formatter that can mask its exit code. Compare again after any resumption. Totals alone cannot prove invoice authenticity, individual request attribution or the absence of other charges. The operation has no authority to settle a hold, return budget or restart work. Use the separate [reservation review](recall.md) when necessary.

## Rehearse locally

With the development build ready, run `make hosted-selection` and `go test ./cmd/ensemble -run '^TestAccountStatement$'`. The first test uses simulated provider transports and two configured accounts. Their two responses total 2,670 millionths of a dollar. The CLI test independently exercises equality, token drift, offsetting cost errors, invalid rows, stale digests and the absence of any request body. These are synthetic checks without a provider bill.

For a large ledger run `make expense-drill`. On 31 December 2026 two reads of 35,000 synthetic settled receipts split evenly between two accounts returned the same digest. The local database reads and summaries took 186 and 196 ms. Each response occupied 1,094 JSON bytes before HTTP framing. The test also exercised grouped review of 35,000 different unresolved holds. These are measurements of bookkeeping, with no active model jobs in the fixture.
