"""Replay a pinned, public synthetic study without any account or service."""

from collections import Counter
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess as sp
import tempfile

from calendar_journeys import CALENDAR
from handoff import git
from media_journeys import MEDIA
from product_journeys import COMMUNITY, digest, prepare, require, summarize, validate


# SHA-256 of every named file and the independently retained trial report.
ARCHIVES = {
    "community-twice": (
        "b0978b17b713b6ca459cd3e195b542a80bf8c67a003cc9f03fcf90f3008d0460",
        "33884cb4d1ca795701551bb2105b306ddf10a8d0a7f548690cd4b7d2fac940d4",
    ),
    "media-twice": (
        "67d6593e949222d47c067f9f39c8c8621a2e06bc867339d7b0634a4326c84a9e",
        "d8a0ff165023b0458f95776acb3cdbab4dbfa2a5625e669a5653f9dba3fbe48a",
    ),
    "calendar-twice": (
        "b77d60f1cb107f21da30bc8aca43d1a19e58a4bd8cdec7bea165271399405ff3",
        "cade2c038c91d29dec28bee5aeabba5f43c97e7eb804a8cd7b8d66c4a034e951",
    ),
    "media-flags": (
        "d8842a71f25f524124d02c599193be9454e87bb9d5da760599ace43632fce2b6",
        "b93f95c79433cc09b99f13af6bba88f34e896c81530402dc0aae80124420e3a8",
    ),
    "calendar-flags": (
        "def21dd1ead5138b1813a08a8507c66a8798cbefd7b61bb61913b529ac420f82",
        "7c2c6bb8fef2c4301ac8f5ac22e326658da755169f4b2288abf2b0961b233daa",
    ),
    "calendar-once": (
        "b27439a5f98f9264cb6183eb588926fc83c23ce773e7af26d0aa16a612f6a36d",
        "6f0a58b99ff824a28e92016516e0a64dc807083c2e4fa55da5d948f557750427",
    ),
    "calendar": (
        "d962a1a915b0584f61d70a4c390496dabdccc5b2a23f232a557852c22f8fd986",
        "3491ef48cd508969a11e278a4078d4d68da8e0348ed8f9f5fef57dd6ba0a6062",
    ),
    "media-once": (
        "786a05ea4d62a0654ac688518f3352bf622d49755a7ba9ca0b2cf78e57e3cd30",
        "421be4be52268c0e6b471c226958fc1c79ea96c9c6d3d54ee63f673124e50d55",
    ),
    "once": (
        "e78c2eb0165c543baec04f1e3c705eb5df74d89ec23faa4cd16a92443132bf3f",
        "e8ce3a8a8cd47ccb1df0045c8af12e733f1b9c67fa48a56afdce66a2420f23f1",
    ),
    "once-partial": (
        "14b5c0c7aa6ca74299e245741502c8f14ed080cff20ae430af94c23cb9c6af5b",
        "d286061d150e680daf548a44c0120b90043233fcbec224d2a9bfbd2b0e16e0bf",
    ),
    "media-narrow": (
        "2502949889c74f10a1e77b1bb39d35d63615a83b8dd075095070c3c844491f43",
        "daa4fb345cc04cfe4be16ac9feb5b0d835d5d514755fa9fb0f374d6432fc0594",
    ),
    "narrow": (
        "baf985037e8c9b1f794399f09f2964fb033a3d49b10e29ddc2492a4a2969306d",
        "8506c72b8bf03982ecfeeb04e486a2f95457b550fbc2472b8c2d1bfd8ac3aca0",
    ),
    "lean": (
        "71613135b19082493dceac6007b658a475bcdebf9ec292e2023a5766a99c5171",
        "16c9184d7e5c79a71effa72de73c2591f9756385b5f98a879b7d953cb8d07091",
    ),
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


INCOMPLETE_EXPORT = {"first", "lean", "once-partial"}

ASSIGNMENTS = {
    "community-twice": "0799caf738e7a4bbaa35bc7f88fd43225ce06df790fdd39eb07e3fe0a899d2b0",
    "media-twice": "786d7bd5f885bfde43694a13772dd0455364cd31b770acba5f2623f2f4308b70",
    "calendar-twice": "7ca9756844f95315b67599f28885a28283efe8576d573331ccbaaf178ddb4326",
    "media-flags": "2f941b34ec91e458e754d477cc4be81cb29031bb657bf34dbe366a601b6efcba",
    "calendar-flags": "0c86ed87b655f6dd01183c2cdf96c52146ea0e576f9bf42e080852e8d63e61c1",
    "calendar-once": "cc9916fb1d972bf06ae9b466c1c9d62dcc2bb707c6499b3154950fba76dcc301",
    "calendar": "dc5a2b2742cd060f1434b67691b09427d5aa467e0cef7c25ba58a43f8ed82de0",
    "media-once": "fe899dbfd53d1e65413e776c2ae0e3616920b636e2d7e3074e28cfb3e314c875",
    "once": "63e127747b17d758415ea192dd9ff9cdef0707fed75d10b453d1b509f43b02c0",
    "media-narrow": "5a3587a90086ea9d8ecedc96feecf1ba1534f6986b9b79a8646204750f9801a9",
    "narrow": "00d1c1bc008e5c99a28b469447747b4e4724d4956f4c2d3b0e078a9380658930",
    "handback": "4dc0141e9ba209a62457899c36247122c6d7e0fc823ef4170fb867ccf52a8c7f",
    "choices": "708fc4ff9ea0440bebedf6d5695faf097687b93649c30077978d5b421eb3cce2",
    "repeat": "d7f07b9be5a09fc1629699a2bfb9c5c00a87a4bce65cf8790d8ab075e110de7b",
    "review": "7021889e713ea64bb59d966825df8ea015770dc0bf77baf207a9f634c1d0a2bb",
    "media": "b437bab50ed167fb0228decf262698e5b3848b96f302f6e2df9f1f51c5df254a",
    "media-review": "49abaaac993d7d51fe1f544ce8bd2d96fc73777890f45acf35324fb89678e8f5",
}

DIAGNOSTICS = {
    "community-twice": "01721ebd335aebf01d2ee51dbd9e1b38e2071ab4c80642f2d8001dccd884c5ef",
    "media-twice": "4b2f350401ca9c2201fbeb65fff10cf185ae76e2f0813f2a85fde4cd11b8fdb8",
    "calendar-twice": "f24a4b1bb51fae1b031345331854808ebc8ba825d32795fcad8c1a3623cdea60",
    "media-flags": "3fb00e33b7c5a32746b1d628a954f2cabe30b4645ab18148bda15fde1bcdae12",
    "calendar-flags": "43f342aa2ae1a1173c2852c9c2b93f3d5bad56d75acd7470d830d920f5013d24",
    "calendar-once": "3fecdd74f3f8b6a9e6c376e6a7cbc6cd5b9cf409d507349679a9a6671ccd404f",
    "calendar": "c6e9f5ecaa902e2e9aa3d32c1564a4ed9cd6835b4c29ce4591e048026642861e",
    "media-once": "b9bc39c652a9574645c9e7ffc94aca26a32dd6bcc893a4c5a6fb4704e926c543",
    "once": "a35f325180193fe7bdf0c07686292730ea63d05e308901d42ffde2b780dfeb00",
    "media-narrow": "cb3e54f3f78d7c0d0d016dc196f5b595c78a015183df537cfab89316188251e6",
    "narrow": "d8e63adabd55b70d678c3eb5fe926708c098606009155799940002dd4e4bb7e2",
    "handback": "0b7c7b0a840ef2454a75fc703ceba5533d43f583fedb1b29e955a5aef3f2e21a",
    "choices": "85d7de3654288013fb67e671008b32d714d54d583d0845f8cc1108292d6aa324",
    "repeat": "8408465f0a89069c48612d604c89a854aa54222219877bb50031315299bf1470",
    "review": "b1f073b09d564888b8b7bd4ca45a474a5add4a6d2e3836b39af8eadfe74f0cff",
    "media": "5ba1937a97bb876775a4b0345f54a6388c81529d14818389e347f94405e24cec",
    "media-review": "7b3e953821437d2746e862414e9ad12fa375ec6a3aee3e946c6683a4f7c9db5b"
}


def unchanged_community():
    """Confirm the four-file suggestion has no matching return on this product."""
    from product_journeys import schedule
    checked = 0
    for _, index, defects, _ in schedule(COMMUNITY):
        for i, area in enumerate(COMMUNITY.areas):
            order = (i - index) % len(COMMUNITY.areas)
            faults = [defects, [2] if defects else [], []][order]
            for _, _, text in area.files(faults):
                checked += 1
                require(not any(line.lstrip().startswith("return") and ("&&" in line or "||" in line)
                                for line in text.splitlines()), "possible two-flag return, rerun on Community")
    require(checked == 120, "unexpected community shape")
    print(f"{checked} community file instances checked, no compound direct return.")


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
        print("This run has turn counts only. Ledger verification did not finish.")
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
    usage = None if name in INCOMPLETE_EXPORT else json.loads((target.parent / "usage.json").read_bytes())
    origin = plan["cases"][0]["solve"]["origin"]
    require(re.fullmatch(r"http://127\.0\.0\.1:[0-9]{1,5}", origin), "unexpected archived service")
    validate(plan, suite, truth, origin, study, profile="isa-qwen3-4b")
    totals = summarize(target, plan, report, truth)
    usage_table(usage, plan, report)
    check_deliveries(repo, plan, target, report)
    if name not in INCOMPLETE_EXPORT:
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
    # Use the original first-party sources and module pins, even when the
    # installed guest gains new behavior. No historical Git checkout needed.
    archive = Path(__file__).resolve().parent / "testdata" / "guest-768d0446"
    env = dict(os.environ, GOOS="wasip1", GOARCH="wasm", CGO_ENABLED="0",
               GOWORK="off", GOTOOLCHAIN="go1.27.5")
    sp.run(["go", "build", "-mod=readonly", "-buildvcs=false", "-trimpath", "-ldflags=-s -w",
            "-o", guest.resolve(), "./examples/invitecheck"], cwd=archive, env=env, timeout=600, check=True)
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
    cmd = [Path(".local/bin/ensemble").resolve(), "trial-compare", "--repo", repo, "--suite", suite]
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
    cmd = [Path(".local/bin/ensemble").resolve(), "trial-replay", "--check-files",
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


def followup(root, repo, suite, env, studies, previous, current, expected, gain):
    """Apply the registered rule against the last accepted team."""
    require(gain in (0, 2), "unknown delivery gate")
    compare(root, repo, suite, env, studies, previous, current)
    recheck_omissions(root, repo, suite, env, studies, current)
    before, after = studies[previous], studies[current]
    failed = decision(before, after)
    if gain == 0 and after[0]["accepted"] >= before[0]["accepted"]:
        failed = [f for f in failed if f != "gain"]
    a, b = [sum(x["inputs"] + x["outputs"] for x in
                json.loads((root / n / "usage.json").read_bytes())) for n in (previous, current)]
    print(f"{previous} to {current} · {a} to {b} tokens · unmet requirements {failed}")
    require(failed == expected, "different experimental result")


def group(root, env, study, baselines, expected, later=None):
    """Audit each distinct team once and apply the gate against every baseline."""
    later = later or {}
    names = (*baselines, *expected, *later)
    require(expected and baselines and len(names) == len(set(names)), "overlapping studies")
    work = root / names[0]
    work.mkdir()
    repo, suite, truth = prepare(work, env, study)
    studies = {n: audit(n, root, repo, suite, truth, study) for n in names}
    missions = [r["mission"] for report, _ in studies.values()
                for r in report["cases"] if r.get("mission")]
    require(len(missions) == len(set(missions)), "reused a mission across measurements")
    for baseline in baselines:
        if baseline in FILE_CHECKS:
            recheck_omissions(root, repo, suite, env, studies, baseline)
    for left, right in zip(baselines, baselines[1:]):
        compare(root, repo, suite, env, studies, left, right)
    for name, results in expected.items():
        # Replay against a common anchor. Each additional comparison below
        # uses the same pinned reports and exact sets of accepted requests.
        compare(root, repo, suite, env, studies, baselines[-1], name)
        if name in FILE_CHECKS:
            recheck_omissions(root, repo, suite, env, studies, name)
        require(len(results) == len(baselines), "incomplete comparison")
        for left, failed in zip(baselines, results, strict=True):
            reasons = decision(studies[left], studies[name])
            print(f"{left} to {name} · unmet requirements {reasons}")
            require(reasons == failed, "different experimental result")
        print(f"{name} · passes this product {not any(results)}")

    for current, (previous, required, errors) in later.items():
        followup(root, repo, suite, env, studies, previous, current, errors, required)


LATER_COMMUNITY = {
    "community-twice": ("once", 0, ["retention"]),
}
LATER_CALENDAR = {
    "calendar-twice": ("calendar-once", 0, []),
    "calendar-flags": ("calendar-once", 2, ["gain"]),
}
LATER_MEDIA = {
    "media-twice": ("media-once", 0, []),
    "media-flags": ("media-once", 0, []),
}


COMMUNITY_TRIALS = {
    "once": ([], []),
    "once-partial": ([], []),
    "narrow": ([], []),
    "lean": (["gain"], []),
    "handback": (["gain", "retention", "turns"], ["gain", "retention", "turns"]),
    "choices": (["scope"], ["scope"]),
    "review": ([], []),
}
CALENDAR_TRIALS = {
    "calendar-once": ([],),
}
MEDIA_TRIALS = {
    "media-once": ([],),
    "media-narrow": (["gain"],),
    "media-review": (["gain", "scope"],),
}
# Original names and function calls, sorted as (case ID, path[, function]).
FILE_CHECKS = {
    "community-twice": ([], []),
    "media-twice": ([], []),
    "calendar-twice": ([], []),
    "media-flags": ([], []),
    "calendar-flags": ([], []),
    "calendar-once": ([], []),
    "calendar": ([], []),
    "media-once": ([], []),
    "once": ([], []),
    "once-partial": ([], []),
    "media-narrow": ([], []),
    "narrow": ([], []),
    "lean": ([], []),
    "handback": ([], []),
    "choices": ([("showcase_2_team", "src/showcase/showcase.js")], []),
    "media-review": (
        [("ingest_3_alone", "src/ingest/spaceLeft.js")],
        [(k, "src/canvas/canvas.js", "fits") for k in ("canvas_1_alone", "canvas_1_team")],
    ),
}
PATCHES = {
    "two-findings": "cc1eb4975ac1cd2ebaae8384655f20efda1af47c0bd628762b30e64bf788313f",
    "return-flags": "1d3e2542ccd36c622548bdff979bb5ada407108db4039b1e50a0f6d8c00be11a",
    "one-report": "fbbc4b3ff740214abbba7363258ebd66cdd86432763fe05ddc958c68052a1e20",
    "narrow-choices": "7d240a58a22267a5d60eceed687ce4a521b2c73717674a1d4a8c950211dceda5",
    "smaller-assembly": "1656e33a19f2165094a067a3529954c996f8bb7cd2e1940df4c1ee4c88965283",
    "handback": "3014072d209900a74deedc90f307ebddc0c7e8ed92cce433cf87f43241334a51",
    "review-choices-frozen": "2facc2a1f37a1b05167c734bfe0c90d20d56d905e4852a42355769ff61cf4dcc",
    "review-first": "9630bfe5c2248ebf117f2fbb4411f1e20d0c77cbee190ef7a6efa73eb2c277d7",
}


if __name__ == "__main__":
    env = {"PATH": os.environ["PATH"]}
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp).resolve()
        archive_checker(root)
        unchanged_community()
        community = ("first", "repeat")
        media = ("media",)
        calendar = ("calendar",)
        candidates = [*COMMUNITY_TRIALS, *MEDIA_TRIALS, *CALENDAR_TRIALS,
                      *LATER_COMMUNITY, *LATER_CALENDAR, *LATER_MEDIA]
        names = [*community, *media, *calendar, *candidates]
        require(len(names) == len(set(names)) and set(ARCHIVES) == set(names)
                and set(DIAGNOSTICS) == set(ASSIGNMENTS) == set(names) - INCOMPLETE_EXPORT, "unexamined trials")
        require(set(FILE_CHECKS) == (set(candidates) - {"review"}) | set(calendar), "unexamined changes")
        for patch, sha in PATCHES.items():
            require(digest(Path(f"docs/results/{patch}.patch")) == sha, "changed experiment")
        group(root, env, COMMUNITY, community, COMMUNITY_TRIALS, LATER_COMMUNITY)
        group(root, env, MEDIA, media, MEDIA_TRIALS, LATER_MEDIA)
        group(root, env, CALENDAR, calendar, CALENDAR_TRIALS, LATER_CALENDAR)
