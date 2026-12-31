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
        "backlog": [("+ waived", "- waived")],
        "grace": [("> delay", ">= delay")],
        "caption": [('if (starred) return team + " / " + room;', 'if (starred) return room + " / " + team;')],
        "attendance": [("Math.floor", "Math.round")],
        "unpack": [("- extras", "+ extras")],
        "moderation": [("admin && linked", "admin || linked")],
        "drawer": [("Math.ceil(index / size)", "Math.floor(index / size) + 1")],
        "notifications": [("!enabled && snoozed", "!enabled || snoozed")],
        "sessions": [("Math.floor(total / length)", "(Math.floor(total / length) + 1)")],
        "pictures": [("credits < 0", "credits > 0")],
        "digest": [("(offset + wait) % interval", "offset + wait === 0 ? 0 : (offset + wait - 1) % interval + 1")],
        "batchcost": [("total - free", "Math.max(0, total - free)")],
        "inbox": [("!joined && hidden", "!joined || hidden"), ("> delay", ">= delay")],
        "orientation": [("if (starred)", "if (archived)"), ('team + " - " + track', 'track + " - " + team')],
        "stickers": [("bundles + stickers", "bundles * stickers"), ("Math.max", "Math.min")],
        "walkthrough": [("complete > total", "complete >= total"), ("complete == 1", "complete === 0")],
        "incentive": [("+ trained;", "+ 3 * trained;"), ("cap - 1", "cap")],
        "window": [("paused &&", "paused ||"), ("elapsed <= period", "elapsed < period")],
        "permissions": [("suspended &&", "suspended ||"), ("owner ||", "owner &&")],
        "readiness": [("Math.floor(done / required)", "Math.floor(100 * done / required)"), ("Math.max", "Math.min")],
        "seating": [("online - reserved", "online + reserved"), ("Math.max", "Math.min")],
        "overview": [("archived || favorite", "archived"), ('topic + ": " + group', 'group + ": " + topic')],
        "schedule": [("!active &&", "!active ||"), ("elapsed > every", "elapsed % every === 0")],
        "helpdesk": [("Math.floor", "Math.ceil"), ("Math.max(1, batches)", "batches")],
        "averages": [("Math.ceil", "Math.round")],
        "regionlabel": [('topic + " / " + region', 'region + " / " + topic')],
        "banner": [(" >= ", " > ")],
        "checkpoints": [("items % every", "(every - items % every) % every")],
        "milestones": [("reached + 1", "reached")],
        "tips": [("enabled || !dismissed ||", "enabled && !dismissed &&")],
        "awards": [("points - extra", "points + extra")],
        "changes": [("included + consumed", "included - consumed")],
        "themes": [(" && ", " || "), (" <= ", " < ")],
        "batch": [(" === 0", " === 1"), (" < packet", " <= packet")],
        "credits": [("staff + guides", "3 * staff + guides"), ("Math.min", "Math.max")],
        "quota": [(" + planned;", " - planned;"), ("Math.min", "Math.max")],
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


def controls(jobs=None):
    if jobs is None:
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
    import sys
    if sys.argv[1:] == ["--validation"]:
        ordered, identity = bench.plan(validation=True)
        print("Frozen validation schedule", identity, flush=True)
        controls([case for case, _ in ordered])
    elif sys.argv[1:] == ["--new"]:
        import new_products
        controls(new_products.products())
    elif not sys.argv[1:]:
        controls()
    else:
        raise SystemExit("use mission_witnesses.py [--new|--validation]")
