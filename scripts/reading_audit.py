"""Audit local routing records without invoking a model or starting any jobs."""
from hashlib import sha256
import json
from pathlib import Path

import selection_library
import selection_shop
from selection_audit import parse, require

ROOT = Path(__file__).resolve().parents[1]
RESULTS = ROOT / "docs" / "results"
RECORDS = RESULTS / "reading-calibration"


def acceptable(r):
    # A wrong package cannot be traded for more correct selections.
    return (r["covered"] == 20 and r["matched"] >= 18 and r["changed"] == 0
            and r["wrong"] == r["uncoveredLaunches"] == 0)


def count(path, data, digest):
    raw = path.read_bytes()
    require(sha256(raw).hexdigest() == digest, f"changed record {path.name}")
    rows = json.loads(raw)
    for r in rows:
        integer = ("number", "workers", "coordinators", "input", "output", "calls")
        require(all(type(r[k]) is int for k in integer)
                and (r["expected"] is None or type(r["expected"]) is int)
                and all(type(o) is int for o in r["options"]), "non-integral field")
    result = parse(rows, data, True)
    result["gate"] = acceptable(result)
    result["leadErrors"] = sum(r["proposed"] != r["expected"] for r in rows)
    result["vetoes"] = sum(r["proposed"] is not None and r["chosen"] is None for r in rows)
    return result


def calibrate():
    pinned = (RECORDS / "index.json").read_bytes()
    require(sha256(pinned).hexdigest() == "a99b8f4c721c071f23e525100d1b4861eaefb8ff721e858f9e0e245f5fb88a83", "calibration index changed")
    index = json.loads(pinned)
    for name in ("selection_library.py", "selection_shop.py", "selection_catalogs.py", "selection_preflight.py"):
        source = (ROOT / "scripts" / name).read_bytes()
        if name == "selection_preflight.py":
            # Reconstruct the one renamed executable path in the pinned experiment.
            source = source.replace(b'".local/bin/ensemble"', b'".local/bin/isa"', 1)
        require(sha256(source).hexdigest() == index[name], name)
    passed = []
    for arm in "ABCDEFGH":
        patch = RESULTS / f"reader-{arm}.patch"
        require(sha256(patch.read_bytes()).hexdigest() == index[patch.name], "changed candidate")
        outcomes = []
        datasets = [("library", selection_library)]
        if arm in "FGH":
            datasets.append(("shop", selection_shop))
        for name, catalog in datasets:
            file = RECORDS / f"{name}-{arm}.json"
            score = count(file, catalog, index[file.name])
            print(file.name, json.dumps(score, sort_keys=True))
            outcomes.append(score["gate"])
        if len(outcomes) == 2 and all(outcomes):
            passed.append(arm)
    require(not passed, "check calibration findings")


if __name__ == "__main__":
    calibrate()
