"""Predeclared decision rule for the 32-goal comparison trial."""
from pathlib import Path
import sys

from mission_bench import records, replay, require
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


if __name__ == "__main__":
    if len(sys.argv) != 5 or sys.argv[1] not in ("report", "recheck"):
        raise SystemExit("use comparison_study.py report|recheck CURRENT.ndjson SOLO.ndjson TWO.ndjson")
    report(Path(sys.argv[2]), Path(sys.argv[3]), Path(sys.argv[4]), sys.argv[1] == "recheck")
