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

Run `make menu-audit` from the frozen version with Go, Python and the WASI checker prerequisites. The score sheet in `.local/menu-trial.json` contains only option indexes, edit hashes and scores. The target checks the SHA-256 digest `d1cb6e93e147cfb00017d4a16afd56f8cbdec47a21d9e5eab366501b1da9f19b`. For a changed menu, `python3 -B scripts/menu_audit.py` reports a new digest without accepting it as the historical result.

[Try the proposed changes](brief-study.md#frozen-proposal-trial) only in the isolated comparison checkout.
