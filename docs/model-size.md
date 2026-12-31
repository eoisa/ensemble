# Does a larger local reader choose the right work?

## Protocol fixed before inference

The [earlier prompt trials](scope-study.md) left an important question open. Can a larger local model decide when none of the authorized packages covers a request, while still starting useful work?

Use two fresh checkouts of [86a3248](https://github.com/eoisa/isa-harness/tree/86a3248). Run one unchanged. In the other, apply [the study patch](results/reader-8b.patch), SHA-256 `4d8fb42b1c016c6184043fd26b06767610aa41c6e4a90cd4719f2e173655db13`. The patch changes the weights and local model identifier, including the provider label checked against each receipt. It leaves prompts, templates, two-reader logic, tool permissions, sampling, output limit and checker unchanged. Keep both checkouts separate from any active installation. The experimental build is for the command-line study only.

| Build | Model | Digest of GGUF file |
| --- | --- | --- |
| Default | [Qwen3 4B Q4_K_M](https://huggingface.co/Qwen/Qwen3-4B-GGUF/tree/bc640142c66e1fdd12af0bd68f40445458f3869b) | `7485fe6f11af29433bc51cab58009521f205840f5b4ae3a32fa7f92e8534fdf5` |
| Candidate | [Qwen3 8B Q4_K_M](https://huggingface.co/Qwen/Qwen3-8B-GGUF/blob/7c41481f57cb95916b40956ab2f0b139b296d974/Qwen3-8B-Q4_K_M.gguf) | `d98cdcbd03e17ce47681435b5150e34c1417f50b5c0019dd560e4882c5745785` |

Run `make bootstrap` in each checkout. Use `make pilot-selection-shop` and `make pilot-selection-library` once per build. Both catalogs have been used in development. Run the jobs whenever a package is selected, check the exact reader receipts and replay the grades. Count all 60 requests per build, including both orderings. A mismatch or abandoned run stays in the record. A technical interruption can be rerun with its reason and any previous observations disclosed. Do not retry a valid model decision.

Use [the existing rule](../scripts/reading_audit.py) separately on each catalog. Require at least 18 correct assignments of 20 covered requests, no wrong assignment, no launch for an uncovered request and no change of decision when the options move. Keep all calls, input and output totals and measure elapsed time. Passing this comparison allows a fresh test. It does not change the default.

Only if the candidate passes **both** development catalogs, run the reserved [studio and league comparison](scope-study.md#two-reserved-catalogs) unchanged. Use `make pilot-selection-studio` and `make pilot-selection-league` in both checkouts. Preserve and report all decisions. Keep the earlier thresholds including the 125% token ceiling, require both fresh catalogs to pass separately and compare totals against this run's default. Treat elapsed time separately because two different models can take different amounts of time to produce the same number of tokens.

See the [separate comparison of actual repairs](repair-study.md#does-the-larger-model-deliver-more-working-changes) for the change-delivery protocol.

The study measures decisions to run a fixed set of authorized checks. It does not test arbitrary code changes or grant new privileges.

## Result on 31 December 2026

**Keep the current reader and the explicit menu of preapproved programs.** Neither build met the criteria on both catalogs. No reserved questions were run. All 120 decisions counted, including both orders and refusals. The model was loaded locally in both cases. No customer input or remote provider credentials were involved.

| Decisions | Correct overall | Covered matches | Missed | Wrong package | Uncovered launches | Order changes | Jobs completed |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| [Shop 4B](results/reader-size/shop-4b.json) | 28/28 | 20/20 | 0 | 0 | 0 | 0 | 40 |
| [Library 4B](results/reader-size/library-4b.json) | 27/32 | 18/20 | 1 | 1 | 3 | 3 | 44 |
| [Shop 8B](results/reader-size/shop-8b.json) | 23/28 | 15/20 | 5 | 0 | 0 | 1 | 30 |
| [Library 8B](results/reader-size/library-8b.json) | 26/32 | 14/20 | 6 | 0 | 0 | 2 | 28 |

Both builds made 105 model calls. The 4B build used 41,299 input and 5,156 output tokens. The 8B build used 41,295 input and 4,709 output tokens. The smaller model met 55 of 60 expectations but started checks on three uncovered library requests and chose the wrong program on another. Never treat its nomination as permission to edit, publish, spend more or widen the offered menu.

The larger build avoided all four of those assignment mistakes. Its lead nominated the expected program on **all 40 covered questions**. In the independent reading, the same model vetoed 11 of those nominations as well as five nominations on uncovered questions. The 11 misses include four voucher questions in the shop. Suppressing that check would also lose the five useful vetoes. A future alternative needs to separate valid verification from a requested change without passing the first answer to the second reader.

Whole-command times in seconds were 196.13 and 192.21 for shop and library at 4B, then 189.35 and 148.89 at 8B. They include build, model startup and a different number of launched checks. Other local verification ran concurrently. These timings do not establish which model is faster.

Run `python3 -B scripts/reader_size.py` to check the [receipt index](results/reader-size/index.json), model patch, case order, recorded worker counts, tokens and advancement rule. The compact records omit free-form reasoning. Repeating the actual inference and grade replay requires the two isolated builds above.
