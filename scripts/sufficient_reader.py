"""Check the frozen comparison of a single sufficiency question."""
from hashlib import sha256
import sys

import intent_reader as trial

PATCH = "bfd5f02e8ac6ce11f972beed7cd70bb61700d82ae4ac520f3b0dd3bd53539e35"
HERE = trial.RESULTS / "reader-suffices"


def verify_inputs():
    trial.verify_inputs()
    trial.require(sha256((trial.RESULTS / "reader-suffices.patch").read_bytes()).hexdigest() == PATCH,
                  "changed sufficiency question")


def audit():
    verify_inputs()
    return trial.comparison(HERE, None)


if __name__ == "__main__":
    if sys.argv[1:] == ["--inputs"]:
        verify_inputs()
        print("Single sufficiency question, catalog orders and all job grids verified")
    elif len(sys.argv) == 1:
        audit()
    else:
        raise SystemExit("use sufficient_reader.py [--inputs]")
