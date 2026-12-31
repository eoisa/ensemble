"""Score both sizes against the same 32 development repairs and private checks."""
import argparse
import json
from pathlib import Path

from mission_bench import digest, records, replay, require
from retry_study import compare, validation
from mission_stops import audit as stops


ARCHIVE = {
    4: ("fc8bc94d4fc7fcb5e70aa585def51fc28df726ceaf7dc91edac5813e47800e1c",
        "6fd3543638806d9fb31b5388f15b392bd48377bdf90c580772d233d80fe4b6f8"),
    8: ("9eadeaddab881c56c998ebc82173adc1f4a1eb31189df383515f3d670fa2dac3",
        "4f658a8e2a7c37e0f8293d352ff745551502db97d570521a5b0812f9b61b3c4b"),
}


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
    parser.add_argument("files", nargs="*", type=Path, help="baseline then candidate")
    parser.add_argument("--archive", action="store_true", help="audit the recorded trials and blocked decisions")
    parser.add_argument("--replay", action="store_true", help="re-evaluate the delivered patches")
    args = parser.parse_args()
    root = Path(__file__).resolve().parents[1] / "docs" / "results"
    for filename, pin in [
        ("reader-8b.patch", "4d8fb42b1c016c6184043fd26b06767610aa41c6e4a90cd4719f2e173655db13"),
        ("repair-size.patch", "7608bdd1211ada5e1624413dbc19d7bdf16079531e9de6672339c84643e9e124"),
    ]:
        require(digest((root / filename).read_bytes()) == pin, "experiment patch changed")
    groups = []
    require(len(args.files) == (0 if args.archive else 2), "specify --archive or two ledgers")
    for size, path in zip(ARCHIVE, args.files or [root / f"repair-{s}b.ndjson" for s in ARCHIVE], strict=True):
        fingerprint = digest(path.read_bytes())
        print(path.name, fingerprint)
        rows = records(path, comparisons=True)
        if args.archive:
            raw = (root / f"repair-{size}b-stops.json").read_bytes()
            require((fingerprint, digest(raw)) == ARCHIVE[size], "recorded trial changed")
            print(json.dumps(stops(rows, json.loads(raw)), sort_keys=True))
        if args.replay:
            replay(rows)
        groups.append(rows)
    print(json.dumps(decision(*groups), sort_keys=True))


if __name__ == "__main__":
    main()
