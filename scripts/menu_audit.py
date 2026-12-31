"""Check one fixed retry menu and its authorized pairs against both suites."""
import argparse
from collections import Counter
import json
import os
from pathlib import Path
import subprocess as sp
import tempfile

from mission_bench import canonical, digest, plan, recheck, require, write


def menus(work, cases):
    public = []
    for case in cases:
        source = case["source"]
        checks = source["checks"]
        path = checks["path"]
        public.append(dict(path=path, code=source["files"][path], brief=source["brief"],
                           function=checks["function"], pair=checks.get("pairStatements", False)))
    write(work / "public.json", public)
    sp.run(["go", "test", "./internal/providers", "-count=1", "-run", "^TestFrozenMenus$"],
           env=dict(os.environ, ISA_MENU_TRIAL=str(work)), check=True, timeout=180)
    return json.loads((work / "menus.json").read_bytes())


def grade(work, cases, proposed):
    records = []
    for i, (case, offered) in enumerate(zip(cases, proposed, strict=True)):
        patches = []
        ids = set()
        pairs = set()
        for j, choice in enumerate(offered):
            root = work / f"{i}-{j}"
            root.mkdir()
            change = choice["patch"]
            parts = choice["options"]
            if len(parts) == 1:
                require(parts[0] == len(ids) + 1 <= 8 and not pairs, "unexpected menu order")
                ids.add(parts[0])
            else:
                require(case["group"] == "paired" and len(parts) == 2 and parts[0] < parts[1]
                        and set(parts) <= ids and tuple(parts) not in pairs, "invalid pair")
                pairs.add(tuple(parts))
            protected, extra = recheck(os.environ, root, case, case["source"], change)
            for grade in (protected, extra):
                score = grade["scores"]
                require(0 <= score["baseline"] < score["total"] and 0 <= score["candidate"] <= score["total"]
                        and grade["verified"] is (score["candidate"] == score["total"]),
                        f"unusable or inconsistent grade for {case['name']}")
            patches.append(dict(options=parts, sha256=digest(change.encode()),
                                protected=protected["scores"], reserve=extra["scores"]))
        records.append(dict(name=case["name"], options=len(ids), pairs=len(pairs), grades=patches))
        print(case["name"], len(ids), "options", len(pairs), "pairs", flush=True)
    return records


def report(rows):
    counts = Counter()
    missing = []
    for row in rows:
        counts["cases"] += 1
        counts["options"] += row["options"]
        counts["pairs"] += row["pairs"]
        passes = []
        for g in row["grades"]:
            ok = [s["candidate"] == s["total"] for s in (g["protected"], g["reserve"])]
            if ok[0] and not ok[1]:
                counts["reserve failures"] += 1
            if all(ok):
                passes.append(g["options"])
        if passes:
            counts["available"] += 1
            counts["pair required"] += min(map(len, passes)) == 2
        else:
            missing.append(row["name"])
    print(json.dumps(dict(**counts, missing=missing), sort_keys=True))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--expected", help="require an exact record digest for a frozen menu")
    args = parser.parse_args()
    settings, fingerprint = plan(comparisons=True)
    cases = [c for c, _ in settings]
    with tempfile.TemporaryDirectory(dir=".local") as d:
        work = Path(d).resolve()
        proposals = menus(work, cases)
        rows = grade(work, cases, proposals)
    raw = canonical(dict(suite=fingerprint, rows=rows)) + b"\n"
    report(rows)
    print("Record digest", digest(raw))
    (Path(".local") / "menu-trial.json").write_bytes(raw)
    if args.expected:
        require(digest(raw) == args.expected, "menu records differ from the frozen run")


if __name__ == "__main__":
    main()
