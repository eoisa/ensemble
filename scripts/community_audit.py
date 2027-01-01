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
from media_journeys import MEDIA
from product_journeys import COMMUNITY, digest, prepare, require, summarize, validate


# SHA-256 of every named file and the independently retained trial report.
ARCHIVES = {
    "handback": (
        "15dffd2368db556ad9871e85549c9ed5d20f7277adbfaeb994474ca9a61bb7e6",
        "272519c94ace3a00cae0fe106b9e98ab687fe1e15241c51f8767cb5e8a91665c",
    ),
    "choices": (
        "0f31c47d20b86423a910e8525d7014ccd7836180fd1bf827ef746b10f2353f8d",
        "def400cfb577f5c7f84250b3d3b5868905932d532ea205386c205508f4499392",
    ),
    "first": (
        "f1f7bb8044bb174c66fb9c377fc694819ea168f3971a1b9913a80cb0c0fbab42",
        "d14b51e1bfb660c16cb8e5ff8f3d223203410ff90f149d262134ed9c81d9ad41",
    ),
    "repeat": (
        "c2c9fa191b5aed6baefe9920d2631af03d20c5a9cc070cc73934cab3aeaa807c",
        "aa0a7c5f7ba54adb3fbdffe7d0c5550faf0253a899e9456e90ff86381fed53d9",
    ),
    "review": (
        "b4657f9ffa63497ff75e7a2fc6de18f7b786cd68b0be6335986eca69f329f030",
        "8c68ef697d0f535421caf503264fb104d186dacdf05e9cdef3884248e7ead869",
    ),
    "media": (
        "0b8156aa908fe22843843c20f2c4333f2cd2294b9cb6e09991da1e35af3d3f17",
        "949f542e7f212500721fa2a5bf1f295788986533d9a8c44080d4544e3436c6b4",
    ),
    "media-review": (
        "05579dd9b5d43fe1ac70b1873b401d63d6bacc6fd87134a963ae748c2602e16e",
        "8bd579c51780b4c2c1fa8519211fcc96bb9984b0fbf26a3ed1c00da0d28d50c9",
    ),
}

NAME = re.compile(r"(?:usage\.json|plan\.json|report\.json|case-(?:0[1-9]|1[0-8])\.(?:bundle|patch|json))")


ASSIGNMENTS = {
    "handback": "4dc0141e9ba209a62457899c36247122c6d7e0fc823ef4170fb867ccf52a8c7f",
    "choices": "708fc4ff9ea0440bebedf6d5695faf097687b93649c30077978d5b421eb3cce2",
    "repeat": "d7f07b9be5a09fc1629699a2bfb9c5c00a87a4bce65cf8790d8ab075e110de7b",
    "review": "7021889e713ea64bb59d966825df8ea015770dc0bf77baf207a9f634c1d0a2bb",
    "media": "b437bab50ed167fb0228decf262698e5b3848b96f302f6e2df9f1f51c5df254a",
    "media-review": "49abaaac993d7d51fe1f544ce8bd2d96fc73777890f45acf35324fb89678e8f5",
}

DIAGNOSTICS = {
    "handback": "0b7c7b0a840ef2454a75fc703ceba5533d43f583fedb1b29e955a5aef3f2e21a",
    "choices": "85d7de3654288013fb67e671008b32d714d54d583d0845f8cc1108292d6aa324",
    "repeat": "8408465f0a89069c48612d604c89a854aa54222219877bb50031315299bf1470",
    "review": "b1f073b09d564888b8b7bd4ca45a474a5add4a6d2e3836b39af8eadfe74f0cff",
    "media": "5ba1937a97bb876775a4b0345f54a6388c81529d14818389e347f94405e24cec",
    "media-review": "7b3e953821437d2746e862414e9ad12fa375ec6a3aee3e946c6683a4f7c9db5b"
}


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


def audit(name, root, repo, suite, truth, study):
    print(name, flush=True)
    target = root / name / "result"
    target.mkdir(parents=True)
    snapshot(Path("docs/results/community") / name, ARCHIVES[name], target)
    plan = json.loads((target / "plan.json").read_bytes())
    report = json.loads((target / "report.json").read_bytes())
    usage = None if name == "first" else json.loads((target.parent / "usage.json").read_bytes())
    origin = plan["cases"][0]["solve"]["origin"]
    require(re.fullmatch(r"http://127\.0\.0\.1:[0-9]{1,5}", origin), "unexpected archived service")
    validate(plan, suite, truth, origin, study)
    totals = summarize(target, plan, report, truth)
    usage_table(usage, plan, report)
    check_deliveries(repo, plan, target, report)
    if name != "first":
        from journey_diagnostics import check
        notes = Path(f"docs/results/community-{name}-diagnostics.json")
        require(digest(notes) == DIAGNOSTICS[name], "unrecognized diagnostic archive")
        from journey_returns import check as check_history
        history = Path(f"docs/results/community-{name}-assignments.json")
        require(digest(history) == ASSIGNMENTS[name], "unrecognized assignment history")
        observed = json.loads(notes.read_bytes())
        print("Builder stop review", check(target / "report.json", observed))
        print("File reassignments", check_history(target / "report.json", observed, json.loads(history.read_bytes())))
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


def time_result(report, row, cases, key):
    """Independently reproduce the time per acceptance from the original reports."""
    from statistics import median
    all_cases = report["cases"]
    launched = [x for x in all_cases if x.get("mission")]
    times = [c["missionMillis"] for c in launched]
    expected = dict(missions=len(launched), sumMillis=sum(times), medianMillis=median(times),
                    p95Millis=None, millisPerAcceptance=sum(times)/report["accepted"]
                    if report["accepted"] else None)
    for status in ("accepted", "stopped", "withheld"):
        expected[status+"Millis"] = sum(x["missionMillis"] for x in launched if x["status"] == status)
    require(len(times) == 18 and row["recordedTime"] == expected
            and all(x[key+"Millis"] == y["missionMillis"] and x["id"] == y["id"]
                    for x, y in zip(cases, all_cases, strict=True)), "different elapsed time or control")
    print(f"{key} · {len(times)} timed missions · {sum(times):,} ms including stops · "
          f"median {median(times):,.1f} ms")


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
        time_result(report, row, result["cases"], side)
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


def recheck_omissions(root, repo, suite, env, studies, name):
    """Repeat the owner's check for edits or calls that may be redundant."""
    cmd = [Path(".local/bin/isa").resolve(), "trial-replay", "--check-files",
           "--repo", repo, "--suite", suite, "--results", root / name / "result",
           "--report-sha256", ARCHIVES[name][1]]
    data = json.loads(sp.check_output(cmd, env=env, cwd=root, timeout=900))
    good = {c["id"]: c for c in studies[name][0]["cases"] if c["status"] == "accepted"}
    seen, removable, calls = set(), [], []
    require(data["reportSHA256"] == ARCHIVES[name][1] and data["replayed"] == len(good),
            "different review")
    for record in data["fileChecks"]:
        k = record["id"]
        require(k not in seen and k in good and record["patchSHA256"] == good[k]["patchSHA256"],
                "missing or repeated review")
        seen.add(k)
        paths = {f["omitted"] for f in record["files"]}
        require(0 < len(paths) == len(record["files"]) <= 4, "ambiguous file checks")
        for f in record["files"]:
            require(("privatePassed" in f) == f["protectedPassed"] and
                    f["stillPasses"] is (f["protectedPassed"] and f.get("privatePassed")),
                    "missing owner check")
            if f["stillPasses"]:
                removable.append((k, f["omitted"]))
            if "removedDirectCall" in f:
                calls.append((k, f["omitted"], f["removedDirectCall"]))
    require(seen == good.keys(), "not every acceptance was checked")
    print(f"{name} · both suites still pass without the edits to {removable}")
    print(f"{name} · removed calls {calls}")
    expected_removals, expected_calls = FILE_CHECKS[name]
    require(sorted(removable) == expected_removals, "changed result when leaving out a file")
    require(sorted(calls) == expected_calls, "changed helper call review")


def decision(before, after):
    """Apply the registered delivery and turn rules after both study audits."""
    a, _ = before
    b, totals = after
    old, new = accepted(a), accepted(b)
    require(old and len(old) == a["accepted"] and len(new) == b["accepted"],
            "invalid baseline or delivery counts")
    # Reject even if extra gains happen to offset a specific loss.
    rules = {
        "gain": len(new) >= len(old) + 2,
        "retention": not (old - new),
        "scope": totals["exact"] == len(new),
        "turns": b["modelTurns"] * len(old) * 10 <= a["modelTurns"] * len(new) * 11,
    }
    return [name for name, passed in rules.items() if not passed]


def group(root, env, study, baselines, expected):
    """Audit each distinct team once and apply the gate against every baseline."""
    names = (*baselines, *expected)
    require(expected and baselines and len(names) == len(set(names)), "overlapping studies")
    work = root / names[0]
    work.mkdir()
    repo, suite, truth = prepare(work, env, study)
    studies = {n: audit(n, root, repo, suite, truth, study) for n in names}
    missions = [r["mission"] for report, _ in studies.values()
                for r in report["cases"] if r.get("mission")]
    require(len(missions) == len(set(missions)), "reused a mission across measurements")
    for left, right in zip(baselines, baselines[1:]):
        compare(root, repo, suite, env, studies, left, right)
    for name, results in expected.items():
        # Replay against a common anchor. Each additional comparison below
        # uses the same pinned reports and exact sets of accepted requests.
        compare(root, repo, suite, env, studies, baselines[-1], name)
        if name in FILE_CHECKS:
            recheck_omissions(root, repo, suite, env, studies, name)
        for left, failed in zip(baselines, results, strict=True):
            reasons = decision(studies[left], studies[name])
            print(f"{left} to {name} · unmet requirements {reasons}")
            require(reasons == failed, "different experimental result")
        print(f"{name} · passes this product {not any(results)}")


COMMUNITY_TRIALS = {
    "handback": (["gain", "retention", "turns"], ["gain", "retention", "turns"]),
    "choices": (["scope"], ["scope"]),
    "review": ([], []),
}
MEDIA_TRIALS = {
    "media-review": (["gain", "scope"],),
}
# Original names and function calls, sorted as (case ID, path[, function]).
FILE_CHECKS = {
    "handback": ([], []),
    "choices": ([("showcase_2_team", "src/showcase/showcase.js")], []),
    "media-review": (
        [("ingest_3_alone", "src/ingest/spaceLeft.js")],
        [(k, "src/canvas/canvas.js", "fits") for k in ("canvas_1_alone", "canvas_1_team")],
    ),
}
PATCHES = {
    "handback": "3014072d209900a74deedc90f307ebddc0c7e8ed92cce433cf87f43241334a51",
    "review-choices-frozen": "2facc2a1f37a1b05167c734bfe0c90d20d56d905e4852a42355769ff61cf4dcc",
    "review-first": "9630bfe5c2248ebf117f2fbb4411f1e20d0c77cbee190ef7a6efa73eb2c277d7",
}


if __name__ == "__main__":
    env = {"PATH": os.environ["PATH"]}
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp).resolve()
        archive_checker(root)
        community = ("first", "repeat")
        media = ("media",)
        candidates = [*COMMUNITY_TRIALS, *MEDIA_TRIALS]
        names = [*community, *media, *candidates]
        require(len(names) == len(set(names)) and set(ARCHIVES) == set(names)
                and set(DIAGNOSTICS) == set(ASSIGNMENTS) == set(names) - {"first"}, "unexamined trials")
        require(set(FILE_CHECKS) == set(candidates) - {"review"}, "unexamined changes")
        for patch, sha in PATCHES.items():
            require(digest(Path(f"docs/results/{patch}.patch")) == sha, "changed experiment")
        group(root, env, COMMUNITY, community, COMMUNITY_TRIALS)
        group(root, env, MEDIA, media, MEDIA_TRIALS)
