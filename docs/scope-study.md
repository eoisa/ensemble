# Which requests should start a check?

On 31 December 2026, eight changes to the on-device selection prompts produced **no replacement for the existing behavior**. Some reduced erroneous launches. None qualified across both familiar catalogs. Keep [selection](choose-evaluation.md) optional and bound every offered package individually. When the exact rule matters, name the approved corpus directly.

A request such as “Check whether two people can reserve the same room at the same time” needs a test for overlapping reservations. A limit on the length of a reservation cannot answer it. Both readers sometimes picked the length rule. Requiring agreement cannot prevent a shared mistake.

## Development exercise

The [earlier study](selection-trial.md) exposed order changes and false matches. Here we used the same synthetic questions to develop and compare options. Each run used the actual local Qwen3 4B model, the pilot service, two package orders and real two-job evaluations on agreement. The reviewer did not receive the lead's answer. We examined results between runs, used them to design later prompts and chose which changes to try in the shop. This is calibration. It cannot establish performance on new customers.

The decision rule requires at least 18 correct launches on 20 covered requests, zero wrong packages on those requests, zero launches on uncovered requests and identical final choices in both orders, separately on each catalog. A refusal on an uncovered request counts as correct. A change counts a question whose final choice differed across orders. All 340 decisions below used permitted test programs. The wrong-package count on covered requests was zero in every row. An unnecessary check can still consume resources and answer a different question.

| Trial | Catalog | Correct | Covered matches | Uncovered launches | Changes | Calls | Input tokens | Output tokens |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| [A](results/reader-A.patch) | Library | 25/32 | 17 | 4 | 1 | 55 | 23,214 | 3,190 |
| [B](results/reader-B.patch) | Library | 18/32 | 7 | 1 | 2 | 54 | 22,280 | 2,286 |
| [C](results/reader-C.patch) | Library | 28/32 | 17 | 1 | 2 | 54 | 22,236 | 2,726 |
| [D](results/reader-D.patch) | Library | 26/32 | 14 | 0 | 0 | 54 | 22,192 | 2,448 |
| [E](results/reader-E.patch) | Library | 26/32 | 16 | 2 | 0 | 54 | 22,390 | 2,518 |
| [F](results/reader-F.patch) | Library | 30/32 | 18 | 0 | 0 | 54 | 19,090 | 2,806 |
| F | Shop | 20/28 | 12 | 0 | 0 | 50 | 17,412 | 2,760 |
| [G](results/reader-G.patch) | Library | 30/32 | 19 | 1 | 2 | 54 | 22,368 | 2,447 |
| G | Shop | 26/28 | 20 | 2 | 0 | 50 | 20,624 | 2,345 |
| [H](results/reader-H.patch) | Library | 30/32 | 20 | 2 | 0 | 54 | 19,288 | 2,890 |
| H | Shop | 24/28 | 18 | 2 | 0 | 50 | 17,566 | 2,858 |

A reversed the menu for the reviewer. B through H used a first reader that distinguished an action, a missing test and an existing test. B used a three-way reviewer, C a binary reviewer. D and E ordered the reviewer's options by name. F used letters in description order, G retained the original reviewer and H used the names as keys to descriptions.

F was the only change to meet the library criterion. In the shop its reviewer vetoed ten nominations including eight valid ones. Some explanations described the expected rule while selecting a letter for another one. H matched every covered library question, but accepted the double-booking question in both orders. Stable answers alone are insufficient evidence of coverage. We stopped without using fresh model comparisons. Customer account routing and launch permissions are unchanged.

## Inspect the evidence

Run `python3 -B scripts/reading_audit.py` to check the [file digests](results/reading-calibration/index.json), compare each decision with its original task and recount calls, costs in tokens, refusals, changes, dissent and worker counts. The [records](results/reading-calibration) store choices and counts, without model transcripts. The script checks the reported data. It cannot establish that a specific device generated them.

For a new local trial use an isolated checkout of [the baseline](https://github.com/eoisa/isa-harness/tree/9a8b636). Apply one of the source patches above with `git apply`, then run `make pilot-selection-library` or `make pilot-selection-shop` on [supported hardware](on-device.md). These patches change the device contract for an experiment. They have no release approval.

The [model size trial](model-size.md) keeps the selection algorithm fixed and changes only the reader weights and associated identity.

## Two reserved catalogs

[Studio and league](../scripts/selection_catalogs.py) each have five executable rules, ten covered requests and six outside requests in two orders. The author of the test knows these examples. No reader ran them in this study. `make selection-preflight` graded each of the 20 jobs through the local checker and matched all 200 expected answers. That tests the rule programs, separate from choosing the right rule for a question.

Before running either `make pilot-selection-studio` or `make pilot-selection-league`, freeze the code and method for a viable alternative. Keep all 64 choices per build, including refusals. Compare with the existing readers on exactly the same examples. Require both calibration catalogs and both fresh catalogs to pass separately. Also require more overall correct decisions on the fresh pair, at least as many correct covered decisions and no more than 125% of baseline input plus output tokens. Any future comparison on these examples after inspecting reader outcomes belongs in the development record.
