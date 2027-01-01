"""Check later work after a builder's finding with zero recorded failures."""

from pathlib import Path
import json

import community_audit as review
from journey_returns import check, count, digest, require

# SHA-256, assignments, findings, later assignments, turns, affected missions
ARCHIVES = {
    "community-twice": ("63f445d72bef14054f1cf6f5839e932b1a5a58eb8495aadaa7b36ca6bc9a4722", 92, 0, 0, 0, 0),
    "media-twice": ("53c251d651dcaf8274c7f8405be5d93baa32e51ec100591c093638189377b3c6", 122, 6, 3, 6, 3),
    "calendar-twice": ("d64c816c9b253a85ffdcf92cce06983f05db5f0218479a276f7aaca38f94555c", 106, 4, 2, 4, 2),
    "once": ("eee4851cdcff75100904fa0526eb07caa9f72ffbcb86ad11189419262862c1c9", 97, 0, 0, 0, 0),
    "media-once": ("f3eed31f802c712668a3370ddba7c0a817c4a79a54e662414ab101d649416eb4", 132, 18, 15, 30, 3),
    "calendar-once": ("9ceda49db8959af1d549ba9e31d446ef96dddfb9deb73bb64b2268fdce85505f", 118, 14, 12, 24, 2),
}


def starts(events):
    # The two exports include different report timestamps. Compare every
    # start, preserving ties, file grouping, turn count and failure count.
    ranks = {time: i for i, time in enumerate(sorted({r[0] for r in events}))}
    return sorted((ranks[start], group, turns, failures)
                  for start, group, turns, failures, _ in events)


def load(path, expected):
    require(digest(path) == expected, "different trial inputs")
    return json.loads(path.read_bytes())


def audit(name):
    folder = Path("docs/results")
    sha, assignments, reports, repeats, turns, affected = ARCHIVES[name]
    rows = load(folder / f"community-{name}-no-failures.json", sha)
    old = load(folder / f"community-{name}-assignments.json", review.ASSIGNMENTS[name])
    notes = load(folder / f"community-{name}-diagnostics.json", review.DIAGNOSTICS[name])
    source = folder / "community" / name / "report.json"
    report = load(source, review.ARCHIVES[name][1])
    cases = report["cases"]
    severe = check(source, notes, old)
    result = check(source, notes, rows, ordinary=True)
    require(result == dict(assignments=assignments, reports=reports, repeats=repeats, turns=turns,
                           reportedAgain=repeats, affected=affected), "changed findings")
    for a, b, obs in zip(old["rows"], rows["rows"], notes["observations"], strict=True):
        require(starts(a["events"]) == starts(b["events"]), "different assignment histories")
        row = cases[b["index"] - 1]
        one = count(b["events"], obs["failures"], row["modelTurns"], ordinary=True)
        require(not one["repeats"] or row["status"] == "stopped", "a later assignment led to delivery")
    print(f"{name} · {reports} findings without failures · {repeats} later assignments · "
          f"{turns} turns · {affected} stopped missions")
    return report, severe, result, rows["rows"]


if __name__ == "__main__":
    for key in ARCHIVES:
        audit(key)
