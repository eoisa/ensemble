"""Replay a pinned, public synthetic study without any account or service."""

from collections import Counter
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess as sp
import tempfile

from handoff import git
from product_journeys import digest, prepare, require, summarize, validate


# SHA-256 of every named file and the independently retained trial report.
ARCHIVES = {
    "first": (
        "f1f7bb8044bb174c66fb9c377fc694819ea168f3971a1b9913a80cb0c0fbab42",
        "d14b51e1bfb660c16cb8e5ff8f3d223203410ff90f149d262134ed9c81d9ad41",
    ),
    "repeat": (
        "c2c9fa191b5aed6baefe9920d2631af03d20c5a9cc070cc73934cab3aeaa807c",
        "aa0a7c5f7ba54adb3fbdffe7d0c5550faf0253a899e9456e90ff86381fed53d9",
    ),
}

NAME = re.compile(r"(?:usage\.json|plan\.json|report\.json|case-(?:0[1-9]|1[0-8])\.(?:bundle|patch|json))")


def snapshot(path, expected, target):
    """Only import known, repository-pinned synthetic bundles into Git."""
    names = sorted(path.iterdir())
    require(not path.is_symlink() and 3 <= len(names) <= 57, "changed study directory")
    ledger = hashlib.sha256()
    for f in names:
        require(NAME.fullmatch(f.name) and not f.is_symlink() and f.is_file() and
                0 < f.stat().st_size <= 512 << 10, "unexpected file in study")
        body = f.read_bytes()
        ledger.update(f"{hashlib.sha256(body).hexdigest()}  {f.name}\n".encode())
        file = target.parent / "usage.json" if f.name == "usage.json" else target / f.name
        with file.open("xb") as out:
            out.write(body)
    require(expected == (ledger.hexdigest(), digest(target / "report.json")), "untrusted study archive")


def verify_tree(repo, base, bundle, patch, receipt):
    # All arguments except the synthetic commit IDs come from this script.
    commit = receipt["commit"]
    branch = f'refs/heads/isa-review/{receipt["mission"]}-r1'
    require(re.fullmatch(r"[a-f0-9]{40}", commit) and receipt["ref"] == branch
            and receipt["parent"] == base and digest(bundle) == receipt["bundleSHA256"] and
            digest(patch) == receipt["patchSHA256"], "Git delivery changed")
    git(repo, "read-tree", base)
    git(repo, "apply", "--cached", patch)
    expected_tree = git(repo, "write-tree")
    git(repo, "bundle", "verify", bundle)
    require(git(repo, "bundle", "unbundle", bundle) == f"{commit} {branch}"
            and git(repo, "rev-list", "--parents", "--max-count=1", commit) == f"{commit} {base}"
            and git(repo, "rev-parse", commit+"^{tree}") == expected_tree,
            "bundle tree differs from the accepted patch")
    git(repo, "fsck", "--strict", "--no-dangling", commit)
    return commit


def check_deliveries(repo, plan, target, report):
    commits = set()
    for i, (job, row) in enumerate(zip(plan["cases"], report["cases"], strict=True), 1):
        if row["status"] in ("stopped", "no_change"):
            continue
        receipt = json.loads((target / f"case-{i:02d}.json").read_bytes())
        require(receipt["mission"] == row["mission"] and
                receipt["holdout"]["sha256"] == job["privateChecks"]["sha256"], "different receipt")
        if row["status"] == "withheld":
            require(receipt["action"] == "withheld" and receipt["holdout"]["passed"] is False
                    and sum(g["candidate"] for g in receipt["holdout"]["groups"]) == row["after"],
                    "incorrect withheld receipt")
            continue
        commit = verify_tree(repo, job["solve"]["source"]["base"],
                             target / f"case-{i:02d}.bundle", target / f"case-{i:02d}.patch", receipt)
        require(commit not in commits, "repeated delivery")
        commits.add(commit)
    require(len(commits) == report["accepted"], "missing delivery")
    print(f"{len(commits)} full Git trees matched the tested patches.")

def usage_table(usage, plan, report):
    """Report all turns, even on the first run with incomplete token data."""
    by_key = {}
    totals = [Counter(), Counter()]
    require(usage is None or len(usage) == 18, "expected 18 usage summaries")
    if usage is None:
        print("First run has turn counts only. Ledger verification did not finish.")
    for i, (job, row) in enumerate(zip(plan["cases"][:18], report["cases"][:18], strict=True)):
        team = job["solve"]["teamOnly"]
        key = job["id"]
        t = totals[int(team)]
        by_key[key] = row["status"]
        t[row["status"]] += 1
        t["calls"] += row["modelTurns"]
        if row["status"] == "accepted":
            t["files"+key.split("_")[1]] += 1
        if usage is None:
            continue
        d = usage[i]
        require(d["id"] == key and d["teamOnly"] is team and d["mission"] == row["mission"]
                and d["calls"] == row["modelTurns"] and 0 < d["calls"] <= 96 and
                all(type(d[f]) is int and d[f] >= 0 for f in ("inputs", "outputs", "assignments",
                                                               "metered", "invalidated",
                                                               "posts", "postReads", "judgments"))
                and d["metered"] + d["invalidated"] == d["calls"]
                and (d["invalidated"] == 0 or row["status"] == "stopped")
                and d["assignments"] > 0 and min(d["inputs"], d["outputs"]) >= d["metered"]
                and (d["metered"] or d["inputs"] == d["outputs"] == 0)
                and (team or d["posts"] == d["postReads"] == 0), "usage mismatch")
        for field in ("inputs", "outputs", "assignments", "posts", "postReads", "metered", "invalidated"):
            t[field] += d[field]
    require(sum(t["calls"] for t in totals) == report["modelTurns"], "missing turns")
    for team, t in zip(("no thread", "team thread"), totals, strict=True):
        print(team, json.dumps(t, sort_keys=True))
    for k in sorted(key[:-6] for key in by_key if key.endswith("_alone")):
        a, b = by_key[k+"_alone"], by_key[k+"_team"]
        if a != b:
            print(f"{k} · no thread {a} · team thread {b}")
    return totals


def audit(name, root, repo, suite, truth):
    print(name, flush=True)
    target = root / name / "result"
    target.mkdir(parents=True)
    snapshot(Path("docs/results/community") / name, ARCHIVES[name], target)
    plan = json.loads((target / "plan.json").read_bytes())
    report = json.loads((target / "report.json").read_bytes())
    usage = None if name == "first" else json.loads((target.parent / "usage.json").read_bytes())
    origin = plan["cases"][0]["solve"]["origin"]
    require(re.fullmatch(r"http://127\.0\.0\.1:[0-9]{1,5}", origin), "unexpected archived service")
    validate(plan, suite, truth, origin)
    totals = summarize(target, plan, report, truth)
    usage_table(usage, plan, report)
    check_deliveries(repo, plan, target, report)
    return report, totals


def archive_checker(root):
    """Build the approved guest away from the one used by a running demo."""
    guest = root / ".local" / "inference" / "invitecheck.wasm"
    guest.parent.mkdir(parents=True)
    env = dict(os.environ, GOOS="wasip1", GOARCH="wasm", CGO_ENABLED="0", GOTOOLCHAIN="go1.27.5")
    sp.run(["go", "build", "-buildvcs=false", "-trimpath", "-ldflags=-s -w", "-o", guest,
            "./examples/invitecheck"], env=env, timeout=600, check=True)
    require(digest(guest) == "768d04466ba2eaa598b427986319aa5a6b505f0776cc48bb25e7daaefe6e5046",
            "the rebuilt checker differs from the original four-file study")


def accepted(report):
    return {r["id"] for r in report["cases"] if r["status"] == "accepted"}


def compare(root, repo, suite, env, studies, left, right):
    cmd = [Path(".local/bin/isa").resolve(), "trial-compare", "--repo", repo, "--suite", suite]
    for flag, name in (("--before", left), ("--after", right)):
        cmd.extend([flag, root / name / "result", flag + "-sha256", ARCHIVES[name][1]])
    result = json.loads(sp.check_output(cmd, env=env, cwd=root, timeout=900))
    for side, name in (("before", left), ("after", right)):
        row = result[side]
        report, _ = studies[name]
        require(row["reportSHA256"] == ARCHIVES[name][1] and row["replayed"] == report["accepted"]
                and row["protectedExamples"] == row["privateExamples"] == row["replayed"] * 72
                and all(row[k] == report[k] for k in ("accepted", "modelTurns", "stopped", "withheld")),
                "different paired replay")
    a, b = (accepted(studies[n][0]) for n in (left, right))
    require(result["retained"] == len(a & b) and result["gained"] == len(b-a)
            and result["lost"] == len(a-b) and result["unresolved"] == 18 - len(a | b)
            and result["noChange"] == 2 and len(result["cases"]) == 20,
            "a changed case went missing")
    for kind, expected in (("gained", b-a), ("lost", a-b), ("retained", a & b)):
        require({r["id"] for r in result["cases"] if r["change"] == kind} == expected,
                "different paired outcomes")
    print(f"{left} to {right} · gained {sorted(b-a)} · lost {sorted(a-b)} · "
          f"{sum(x.get('samePatch', False) for x in result['cases'])} identical retained patches")


if __name__ == "__main__":
    env = {"PATH": os.environ["PATH"]}
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp).resolve()
        repo, suite, truth = prepare(root, env)
        studies = {n: audit(n, root, repo, suite, truth) for n in ARCHIVES}
        archive_checker(root)
        compare(root, repo, suite, env, studies, "first", "repeat")
