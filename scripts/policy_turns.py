"""Vary only the number of completed CEL decisions between voluntary yields."""
from hashlib import sha256
from itertools import permutations
import json
import os
from pathlib import Path
import platform
import re
import statistics
import subprocess as sp
import sys
import tempfile

STRIDES = (8, 4, 2)
SLOTS = 500
CHECKS = 64 * 32 ** 3
ROOT = Path(__file__).resolve().parents[1]
PACKAGE = ROOT / "internal" / "sandbox"
SOURCE = PACKAGE / "policy.go"


def require(ok, message):
    if not ok:
        raise ValueError(message)


def summarize(rows):
    by_stride = {n: [] for n in STRIDES}
    planned = [n for order in permutations(STRIDES) for n in order]
    require([r["turn"] for r in rows] == planned, "incomplete or reordered study")
    for row in rows:
        require(set(row) == {"jobs", "checks", "turn", "elapsedNs", "maxGapNsByRank", "gapsOverLimit"},
                "unexpected observation")
        require(all(type(row[k]) is int for k in ("checks", "jobs", "turn")) and
                row["checks"] == CHECKS and row["jobs"] == SLOTS, "a worker or comparison was lost")
        times = row["maxGapNsByRank"]
        require(type(row["elapsedNs"]) is int and row["elapsedNs"] > 0 and
                type(times) is list and len(times) == SLOTS and times == sorted(times) and
                all(type(g) is int and 0 < g <= row["elapsedNs"] for g in times),
                "bad completion gaps")
        missed = sum(g > 500_000_000 for g in times)
        require(type(row["gapsOverLimit"]) is int and missed <= row["gapsOverLimit"] <= CHECKS - SLOTS and
                bool(row["gapsOverLimit"]) == bool(missed), "wrong number of excessive gaps")
        by_stride[row["turn"]].append(dict(p50=times[249], p95=times[474], p99=times[494], worst=times[-1],
                                          elapsed=row["elapsedNs"], missed=missed,
                                          rate=CHECKS * 1e9 / row["elapsedNs"]))
    medians = {}
    for n, items in by_stride.items():
        medians[n] = {k: statistics.median(r[k] for r in items) for k in items[0] if k != "missed"}
        medians[n]["missed"] = sum(r["missed"] for r in items)
    base = medians[8]
    eligible = [n for n, row in medians.items() if n != 8 and
                row["p95"] <= base["p95"] * .85 and row["p99"] <= base["p99"] and
                row["worst"] <= base["worst"] and row["rate"] >= base["rate"] * .92 and
                row["missed"] == 0]
    choice = min(eligible, key=lambda n: (medians[n]["p95"], -medians[n]["rate"])) if eligible else None
    return dict(medians=medians, candidate=choice)


def source_for(turn):
    # A Go overlay keeps the checkout and all deployed checker bytes intact.
    text = SOURCE.read_text()
    variant, count = re.subn(r"if cooperate && \(i\+1\)%[248] == 0 && i\+1 < size",
                             f"if cooperate && (i+1)%{turn} == 0 && i+1 < size", text)
    require(count == 1, "the current policy schedule differs from the experiment")
    return variant


def archived_source(text):
    # Reproduce the original file hashes while still checking every line of logic.
    return (text.replace("github.com/eoisa/ensemble/", "github.com/eoisa/isa-harness/")
            .replace("this Ensemble executable", "this Isa executable")
            .replace("ENSEMBLE_TEST_POLICY_TURNS", "ISA_TEST_POLICY_TURNS")
            .replace("ENSEMBLE_TURNS", "ISA_TURNS").encode())


def verify(filename):
    data = filename.read_bytes()
    require(sha256(data).hexdigest() == "cdbc8a7c2de0f5f07cf8e7beb445f6eb5b8d253a36d5e8f272ba978283426dcb",
            "different scheduling observations")
    doc = json.loads(data)
    require(set(doc) == {"arch", "system", "threads", "compiler", "sources", "samples", "comparison"}
            and (doc["system"], doc["arch"], doc["threads"], doc["compiler"]) ==
            ("Darwin", "arm64", 1, "go1.27.5"), "different study environment")
    require(doc["sources"] == {str(n): sha256(archived_source(source_for(n))).hexdigest() for n in STRIDES},
            "different checker code")
    require(sha256(archived_source((PACKAGE / "policy_turns_test.go").read_text())).hexdigest() ==
            "16e934efdf501f473554a389d21de772f59b093697f0bfa9c068e55ba0a73cc1" and
            sha256((ROOT / "web/public/private-policy.ndjson").read_bytes()).hexdigest() ==
            "1d66eaf43e5ef3db63e9767faa7e386b30f807bae05a5fb0891bf4d65f43337d", "different driver or input")
    expected = summarize(doc["samples"])
    require(json.dumps(doc["comparison"], sort_keys=True) == json.dumps(expected, sort_keys=True),
            "different comparison")
    print("Verified 18 scheduling samples, source variants, 9,000 worker maxima and decision.")


def build(tmp, turn):
    variant = source_for(turn)
    path = tmp / f"policy-{turn}.go"
    path.write_text(variant)
    overlay = path.with_suffix(".json")
    overlay.write_text(json.dumps({"Replace": {str(SOURCE): str(path)}}))
    binary = tmp / f"compare-{turn}"
    sp.run(["go", "test", "-c", "-trimpath", "-overlay", str(overlay), "-o", str(binary),
            "./internal/sandbox"], cwd=ROOT, timeout=360, check=True)
    return binary, sha256(variant.encode()).hexdigest()


def run():
    with tempfile.TemporaryDirectory() as folder:
        variants = {turn: build(Path(folder), turn) for turn in STRIDES}
        result = dict(arch=platform.machine(), system=platform.system(), threads=1,
                      compiler=sp.check_output(["go", "env", "GOVERSION"], cwd=ROOT).decode().strip(),
                      sources={n: digest for n, (_, digest) in variants.items()}, samples=[])
        env = dict(os.environ, GOMAXPROCS="1", ENSEMBLE_TEST_POLICY_TURNS="yes")
        for order in permutations(STRIDES):
            for turn in order:
                raw = sp.check_output([variants[turn][0], "-test.run=^TestOnePolicyExecutor$",
                                       "-test.count=1", "-test.v"], cwd=PACKAGE, env=env, timeout=120)
                entry, = [json.loads(v.removeprefix(b"ENSEMBLE_TURNS ")) for v in raw.splitlines()
                          if v.startswith(b"ENSEMBLE_TURNS ")]
                result["samples"].append(dict(turn=turn, **entry))
                print(f"{turn} comparisons per turn · {entry['elapsedNs']/1e9:.3f}s · "
                      f"p95 {entry['maxGapNsByRank'][474]/1e6:.3f} ms", file=sys.stderr, flush=True)
        result["comparison"] = summarize(result["samples"])
        json.dump(result, sys.stdout, separators=(",", ":"), sort_keys=True)
        print()


if __name__ == "__main__":
    if len(sys.argv) == 1:
        run()
    elif len(sys.argv) == 3 and sys.argv[1] == "--verify":
        verify(Path(sys.argv[2]))
    else:
        sys.exit("usage: policy_turns.py [--verify ARCHIVE]")
