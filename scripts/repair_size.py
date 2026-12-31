"""Score both sizes against the same 32 development repairs and private checks."""
import argparse
import json
from pathlib import Path

from mission_bench import digest, records, replay, require
from retry_study import compare, validation


def summarize(rows):
    passed, total, calls, tokens, _, _ = compare(rows, rows)
    require(total == 32 and not any(r[k] for _, r in rows for k in ("comparisons", "comparedGrades", "secondUsed")),
            "expected one repair at a time")
    return dict(passed=passed, total=total, calls=calls, tokens=tokens,
                assignments=sum(r["assignments"] for _, r in rows), ms=sum(r["ms"] for _, r in rows),
                reserve_failures=sum(r["result"] == "reserve_failure" for _, r in rows))


def decision(base, study):
    delta = validation(base, study, alternatives=True)
    a, b = summarize(base), summarize(study)
    # This can justify only a fresh evaluation. Size and inference time
    # differ, so lower token use alone cannot establish lower cost.
    lower_tokens = delta.pop("lower_cost")
    useful = (delta.pop("prefer_alternatives") and b["reserve_failures"] == 0
              and b["tokens"] * 4 <= a["tokens"] * 5 and b["assignments"] * 4 <= a["assignments"] * 5
              and b["ms"] <= a["ms"] * 2)
    return dict(default=a, candidate=b, lower_tokens_per_pass=lower_tokens, qualify_for_fresh_trial=useful, **delta)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("baseline", type=Path)
    parser.add_argument("candidate", type=Path)
    parser.add_argument("--replay", action="store_true", help="re-evaluate the delivered patches")
    args = parser.parse_args()
    root = Path(__file__).resolve().parents[1] / "docs" / "results"
    for filename, pin in [
        ("reader-8b.patch", "4d8fb42b1c016c6184043fd26b06767610aa41c6e4a90cd4719f2e173655db13"),
        ("repair-size.patch", "7608bdd1211ada5e1624413dbc19d7bdf16079531e9de6672339c84643e9e124"),
    ]:
        require(digest((root / filename).read_bytes()) == pin, "experiment patch changed")
    groups = []
    for path in (args.baseline, args.candidate):
        print(path.name, digest(path.read_bytes()))
        rows = records(path, comparisons=True)
        if args.replay:
            replay(rows)
        groups.append(rows)
    print(json.dumps(decision(*groups), sort_keys=True))


if __name__ == "__main__":
    main()
