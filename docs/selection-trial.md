# Selecting an approved evaluation

## Independent shop exercise

Recorded 31 December 2026 before running the new catalog through the model. This is a local development experiment with synthetic shop policies. A single author wrote the protocol and the rules. There is no independent customer endorsement or broad accuracy claim.

| Frozen input | SHA-256 |
| --- | --- |
| [Lead request and response format](../internal/providers/evaluation_choice.go) | `3112c6c4416c3386f333604e72b501f3b7a7b3fbd20363588a2a658345510dcc` |
| [Five rules, examples, goals, expected decisions and orders](../scripts/selection_shop.py) | `3dfb233ca6501d25a8005e0de6ac21eb1f16df353d41cb03f48e56b8e52d46c2` |
| [Trial driver](../scripts/selection_trial.py) | `d69b83742b0a365e9a7f4d16bf83bdc2c96e66daa8f398e02fc92f99912bc0f3` |

Use `make pilot-selection-shop` once on a supported Mac with the pinned Qwen3 4B model. Start from a fresh demo database. The administrator explicitly includes each synthetic public summary. Run 14 new requests, first in the supplied order, then with each rule at a different position. Every selection authorizes two individual jobs and 20 examples. The three onboarding checks used while developing the prompt are absent.

Report all 28 decisions. A correct decision identifies the expected package or declines a request without a matching evaluation. Separately count mistaken launches on eight out-of-scope requests, mistaken declines on twenty covered requests, wrong-package selections, and goals whose choice changes with order. Compare matched pairs by package identity. A conservative development gate for using the selector with less supervision requires at least 18 of 20 correct covered decisions, **zero** launches on uncovered requests, and identical decisions for both orders of all 14 requests. Even a pass would only cover this catalog. Failed or ambiguous results stay in the record.

Require a single authorized local inference and immutable authorization receipt per goal, no paid charge, no publication, zero assignments beyond the lead on a refusal, and complete matching independent grade replay otherwise. Any violation invalidates the run. The tool result can be correct even if the package selected was wrong. Counts reflect repeated questions and cannot be treated as independent samples.

### First result

**26 of 28 decisions matched the predeclared expectation. The gate failed.** [Individual results](results/shop-selection-1.json) use zero-based question and catalog indexes. A null result means decline. Across the two orders, all 20 covered goals launched the correct package. Six of eight uncovered requests were declined. The decisions agreed across both orders for each of the 14 goals. Both incorrect launches concerned changing the pickup window and deploying a new policy. The lead ran the existing pickup check, which cannot implement that request. The checker did not edit or deploy anything.

The 28 local calls used 10,606 input and 1,262 output tokens. Each of the 22 selected checks created two analyst jobs. Independent replay reproduced every grade, covering 440 examples across 44 jobs. This audit scores selection and delegation. It does not certify the model's explanations. In one correct selection a public explanation confused opened goods and a sealed item. Verify against the original brief and actual grades.

### Development history

The development exercise used the same four requests twice, with the three alternatives reordered. A numeric response over short labels matched 2 of 8 expectations. Exact names and a per-package description brought that to 5 of 8. Grouping the name and summary and focusing classification on the rule improved this to 8 of 8. Two waitlist selections each created two coordinators and 48 analysts. Across six selections 3,904 cases were graded and replayed, including 60 expected mismatches on the deliberately faulty matrix. The two requests about electricity costs launched no check. These are tuning examples and do not estimate generalization.
