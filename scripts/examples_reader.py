"""Check the frozen comparison of positive and negative examples."""
from collections import Counter
from hashlib import sha256
import json
import sys

import intent_reader as trial
import sufficient_reader as reference

PATCH = "78ae09b26b8d3ce4e07125ad85ab3b322e83015e9f522b3dd61b2ec02459c659"
HERE = trial.RESULTS / "reader-examples"


def verify_inputs():
    trial.verify_inputs()
    trial.require(sha256((trial.RESULTS / "reader-examples.patch").read_bytes()).hexdigest() == PATCH,
                  "changed demonstrations")


def audit():
    verify_inputs()
    scores, qualified, released = trial.comparison(HERE, "4a6a24d64a74f774425d7f163d9b14f3fc61b5c128c6b943275860fc06b48b0e")
    totals = [sum(scores["candidate", name][key] for name in trial.FAMILIAR)
              for key in ("matched", "uncoveredLaunches", "wrong", "changed")]
    trial.require(not qualified and not released and totals == [50, 10, 0, 0],
                  "changed outcome for the example comparison")
    # Match each request in each order. Include lost valid decisions even
    # when reversing a different error improves the net result.
    reference.audit()
    changes = Counter()
    usage = Counter()
    for catalog in trial.FAMILIAR:
        name = f"{catalog}-candidate.json"
        old = json.loads((trial.RESULTS / "reader-suffices" / name).read_bytes())
        new = json.loads((HERE / name).read_bytes())
        for a, b in zip(old, new, strict=True):
            trial.require(all(a[k] == b[k] for k in ("number", "options", "expected", "proposed")),
                          "different reader observation or first choice")
            for k in ("input", "output", "calls", "workers"):
                usage[k] += b[k]
            if a["chosen"] != b["chosen"]:
                changes[(b["expected"] is not None, b["chosen"] is not None)] += 1
    trial.require(usage["input"] + usage["output"] == 103578 and usage["calls"] == 224
                  and usage["workers"] == 120, "unexpected model or job totals")
    trial.require(changes == {(True, False): 12, (True, True): 6, (False, False): 2},
                  "changed wins or losses against the single-question reader")


if __name__ == "__main__":
    if sys.argv[1:] == ["--inputs"]:
        verify_inputs()
        print("Contrastive examples, catalog orders and all job grids verified")
    elif len(sys.argv) == 1:
        audit()
    else:
        raise SystemExit("use examples_reader.py [--inputs]")
