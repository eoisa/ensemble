"""Independent positive controls for the synthetic product tasks.

Only run this offline. These reference changes never enter a model request.
"""
import difflib
import os
from pathlib import Path
import tempfile

import mission_bench as bench


def reference(source):
    fixes = {
        "trial": [(" - elapsed + 1", " - elapsed")],
        "gallery": [("Math.floor", "Math.ceil")],
        "checklist": [("required - finished", "required - finished - skipped")],
        "practice": [(" > ", " >= ")],
        "reminders": [(" || ", " && ")],
        "extras": [("staff - included", "staff + guests - included")],
        "lesson": [(" && ", " || "), (" <= ", " < ")],
        "storage": [("= uploaded;", "= uploaded + queued;"), ("used > capacity", "used >= capacity")],
        "preview": [(" || ", " && "), (" <= ", " < ")],
        "referrals": [("+ sponsored;", "+ sponsored * 2;"), ("Math.max", "Math.min")],
        "course": [("=== 1", "=== 0"), ("> total", ">= total")],
        "region": [(" || ", " && "), (" < ", " <= ")],
        "guides": [("Math.round", "Math.ceil")],
        "badges": [("Math.ceil", "Math.floor")],
        "profiles": [(" > ", " >= ")],
        "teams": [(" + pending", " - pending")],
    }
    path, = source["files"]
    original = revised = source["files"][path]
    for before, after in fixes[Path(path).stem]:
        bench.require(revised.count(before) == 1, "control no longer matches " + path)
        revised = revised.replace(before, after)
    return "".join(difflib.unified_diff(original.splitlines(True), revised.splitlines(True),
                                         "a/" + path, "b/" + path, n=100))


def controls():
    jobs = bench.sources()
    print("Frozen questions and inputs", bench.digest(bench.canonical(jobs)), flush=True)
    total = reserve = 0
    with tempfile.TemporaryDirectory(dir=".local") as d:
        for case in jobs:
            if case["group"] == "research":
                continue
            root = Path(d).resolve() / case["name"]
            root.mkdir()
            source = case.get("source")
            if case["group"] == "survey":
                _, source = bench.launch_survey(os.environ, root, case)
                if source is None:
                    print(root.name, "no change", flush=True)
                    continue
            primary, extra = bench.recheck(os.environ, root, case, source, reference(source))
            bench.require(primary["verified"] and extra["verified"], "incorrect reference for " + root.name)
            total += primary["scores"]["total"]
            reserve += extra["scores"]["total"]
            print(root.name, "baseline", primary["scores"]["baseline"], "protected", primary["scores"]["total"],
                  "reserve", extra["scores"]["total"], flush=True)
    print(total, "protected checks and", reserve, "reserve checks passed on reference changes")


if __name__ == "__main__":
    controls()
