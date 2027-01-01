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
           env=dict(os.environ, ENSEMBLE_MENU_TRIAL=str(work)), check=True, timeout=180)
    return json.loads((work / "menus.json").read_bytes())


def frozen_grades(work, cases, proposed):
    # Generate every offer before reading any reserved result. Keep the
    # independent verification inputs out of the builder's directory.
    requests = []
    for case, offered in zip(cases, proposed, strict=True):
        source = case["source"]
        reserve = dict(source, checks=dict(source["checks"], cases=case["reserve"]))
        for choice in offered:
            requests += [dict(source=x, patch=choice["patch"]) for x in (source, reserve)]
    results = []
    path = work / "checks.ndjson"
    for start in range(0, len(requests), 256):
        group = requests[start:start+256]
        raw = b"".join(canonical(item) + b"\n" for item in group)
        path.write_bytes(raw)
        proc = sp.run(["ensemble", "evaluate", "--batch", path], timeout=720, capture_output=True)
        require(proc.stdout and proc.returncode in (0, 1), "no valid offline batch")
        report = json.loads(proc.stdout)
        rows = report["grades"]
        passed = sum(row["verified"] is True for row in rows)
        require(report["inputSHA256"] == digest(raw) and len(group) == len(rows)
                and passed == report["verified"] and (proc.returncode == 0) == (passed == len(rows)),
                "batch count, status or inputs changed")
        for request, row in zip(group, rows, strict=True):
            require(row["patch"] == digest(request["patch"].encode())
                    and row["scores"]["total"] == len(request["source"]["checks"]["cases"]),
                    "wrong patch or test count")
        for a, b in zip(rows[::2], rows[1::2], strict=True):
            require(a["checker"] == b["checker"] and a["candidate"] == b["candidate"] and a["base"] == b["base"]
                    and a["checks"]["digest"] != b["checks"]["digest"], "verification pair mismatch")
            results.append((a, b))
    return iter(results)


def grade(work, cases, proposed, batch=False):
    checked = frozen_grades(work, cases, proposed) if batch else None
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
            protected, extra = next(checked) if batch else recheck(os.environ, root, case, case["source"], change)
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
    parser.add_argument("--fieldwork", action="store_true", help="grade the second set of 32 products")
    parser.add_argument("--batch", action="store_true", help="reuse the compiled checker across independent grades")
    args = parser.parse_args()
    settings, fingerprint = plan(comparisons=not args.fieldwork, fieldwork=args.fieldwork)
    cases = [c for c, _ in settings]
    with tempfile.TemporaryDirectory(dir=".local") as d:
        work = Path(d).resolve()
        proposals = menus(work, cases)
        rows = grade(work, cases, proposals, args.batch)
    raw = canonical(dict(suite=fingerprint, rows=rows)) + b"\n"
    report(rows)
    print("Record digest", digest(raw))
    name = "menu-fieldwork.json" if args.fieldwork else "menu-trial.json"
    (Path(".local") / name).write_bytes(raw)
    if args.expected:
        require(digest(raw) == args.expected, "menu records differ from the frozen run")


if __name__ == "__main__":
    main()
