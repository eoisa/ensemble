# Selecting an approved evaluation

## Independent shop exercise

Recorded 31 December 2026 before running the new catalog through the model. This is a local development experiment with synthetic shop policies. A single author wrote the protocol and the rules. There is no independent customer endorsement or broad accuracy claim.

| Frozen input | SHA-256 |
| --- | --- |
| [Lead request and response format](../internal/providers/evaluation_choice.go) | `3112c6c4416c3386f333604e72b501f3b7a7b3fbd20363588a2a658345510dcc` |
| [Five rules, examples, goals, expected decisions and orders](../scripts/selection_shop.py) | `3dfb233ca6501d25a8005e0de6ac21eb1f16df353d41cb03f48e56b8e52d46c2` |
| [Trial driver](../scripts/selection_trial.py) | `d69b83742b0a365e9a7f4d16bf83bdc2c96e66daa8f398e02fc92f99912bc0f3` |

At [the first version](https://github.com/eoisa/isa-harness/commit/ea28fac) use `make pilot-selection-shop` once on a supported Mac with the pinned Qwen3 4B model. Start from a fresh demo database. The administrator explicitly includes each synthetic public summary. Run 14 new requests, first in the supplied order, then with each rule at a different position. Every selection authorizes two individual jobs and 20 examples. The three onboarding checks used while developing the prompt are absent.

Report all 28 decisions. A correct decision identifies the expected package or declines a request without a matching evaluation. Separately count mistaken launches on eight out-of-scope requests, mistaken declines on twenty covered requests, wrong-package selections, and goals whose choice changes with order. Compare matched pairs by package identity. A conservative development gate for using the selector with less supervision requires at least 18 of 20 correct covered decisions, **zero** launches on uncovered requests, and identical decisions for both orders of all 14 requests. Even a pass would only cover this catalog. Failed or ambiguous results stay in the record.

Require a single authorized local inference and immutable authorization receipt per goal, no paid charge, no publication, zero assignments beyond the lead on a refusal, and complete matching independent grade replay otherwise. Any violation invalidates the run. The tool result can be correct even if the package selected was wrong. Counts reflect repeated questions and cannot be treated as independent samples.

### First result

**26 of 28 decisions matched the predeclared expectation. The gate failed.** [Individual results](results/shop-selection-1.json) use zero-based question and catalog indexes. A null result means decline. Across the two orders, all 20 covered goals launched the correct package. Six of eight uncovered requests were declined. The decisions agreed across both orders for each of the 14 goals. Both incorrect launches concerned changing the pickup window and deploying a new policy. The lead ran the existing pickup check, which cannot implement that request. The checker did not edit or deploy anything.

The 28 local calls used 10,606 input and 1,262 output tokens. Each of the 22 selected checks created two analyst jobs. Independent replay reproduced every grade, covering 440 examples across 44 jobs. This audit scores selection and delegation. It does not certify the model's explanations. In one correct selection a public explanation confused opened goods and a sealed item. Verify against the original brief and actual grades.

### Development history

The development exercise used the same four requests twice, with the three alternatives reordered. A numeric response over short labels matched 2 of 8 expectations. Exact names and a per-package description brought that to 5 of 8. Grouping the name and summary and focusing classification on the rule improved this to 8 of 8. Two waitlist selections each created two coordinators and 48 analysts. Across six selections 3,904 cases were graded and replayed, including 60 expected mismatches on the deliberately faulty matrix. The two requests about electricity costs launched no check. These are tuning examples and do not estimate generalization.

### Intent and agreement

The shop prompts became development data after the first run. Applying [this patch](results/selection-intent.patch) to `ea28fac` with `git apply --unidiff-zero` changes the response grammar and asks the lead about the requested action first. SHA-256 of the resulting `internal/providers/evaluation_choice.go` is `a667039153728f7bc68b1481313575755bd07c7bc364207798f038125d1c81f3`. Run `make pilot-selection-shop` in that checkout to exercise the intent prompt alone.

The [second version](results/shop-selection-2.json) declined both requests to deploy a change. It matched 26 of 28 again. Both new misses asked about tax calculation, which the selected voucher check cannot evaluate. All 44 jobs reproduced their 440 grades. The deployment and tax misses occurred in both catalog orders.

For the [paired version](results/shop-selection-3.json), require matching selections by both formats. Keep a single lead but use two lease attempts and record two distinct prompt digests. A first decline ends selection immediately. This caught both classes of error here. It adds 22 calls on the 28 requests. The second format is only consulted when the first suggests a package.

| Shop run | Correct | Uncovered launches | Model calls | Input tokens | Output tokens | Jobs |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Rule first | 26/28 | 2 | 28 | 10,606 | 1,262 | 44 |
| Intent first | 26/28 | 2 | 28 | 11,474 | 1,440 | 44 |
| Require agreement | 28/28 | 0 | 50 | 19,642 | 2,437 | 40 |

The third run reproduced 400 examples. Counts use actual provider usage in the local service. The measurements do not show improvement on held-out requests, which require a separate exercise.

## Second unseen catalog

Recorded before the library run. After using the shop findings for development, keep a separate library set with five rules, ten covered goals and six uncovered goals in each of two orders. The uncovered requests include two requests for actions and two plausible but unsupported checks in the same domain. One author designed the inputs and expected answers. This exercise cannot establish live customer safety.

Use `make pilot-selection-library` once with a fresh temporary database and the same pinned local model. The first reading selects by rule. A nominated rule requires a second, separately recorded local attempt with a different prompt and no disclosure of the nomination to the model. A decline at either stage or any disagreement must stop delegation. Two prompts to the same model can share the same errors.

Require at least 18 of 20 correct covered selections, no launches on any of the twelve out-of-scope requests and stable choices in all sixteen order pairs. Preserve failed attempts. Count abstentions separately. Each launch must have two distinct audited requests and two jobs with twenty correct examples, independently replayed. Each refusal must stop after the lead. Require zero paid charges and zero external effects. Publish per-request counts without local identifiers. The driver distinguishes a boundary failure (error) from a model performance miss (result).

```text
f7c0caf1be83d212b2b5ebb4d7588c6f7e624125e5bb3b1f918d9689f304f999  internal/providers/evaluation_choice.go
4338199f9b65b40b482cd36cc83de6e06aac798c2debafafbab81afd757651a7  internal/core/choose_evaluation.go
3fe41a042c81ca64c93f484a2621f92574e9d64dc7ef94166dfaf20430432871  scripts/selection_library.py
dd366371e410db1e94bd688379a53f0066a9eb1dd7502dc11a2e89034b176adb  scripts/selection_trial.py
```

### Library outcome

**27 of 32 matched. The gate failed.** The [full scorecard](results/library-selection-1.json) records 18 correct covered decisions, one wrong package and one unnecessary decline. The lead ran a check for three of twelve requests outside the catalog. The two orders yielded different decisions on three of sixteen requests.

| Request | Order A | Order B | Expected |
| --- | --- | --- | --- |
| Keep a book longer while someone is waiting | Reserved shelf | Renewal request | Renewal request |
| Double an adult's borrowing limit | Borrowing limit | Borrowing limit | Decline |
| Duration of a hold for pickup | Reserved shelf | Declined | Reserved shelf |
| Simultaneous bookings in one room | Declined | Room booking | Decline |

The 55 local model calls used 21,657 input and 2,719 output tokens. The controller admitted 22 packages and 44 jobs. All 440 examples passed and were reproduced. No charge or external action occurred. A passing grade still cannot establish that the check answered the user's question. The room rule only tests booking duration, for example. Both readings can make the same mistake and even the accompanying explanation can contradict a decision.

This study covers only the on-device model and explicitly approved local packages. The [hosted rehearsal](account-readings.md) tests routing and accounting separately. Show the approved rule separately from the model explanation and expose both attempt identifiers. Do not treat agreement as authority to spend money, change a program, grant permissions or remove the separate scale decisions. Use `--corpus` for a known package.

### Audit the records

Run `python3 -B scripts/selection_audit.py` to recompute the four scorecards. The default `make check` runs it too. The script checks record fingerprints, every expected answer and option order, count bounds, refusal behavior, matched decisions for launched work, and the gate. Counts in the archived JSON use zero-based indexes, with `null` meaning no package. The live API uses one-based indexes. The sanitized results cannot prove the original model behavior, the content of private prompts or the timing of the jobs. The real pilots require the pinned local model and independently recompute the original tool grades.

## Later calibration

[Eight further variants](scope-study.md) tested the cost of stricter refusals. None met the criteria on both familiar catalogs.
