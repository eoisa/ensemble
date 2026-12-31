"""Predeclared decision rule for the 32-goal comparison trial."""
from pathlib import Path
import sys

from mission_bench import digest, records, replay, require
from retry_study import compare, validation


def decide(base, variant):
    """Both the work saved and the cost of the new review path count."""
    result = validation(base, variant, alternatives=True)
    require(not any(row[k] for _, row in base for k in ("comparisons", "comparedGrades", "secondUsed")),
            "the baseline cannot compare alternatives")
    rows = [r for _, r in variant]
    decisions = sum(r["comparisons"] for r in rows)
    reviews = sum(r["comparedGrades"] for r in rows)
    second = [b["name"] for (_, a), (_, b) in zip(base, variant, strict=True)
              if a["result"] != "pass" and b["result"] == "pass" and b["secondUsed"]]
    tasks = [sum(r["assignments"] for _, r in group) for group in (base, variant)]
    bounded = tasks[1] * 4 <= tasks[0] * 5
    prefer = (result.pop("prefer_alternatives") and bounded and reviews == 2 * decisions and bool(second))
    return dict(prefer_comparisons=prefer, comparisons=decisions, compared_grades=reviews,
                used_second_in_gain=second, assignments=tasks, **result)


def choose(base, solo, variant):
    """The pair must earn its extra check against a menu-only variant too."""
    require(not any(row[k] for _, row in solo for k in ("comparisons", "comparedGrades", "secondUsed")),
            "the single proposal arm cannot compare alternatives")
    pair = decide(base, variant)
    menu = validation(base, solo, alternatives=True)
    stats = [compare(base, rows) for rows in (base, solo, variant)]
    tasks = [sum(r["assignments"] for _, r in rows) for rows in (base, solo, variant)]
    solo_ok = menu.pop("prefer_alternatives") and tasks[1] * 4 <= tasks[0] * 5
    control = validation(solo, variant, alternatives=True)
    second = [b["name"] for (_, a), (_, b) in zip(solo, variant, strict=True)
              if a["result"] != "pass" and b["result"] == "pass" and b["secondUsed"]]
    better = (stats[2][0] > stats[1][0] and control["lower_cost"] and second
              and not control["new_reserve_failures"] and tasks[2] * 4 <= tasks[1] * 5)
    choice = "two" if pair["prefer_comparisons"] and better else "solo" if solo_ok else "current"
    return dict(choice=choice, solo_passes_gate=solo_ok, solo=menu, two=pair, second_over_solo=second,
                assignments=tasks)


def report(base_path, solo_path, candidate_path, recheck=False):
    base, solo, candidate = [records(p, comparisons=True) for p in (base_path, solo_path, candidate_path)]
    for name, group in (("current", base), ("one-proposal", solo), ("two-proposal", candidate)):
        if recheck:
            replay(group)
        passed, total, calls, tokens, _, _ = compare(base, group)
        print(f"{name} {passed}/{total} passed with {calls} calls and {tokens} tokens. "
              f"Tokens per pass {round(tokens / passed) if passed else '-'}")
    result = choose(base, solo, candidate)
    for k, v in result.items():
        print(k, v)
    return result


ARCHIVES = {
    "comparison-current.ndjson": "8d053ee9b5b6c1f75f7ca5670e206475b39c00732cf1c1ed53fac2240c1e5b43",
    "comparison-one.ndjson": "b6ccff6f55c9b56b5d523691e2e0857516df2cd14579a870610d7bded28002cb",
    "comparison-two.ndjson": "7c2fe686cec7d611a9d5929ec58a3093b2044c8e7cf9cecd997a4538e3954ba3",
    "one-choice.patch": "43ee54df853b16ef8da92d88925a853ed262054362fb097ec6f78f566e8abed1",
    "two-choices.patch": "86f25848ff88266a79ebb2202b8af3cf8d71f9fb34b1df6f4f18989873c42191",
}


def archived(root, recheck=False):
    for name, sha in ARCHIVES.items():
        require(digest((root / name).read_bytes()) == sha, "unexpected artifact " + name)
    result = report(root / "comparison-current.ndjson", root / "comparison-one.ndjson",
                    root / "comparison-two.ndjson", recheck)
    require(result["choice"] == "solo" and result["solo_passes_gate"]
            and result["two"]["prefer_comparisons"] and not result["second_over_solo"],
            "the adoption decision changed")
    return result


if __name__ == "__main__":
    if len(sys.argv) == 2 and sys.argv[1] in ("archive", "replay"):
        archived(Path("docs/results"), sys.argv[1] == "replay")
    elif len(sys.argv) == 5 and sys.argv[1] in ("report", "recheck"):
        report(Path(sys.argv[2]), Path(sys.argv[3]), Path(sys.argv[4]), sys.argv[1] == "recheck")
    else:
        raise SystemExit("use comparison_study.py archive|replay or report|recheck CURRENT.ndjson SOLO.ndjson TWO.ndjson")
