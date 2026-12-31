# Does a stalled builder have a working choice?

## Which options were missing?

In the [matched 4B run](repair-study.md#model-size-result) the team completed 27 of 32 requests. To separate a missing fix from a bad choice, we froze one retry state for each of those same requests. Each builder had read the file, had two rejected attempts, and had no earlier patch or verdict. The [menu generator](../internal/providers/menu_audit_test.go) received only the public code, brief, target and permission to pair statements. After generation a [separate script](../scripts/menu_audit.py) checked every single option and every pair allowed by the file grant against both suites.

The 90 single edits and 39 pairs covered 6,991 protected and 6,863 reserve examples in total. **28 of 32 menus offered a working fix.** Thirteen needed a pair. No candidate passed its protected cases and failed on the reserve. Here are all five requests the 4B team stopped on.

| Request | Single edits | Permitted pairs | Working option in this state |
| --- | ---: | ---: | --- |
| `carry` | 2 | 0 | None |
| `rooms` | 2 | 1 | None |
| `kitrate` | 5 | 4 | Edits 3 and 5 together |
| `rotation` | 3 | 2 | None |
| `module` | 4 | 4 | None |

The menu is a diagnostic. In an actual mission, a different history can produce different suggestions, the model can propose a direct edit and a lead can stop before requesting any proposals. In particular, the `kitrate` lead reported a safety concern. Menu availability does not establish that the builder saw or rejected that pair.

Run `make menu-audit` from [the earlier checkout](https://github.com/eoisa/isa-harness/tree/1dc9c9c) with Go, Python and the WASI checker prerequisites. The score sheet in `.local/menu-trial.json` contains only option indexes, edit hashes and scores. The target checks the SHA-256 digest `d1cb6e93e147cfb00017d4a16afd56f8cbdec47a21d9e5eab366501b1da9f19b`. For a changed menu, `python3 -B scripts/menu_audit.py` reports a new digest without accepting it as the historical result.

## After adopting the brief suggestions

We applied the same diagnostic both to the original 32 products and to the [second set](field-study.md#reserved-results). In each case we generated every proposal before opening the reserve results. The [offline batch command](function-checks.md#recheck-a-local-set-of-patches) reproduced the earlier digest exactly.

| Fixed menu | Single edits | Permitted pairs | Working option | Required a pair | Protected examples | Reserve examples |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Original products, earlier builder | 90 | 39 | 28/32 | 13 | 6,991 | 6,863 |
| Original products, Brief | 95 | 47 | 32/32 | 16 | 7,495 | 7,367 |
| Second set, earlier builder | 75 | 31 | 13/32 | 7 | 6,196 | 6,196 |
| Second set, Brief | 93 | 45 | 27/32 | 14 | 7,492 | 7,492 |

No option that passed the protected examples failed on reserve. The five menus still missing a fix were `reset`, `prioritydesk`, `welcomecredit`, `rescue` and `frame`. Actual missions solved two of those five, `reset` and `welcomecredit`. A menu in one fixed state measures only one possible source of a fix.

Run `make menu-audit` from the current checkout to verify both new score sheets. Their SHA-256 values are pinned in the [Makefile](../Makefile). To check the earlier builder on the second set, use the same script and grading command from this revision with the [Brief patch](results/brief-options.patch) reversed to recover the builder from [1dc9c9c](https://github.com/eoisa/isa-harness/tree/1dc9c9c) in a disposable checkout. Run `python3 -B scripts/menu_audit.py --batch --fieldwork --expected 73e9698414b54b40224f10de539a64c17fb6600fb1b207c8f091dc4250609d8e` after building the checker and putting `isa` on the path.
