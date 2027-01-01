"""Evaluate the two-finding limit with all stopped work included.

Run together with community_audit for scope, independent replay and
omission checks. No dates, message text or raw identifiers are needed.
"""

from collections import Counter
import json
from pathlib import Path
import tempfile

import community_audit as review
from ordinary_reports import audit, require


COMPARISONS = (
    ("once", "community-twice"),
    ("media-once", "media-twice"),
    ("calendar-once", "calendar-twice"),
)


def after_two(events):
    # Input is already validated by journey_returns.check. Parallel work
    # never counts as two consecutive assignments, even if both finish.
    earlier = {}
    second = {}
    total = 0
    for start, group, _, _, end in events:
        if group in second and second[group] < start:
            total += 1
        if not end:
            continue
        if group in earlier and earlier[group] < start:
            second[group] = min(second.get(group, end), end)
        earlier[group] = min(earlier.get(group, end), end)
    return total


def trial(name):
    report, failures, ordinary, histories = audit(name)
    with tempfile.TemporaryDirectory() as tmp:
        target = Path(tmp) / "result"
        target.mkdir()
        original = Path("docs/results/community") / name
        review.snapshot(original, review.ARCHIVES[name], target)
        usage = json.loads((target.parent / "usage.json").read_bytes())
    totals = Counter(accepted=report["accepted"], calls=report["modelTurns"],
                     tokens=sum(row["inputs"] + row["outputs"] for row in usage),
                     repeats=ordinary["repeats"], third=sum(after_two(h["events"]) for h in histories),
                     high=failures["repeats"])
    require(sum(row["calls"] for row in usage) == totals["calls"]
            and all(row["invalidated"] == 0 for row in usage)
            and len(usage) == 18 and len(report["cases"]) == 20
            and sum(r["status"] == "no_change" and "mission" not in r for r in report["cases"]) == 2
            and len(review.accepted(report)) == totals["accepted"] > 0, "incomplete measurement")
    print(name, dict(totals))
    return review.accepted(report), totals


def failures(old, new, percent):
    return [field for field in ("calls", "tokens")
            if new[field] * old["accepted"] * 100 > old[field] * new["accepted"] * percent]


def evaluate(pairs):
    before, after = Counter(), Counter()
    missed = []
    for name, ((a, old), (b, new)) in pairs.items():
        before.update(old)
        after.update(new)
        if a - b:
            missed.append((name, "retention"))
        for field in failures(old, new, 105):
            missed.append((name, field))
    require(before["repeats"] == 27 and before["accepted"] == 29 and before["high"] == 0,
            "changed adoption baseline")
    for field in failures(before, after, 100):
        missed.append(("combined", field))
    for field, cap in [("repeats", 10), ("third", 0), ("high", 0)]:
        if after[field] > cap:
            missed.append(("combined", field))
    return before, after, missed


if __name__ == "__main__":
    pairs = {new: (trial(old), trial(new)) for old, new in COMPARISONS}
    before, after, missed = evaluate(pairs)
    print("Combined", dict(before), "to", dict(after), "unmet limits", missed)
    # Reproduce the failed comparison. A new success on enrollment
    # cannot compensate for losing the showcase request.
    require(missed == [("community-twice", "retention")], "changed decision")
    old, new = (entry[0] for entry in pairs["community-twice"])
    require(old - new == {"showcase_2_team"} and new - old == {"enroll_4_alone"},
            "different requests gained or lost")
    print("Keep the existing team. The candidate lost a previously delivered request.")
