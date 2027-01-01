"""Check builder stops in the synthetic product studies, without publishing messages."""
import argparse
from collections import Counter
import json
from pathlib import Path

from product_journeys import digest, require


def observe(row, detail):
    mission = detail["mission"]
    require(mission["mode"] == "local" and mission["localModel"] == "ensemble-qwen3-4b"
            and mission["revision"] == 1 and mission["id"] == row["mission"]
            and mission["deviceTurns"] == row["modelTurns"] and mission["state"] == row["missionState"],
            "wrong mission, revision or counters")
    builders = []
    for task in detail["tasks"]:
        if task["role"] != "builder":
            continue
        require(task["mission"] == mission["id"] and task["revision"] == mission["revision"],
                "unexpected builder")
        builders.append(task["failures"])
    failures = [builders.count(n) for n in range(4)]
    require(sum(failures) == len(builders) and all(type(n) is int for n in builders),
            "unknown failure count")
    pairs = []
    for artifact in detail["artifacts"]:
        if artifact["kind"] != "verdict" or not artifact.get("scores"):
            continue
        scores = artifact["scores"]
        require(artifact["mission"] == mission["id"] and artifact["revision"] == mission["revision"]
                and scores["total"] == 72 and artifact.get("passed", False) == (scores["candidate"] == 72),
                "unexpected verdict or protected suite")
        pairs.append([scores["baseline"], scores["candidate"]])
    return dict(failures=failures, scores=sorted(pairs))


def collect(base):
    source = base / "result/report.json"
    cases = json.loads(source.read_bytes())["cases"]
    observations = []
    for i, row in enumerate(cases, 1):
        if not row.get("mission"):
            continue
        entry = base / f"activity-{i:02d}/detail.json"
        observations.append(dict(index=i, **observe(row, json.loads(entry.read_bytes()))))
    receipt = dict(report=digest(source), observations=observations)
    check(source, receipt)
    return receipt


def check(source, receipt):
    report = json.loads(source.read_bytes())
    rows = [(i, r) for i, r in enumerate(report["cases"], 1) if r.get("mission")]
    require(set(receipt) == {"report", "observations"} and receipt["report"] == digest(source)
            and len(rows) == len(receipt["observations"]) == 18, "different study or missing observations")
    summary = Counter()
    for (index, row), obs in zip(rows, receipt["observations"], strict=True):
        failures, scores = obs["failures"], obs["scores"]
        require(set(obs) == {"index", "failures", "scores"} and type(obs["index"]) is int and obs["index"] == index
                and isinstance(failures, list) and len(failures) == 4
                and all(type(n) is int and n >= 0 for n in failures) and sum(failures) <= 64
                and sum(k * n for k, n in enumerate(failures)) <= row["modelTurns"]
                and isinstance(scores, list) and len(scores) <= row["modelTurns"]
                and all(isinstance(p, list) and len(p) == 2 and all(type(v) is int for v in p)
                        and 0 <= p[0] < 72 and 0 <= p[1] <= 72 for p in scores)
                and scores == sorted(scores) and len({p[0] for p in scores}) <= 1, "invalid diagnostic")
        stopped = row["status"] == "stopped"
        passed = any(b == 72 for _, b in scores)
        require(not failures[3] or stopped, "three failures without a stop")
        if row["status"] == "accepted":
            require(passed, "accepted without a passing verdict")
        summary["stopped"] += stopped
        if stopped:
            summary["stoppedTurns"] += row["modelTurns"]
        if failures[3]:
            summary["limit"] += 1
            summary["atLimitTurns"] += row["modelTurns"]
            summary["improved"] += any(b > a for a, b in scores)
            summary["passed"] += passed
    return dict(summary)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("folder", type=Path, help="directory with result/report.json and activity folders")
    parser.add_argument("out", type=Path)
    args = parser.parse_args()
    result = collect(args.folder)
    with args.out.open("x") as f:
        json.dump(result, f, sort_keys=True, separators=(",", ":"))
        f.write("\n")
