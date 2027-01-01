"""Run local product jobs and replay completed candidates without a model."""
from collections import Counter
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess as sp
import sys
import tempfile
import time

from handoff import cli, git, require
from mission_cases import cases


def digest(data):
    return hashlib.sha256(data).hexdigest()


def canonical(obj):
    return json.dumps(obj, sort_keys=True, ensure_ascii=False, separators=(",", ":")).encode()


def write(path, data):
    path.write_bytes(canonical(data) + b"\n")
    return path


def sources():
    jobs = cases()
    require(len(jobs) == len(set(c["name"] for c in jobs)) == 24, "expected 24 distinct jobs")
    require(Counter(c["group"] for c in jobs) == dict(single=6, paired=6, research=6, survey=6),
            "unexpected mix of requests")
    for case in jobs:
        if case["group"] == "research" or not case.get("reserve"):
            continue
        if case["group"] == "survey":
            area, = [a for a in case["plan"]["areas"] if a["group"] == case["expected"]]
            checks = area["checks"]
        else:
            checks = case["source"]["checks"]
        groups = [checks["cases"], case["reserve"]]
        seen = set()
        for tests in groups:
            args = {canonical(t["args"]) for t in tests}
            require(2 <= len(tests) == len(args) <= 96 and not seen & args
                    and len({canonical(t["expect"]) for t in tests}) > 1, "bad split for " + case["name"])
            seen |= args
    return jobs


def launch_survey(env, directory, case):
    repo = directory / "repo"
    repo.mkdir()
    (repo / "src").mkdir()
    for path, code in case["files"].items():
        require(re.fullmatch(r"src/[a-z]+\.js", path), "unexpected fixture path")
        (repo / path).write_text(code)
    (repo / "untouched.md").write_text("Excluded file\n")
    git(repo, "init", "-q", "--template=", "--object-format=sha1", "-b", "main")
    git(repo, "add", "--all")
    git(repo, "-c", "user.name=Sample", "-c", "user.email=demo@ensemble.invalid", "commit", "-qm",
        "First session", stamp="1700000000 +0000")
    base = git(repo, "rev-parse", "HEAD")
    args = ["--repo", repo, "--commit", base]
    plan = write(directory / "survey.json", case["plan"])
    source = directory / "chosen.json"
    rec = cli(env, "snapshot", "prepare", *args, "--portfolio", "--out", source, plan)
    selection = rec["selection"]
    require(selection.get("selected", "") == case["expected"]
            and len(selection["areas"]) == 2 and rec["base"] == base,
            "the independent priority check failed for " + case["name"])
    write(directory / "survey-result.json", rec)
    if not case["expected"]:
        require(rec["action"] == "no_change" and not source.exists(), "unexpected upload file")
        return rec, None
    prepared = json.loads(source.read_text())
    area, = [a for a in case["plan"]["areas"] if a["group"] == case["expected"]]
    path = area["checks"]["path"]
    require(digest(source.read_bytes()) == rec["sha256"]
            and prepared["files"] == {path: case["files"][path]}
            and prepared["checks"] == area["checks"], "unexpected upload contents")
    return rec, prepared


def graded(env, root, source, change, suffix):
    patch = root / (suffix + ".patch")
    patch.write_text(change)
    input_file = write(root / (suffix + ".json"), source)
    p = sp.run(["ensemble", "evaluate", input_file, patch], env=env, capture_output=True, timeout=30)
    if not p.stdout:
        raise RuntimeError("no independent grade for " + root.name + " " + suffix + " " + p.stderr[:160].decode())
    grade = json.loads(p.stdout)
    require((p.returncode == 0) == grade["verified"]
            and grade["patch"] == digest(patch.read_bytes())
            and grade["scores"]["total"] == len(source["checks"]["cases"]), "invalid checker result")
    return grade


def recheck(env, root, case, source, change):
    # The second set of tuples appears only here. Never import it, use it
    # to suggest a repair or retry a mission after this point.
    primary = graded(env, root, source, change, "protected")
    reserve = dict(source, checks=dict(source["checks"], cases=case["reserve"]))
    extra = graded(env, root, reserve, change, "reserve")
    require(primary["checker"] == extra["checker"] and primary["candidate"] == extra["candidate"]
            and primary["base"] == extra["base"] and primary["checks"]["digest"] != extra["checks"]["digest"],
            "cross-check did not use the same source, patch and checker against new inputs")
    return primary, extra

def run_code(env, root, case, forum, rec):
    repo, bundle = root / "repo", root / "change.bundle"
    options = ["solve", "--repo", repo, "--commit", rec["base"], "--portfolio", root / "survey.json",
               "--out", bundle, "--run-id", "trial-" + case["name"] + ("-board" if forum else "-quiet")]
    if forum:
        options.append("--team-only")
    preview = cli(env, *options, case["goal"])
    if not case["expected"]:
        require(preview["action"] == "no_change" and "approval" not in preview and not bundle.exists(),
                "unexpected attempt to change the product")
        return None
    require(dict(preview["source"], action="created") == rec and preview["goal"] == case["goal"] and preview["teamOnly"] == forum
            and preview["origin"] == env["ENSEMBLE_ORIGIN"] and preview["profile"] == "ensemble-qwen3-4b",
            "local launch terms changed")
    # Only for a locally generated exercise in the pilot's socket-only database.
    result = sp.run(["ensemble", *options, "--approve", preview["approval"], case["goal"]],
                    env=env, capture_output=True, timeout=360, text=True)
    mid, = re.findall(r"/#mission/(mission_[a-z2-7]+)", result.stderr)
    detail = cli(env, "status", mid)
    if detail["mission"]["state"] != "delivered":
        require(result.returncode != 0 and not bundle.exists(), "bundle before delivery")
        return detail
    require(result.returncode == 0, "could not export approved change")
    receipt = json.loads(result.stdout)
    require(receipt["mission"] == mid and receipt["verified"] and receipt["selection"] == rec["selection"]
            and receipt["sourceSHA256"] == rec["sha256"] and receipt["parent"] == rec["base"]
            and receipt["bundleSHA256"] == digest(bundle.read_bytes()), "unexpected bundle receipt")
    verify_bundle(root, rec, receipt, cli_bytes(env, "patch", mid))
    return detail


def cli_bytes(env, *args):
    return sp.check_output(["ensemble", *args], env=env, timeout=30)


def verify_bundle(root, rec, receipt, change):
    repo, copy = root / "repo", root / "inspector"
    diff = root / "export.patch"
    diff.write_bytes(change)
    require(digest(change) == receipt["patchSHA256"] and not git(repo, "status", "--porcelain")
            and git(repo, "rev-parse", "HEAD") == rec["base"], "base or diff changed")
    git(root, "clone", "-q", "--template=", "--no-hardlinks", "--no-checkout", repo, copy)
    git(copy, "read-tree", rec["base"])
    git(copy, "apply", "--cached", diff)
    tree = git(copy, "write-tree")
    git(copy, "bundle", "verify", root / "change.bundle")
    git(copy, "fetch", "-q", "--no-tags", root / "change.bundle", receipt["ref"])
    git(copy, "fsck", "--strict", "--no-dangling")
    require(git(copy, "rev-list", "--parents", "--max-count=1", "FETCH_HEAD")
            == receipt["commit"] + " " + rec["base"] and git(copy, "rev-parse", "FETCH_HEAD^{tree}") == tree,
            "the exported tree differs from the verified patch")
    write(root / "receipt.json", receipt)


def launch(env, root, case, forum):
    if case["group"] == "survey":
        receipt, source = launch_survey(env, root, case)
        return source, run_code(env, root, case, forum, receipt)
    source = case["source"]
    if source:
        path = write(root / "product.json", source)
        sid = cli(env, "import", "--sha256", digest(path.read_bytes()), path)["id"]
        env = dict(env, ENSEMBLE_SNAPSHOT=sid)
    mode = "--report" if case["group"] == "research" else "--change"
    mid = cli(env, "run", "--device", mode, *(["--team-only"] if forum else []), case["goal"])["id"]
    try:
        sp.run(["ensemble", "watch", mid], env=env, stdout=sp.DEVNULL, stderr=sp.PIPE, timeout=240, check=False)
    except sp.TimeoutExpired:
        cli(env, "stop", mid)
    return source, cli(env, "status", mid)

def inspect_change(env, root, case, source, detail):
    mission = detail["mission"]
    mid = mission["id"]
    artifacts = {a["id"]: a for a in detail["artifacts"]}
    change = cli_bytes(env, "patch", mid)
    patch = artifacts[mission["candidate"]]
    final, = [v for v in artifacts.values() if v["kind"] == "verdict" and v.get("passed")
              and v.get("verifies") == patch["id"] and v["hash"] == patch["hash"]]
    require(patch["body"].encode() == change and patch["kind"] == "patch"
            and final["author"] != patch["author"] and final["revision"] == patch["revision"] == 1
            and patch["paths"] == [source["checks"]["path"]], "missing matching verdict")
    links = patch.get("parts", [])
    components = []
    actors = {final["author"], patch["author"]}
    for link in links:
        partial, proof = artifacts[link["patch"]], artifacts[link["verdict"]]
        require(proof["kind"] == "verdict" and proof["verifies"] == partial["id"]
                and partial["kind"] == "patch" and partial["hash"] == proof["hash"]
                and partial["base"] == patch["base"] and not proof.get("passed")
                and partial["paths"] == patch["paths"], "component missing or unchecked")
        actors.update((proof["author"], partial["author"]))
        components.append(dict(patch=partial["body"], scores=proof.get("scores")))
    require(len(actors) == 2 + 2 * len(links)
            and (not links or (len(links) == 2 and case["group"] == "paired")), "unexpected assembly")
    primary, extra = recheck(env, root, case, source, patch["body"])
    require(primary["verified"] and primary["scores"] == final["scores"]
            and primary["candidate"] == patch["hash"] and primary["base"] == patch["base"]
            and primary["checks"] == mission["checks"], "protected result did not reproduce")
    return dict(patch=patch["body"], scores=primary["scores"], reserve=extra["scores"],
                parts=components, result="pass" if extra["verified"] else "reserve_failure")


def repair_activity(requests, detail):
    """Match two proposals to one sealed menu, distinct checks and the selected change."""
    tasks = {a["id"]: a for a in detail["tasks"]}
    artifacts = {a["id"]: a for a in detail["artifacts"]}
    assisted = {r["attempt"]: r for r in requests if r["request"].get("repairs")}
    patches = [a for a in artifacts.values() if a["kind"] == "patch" and a["author"] in assisted]
    events = Counter(e["actor"] for e in detail["events"] if e["kind"] == "repair.compared")
    selected = detail["mission"].get("candidate") if detail["mission"]["state"] == "delivered" else None
    included = {selected}
    if selected:
        included.update(p["patch"] for p in artifacts[selected].get("parts", []))
    row = dict(menus=len(assisted), menuPatches=len(patches), comparisons=0, comparedGrades=0, secondUsed=0)
    for author, receipt in assisted.items():
        made = [p for p in patches if p["author"] == author]
        if len(made) <= 1:
            continue
        require(len(made) == 2 and events.pop(author, 0) == 1, "unaccounted comparison")
        builder = tasks[receipt["task"]]
        require(builder["role"] == "builder" and builder["attempt"] == author
                and all(p["task"] == builder["id"] and not p.get("parts") for p in made)
                and made[0]["hash"] != made[1]["hash"] and made[0]["base"] == made[1]["base"]
                and builder["artifact"] in {p["id"] for p in made}, "comparison changed author or source")
        first, second = sorted(made, key=lambda a: a["id"] != builder["artifact"])
        menu = receipt["request"]["repairs"]
        choices, reviewers = [], {author}
        for patch in (first, second):
            label = re.search(r" · Option ([1-8])$", patch["title"])
            require(label and int(label[1]) <= len(menu), "unknown option")
            choices.append(int(label[1]))
            option = menu[choices[-1] - 1]
            require(patch["paths"] == [option["path"]], "proposal used a different file")
            # Whole-file hunks in these controls use spaces, terminated
            # statements and the original quote style. Remove indent only.
            body = patch["body"].splitlines()[3:]
            removed = [i for i, line in enumerate(body, 1) if line.startswith("-")]
            added = [line[1:].lstrip(" \t").encode() for line in body if line.startswith("+")]
            require(removed == [option["line"]] and len(added) == 1
                    and len(added[0]) == option["bytes"] and digest(added[0]) == option["digest"],
                    "comparison changed the offered statement")
            checks = [t for t in tasks.values() if t["role"] == "verifier" and t["artifact"] == patch["id"]]
            require(len(checks) == 1 and checks[0]["parent"] == builder["parent"], "missing verification assignment")
            grades = [v for v in artifacts.values() if v["kind"] == "verdict" and v["verifies"] == patch["id"]]
            require(len(grades) <= 1, "duplicate grade")
            for proof in grades:
                require(proof["task"] == checks[0]["id"] and proof["hash"] == patch["hash"]
                        and proof["author"] == checks[0]["attempt"] and proof["author"] not in reviewers,
                        "dependent or unrelated comparison grade")
                reviewers.add(proof["author"])
                row["comparedGrades"] += 1
        require(choices[0] != choices[1] and menu[choices[0] - 1].get("also") == choices[1]
                and (first["id"] not in included or second["id"] not in included), "unsealed or combined pair")
        row["comparisons"] += 1
        if second["id"] in included:
            row["secondUsed"] += 1
    require(not events, "missing compared patches")
    return row


def local_usage(mission, ledger, requests, *, count_invalidated=False):
    """Match every approved local attempt to a charge, even when a sibling stopped the team."""
    turns = [c for c in ledger if c["provider"] == "local/ensemble-qwen3-4b"]
    attempts = [item["attempt"] for item in requests]
    require(len(turns) == len(set(attempts)) == len(attempts) == mission["deviceTurns"]
            and {c["attempt"] for c in turns} == set(attempts), "model usage missing from ledger")
    invalidated = 0
    inputs = 0
    outputs = 0
    for charge in turns:
        void = charge.get("reference") == "unpaid local attempt invalidated"
        if count_invalidated and void:
            require(mission["state"] in ("failed", "blocked") and charge["state"] == "settled"
                    and charge["charged"] == charge["reserved"] == 0
                    and "input" not in charge and "output" not in charge, "unexpected invalidated turn")
            invalidated += 1
            continue
        require(not void and all(type(charge.get(k)) is int and charge[k] > 0 for k in ("input", "output")),
                "model usage missing from ledger")
        inputs += charge["input"]
        outputs += charge["output"]
    result = dict(calls=len(turns), inputs=inputs, outputs=outputs)
    if count_invalidated:
        result.update(invalidated=invalidated, metered=len(turns) - invalidated)
    return result


def measure(call, root, goal, forum, detail, verify_requests, verify_discussion, *, count_invalidated=False):
    """Match the finished mission, usage ledger, worker inputs and discussion."""
    mission = detail["mission"]
    mid = mission["id"]
    for field in ("expenses", "artifacts", "messages", "tasks"):
        cursor = detail["next"].get(field)
        while cursor:
            page = call(field, mid, cursor)
            detail[field].extend(page["items"])
            cursor = page.get("next")
        detail["next"][field] = ""
    write(root / "detail.json", detail)
    ledger = detail["expenses"]
    require(mission["goal"] == goal and mission["mode"] == "local"
            and mission["localModel"] == "ensemble-qwen3-4b" and mission["slots"] == 2
            and not mission["publish"] and not mission["spent"] and not mission["held"]
            and not detail.get("effects") and mission["revision"] == 1
            and bool(mission.get("teamOnly")) == bool(mission.get("forum")) == forum
            and mission["state"] not in ("running", "paused")
            and all(c["state"] == "settled" and c["charged"] == c["reserved"] == 0 for c in ledger),
            "mission crossed a trial boundary or left work open")
    receipts = verify_requests(call, mid, detail, root / "requests.json")
    verify_discussion(call, mid, detail, 1, root)
    requests = json.loads((root / "requests.json").read_text())
    row = repair_activity(requests, detail)
    require(0 < mission["deviceTurns"] == receipts["approved"] <= 96, "missing model activity")
    usage = local_usage(mission, ledger, requests, count_invalidated=count_invalidated)
    row.update(**usage, assignments=detail["counts"]["total"],
               posts=sum(e["kind"] in {"forum.finding", "forum.challenge"} for e in detail["events"]),
               postReads=receipts["selectedPosts"], judgments=sum(a["kind"] == "verdict" for a in detail["artifacts"]))
    return row


def record(env, directory, case, forum, verify_requests, verify_sources, verify_discussion):
    def call(*args):
        return cli(env, *args)

    root = directory / (case["name"] + ("-board" if forum else "-quiet"))
    root.mkdir()
    control = case["group"] == "survey" and not case["expected"]
    before = call("status") if control else None
    start = time.monotonic()
    source, detail = launch(env, root, case, forum)
    ms = round(1000 * (time.monotonic() - start))
    row = dict(name=case["name"], forum=forum, ms=ms)
    if control:
        after = call("status")
        require(before["cursor"] == after["cursor"] and before["missions"] == after["missions"]
                and source is None and detail is None, "control unexpectedly authorized work")
        return dict(row, result="no_change")
    mission = detail["mission"]
    row.update(measure(call, root, case["goal"], forum, detail, verify_requests, verify_discussion))
    if mission["state"] != "delivered":
        return dict(row, result=mission["state"])
    if case["group"] == "research":
        require(not mission.get("candidate") and not any(a["kind"] == "patch" for a in detail["artifacts"]),
                "read-only task produced a change")
        choice = verify_sources(call, detail)
        return dict(row, choice=choice, result="pass" if choice == case["expected"] else "wrong_check")
    return dict(row, **inspect_change(env, root, case, source, detail))


def schedule(jobs):
    # Alternate which team sees the brief first. Threads are never shared.
    for i, case in enumerate(jobs):
        if case["group"] == "survey" and not case["expected"]:
            yield case, False
        else:
            for forum in (bool(i % 2), not bool(i % 2)):
                yield case, forum


def new_schedule(parts=(), *, validation=False, alternatives=False, comparisons=False, fieldwork=False):
    require(not parts or list(parts) in (["first"], ["second"]), "invalid product split")
    if fieldwork:
        from field_cases import sample
        pinned = "9f9c593356806623270a149ee0a619490d48690706b73537117fd7383b578623"
    elif comparisons:
        from comparison_cases import sample
        pinned = "2d399cc5b8d68fc8a49e51c1a5d04969c32f9b3a4b628c9b2bd35873a15b6e2b"
    elif alternatives:
        from alternative_cases import sample
        pinned = "170ec81cfdb5b0049e424cf76535c128db5215c64c0d5ddc9b5aaf7eb5f8962d"
    elif validation:
        from retry_cases import sample
        pinned = "59fd64dbd84637b72b2a1f929d21aba5136b51e1564969e384a7b503196c0391"
    else:
        from new_products import sample
        pinned = "eca854ad83540761fb9db260e5fef8e86af289e4fec06cead9301fce0245bf37"
    jobs = list(sample())
    identity = digest(canonical(jobs))
    require(identity == pinned, "unexpected new product suite")
    settings = [(case, forum) for first in (True, False) for case, forum, earlier in jobs
                if earlier == first and (not parts or first == (parts[0] == "first"))]
    for case, _ in settings:
        seen = set()
        for tests in [case["source"]["checks"]["cases"], case["reserve"]]:
            args = {canonical(t["args"]) for t in tests}
            require(2 <= len(tests) == len(args) <= 96 and not seen & args
                    and len({canonical(t["expect"]) for t in tests}) > 1, "invalid split for " + case["name"])
            seen |= args
    return settings, identity


def plan(new=False, part=(), *, validation=False, alternatives=False, comparisons=False, fieldwork=False):
    if validation or alternatives or comparisons or fieldwork:
        require(sum((new, validation, alternatives, comparisons, fieldwork)) == 1, "choose one suite")
        return new_schedule(part, validation=validation, alternatives=alternatives, comparisons=comparisons, fieldwork=fieldwork)
    if new:
        return new_schedule(part)
    jobs = sources()
    return schedule(jobs), digest(canonical(jobs))


def run(env, out, verify_requests, verify_sources, verify_discussion, new=False, part=(), *, validation=False, alternatives=False, comparisons=False, fieldwork=False):
    settings, identity = plan(new, part, validation=validation, alternatives=alternatives, comparisons=comparisons, fieldwork=fieldwork)
    root = out.resolve()
    print("Frozen questions and inputs", identity, flush=True)
    records = root / "missions.ndjson"
    with records.open("xb") as file:
        for i, (case, forum) in enumerate(settings, 1):
            row = record(env, root, case, forum, verify_requests, verify_sources, verify_discussion)
            file.write(canonical(dict(row, suite=identity)) + b"\n")
            file.flush()
            print(i, case["name"], "board" if forum else "quiet", row["result"], row.get("calls", 0), "calls", flush=True)

def validate(row, case, forum, identity):
    # The export is intentionally narrow. No model responses, account
    # identities, post bodies, transient paths or attempt IDs are accepted.
    group = case["group"]
    keys = {"suite", "name", "forum", "result", "ms"}
    require(row["suite"] == identity and row["name"] == case["name"] and row["forum"] is forum
            and type(row["ms"]) is int and 0 < row["ms"] < 1000000, "wrong case or order")
    if group == "survey" and not case["expected"]:
        require(set(row) == keys and row["result"] == "no_change", "unexpected control result")
        return
    counts = {"calls", "inputs", "outputs", "assignments", "posts", "postReads", "judgments"}
    require(all(type(row[k]) is int and row[k] >= 0 for k in counts)
            and 1 <= row["calls"] <= 96 and min(row["inputs"], row["outputs"], row["assignments"]) > 0
            and (forum or row["postReads"] == row["posts"] == 0), "invalid accounting")
    keys |= counts
    if "menus" in row:
        keys.update(("menus", "menuPatches"))
        pairs = 0
        if "comparisons" in row:
            metrics = {"comparisons", "comparedGrades", "secondUsed"}
            keys |= metrics
            require(all(type(row[k]) is int and row[k] >= 0 for k in metrics), "incorrect comparison counts")
            pairs = row["comparisons"]
            require(isinstance(row.get("parts", []), list)
                    and row["secondUsed"] <= min(pairs, 2 if row.get("parts") else 1, row["comparedGrades"])
                    and row["comparedGrades"] <= min(row["judgments"], 2 * pairs)
                    and (not row["secondUsed"] or row["result"] in {"pass", "reserve_failure"}),
                    "unverified second proposal")
        require(type(row["menus"]) is int and type(row["menuPatches"]) is int
                and 0 <= pairs <= row["menus"] <= row["calls"]
                and 2 * pairs <= row["menuPatches"] <= row["menus"] + pairs, "impossible menu count")
    if row["result"] in {"blocked", "failed", "stopped", "cancelled"}:
        require(set(row) == keys, "undelivered candidate counted")
        return
    if group == "research":
        require(set(row) == keys | {"choice"} and row["judgments"] == 0
                and row["choice"] in {None, "destination", "activation", "experiment", "denials", "rate_1", "rate_2"}
                and row["result"] == ("pass" if row["choice"] == case["expected"] else "wrong_check"),
                "incorrect recommendation grade")
        return
    parts = row["parts"]
    require(set(row) == keys | {"patch", "scores", "reserve", "parts"}
            and row["result"] in {"pass", "reserve_failure"} and type(parts) is list
            and len(parts) in ((0, 2) if group == "paired" else (0,))
            and row["judgments"] > len(parts), "incorrect candidate shape")
    for item in [*parts, row]:
        require((item is row or set(item) == {"patch", "scores"})
                and type(item["patch"]) is str and 0 < len(item["patch"].encode()) <= 16384, "unexpected patch")
        for score in [item["scores"]] + ([item["reserve"]] if item is row else []):
            require(type(score) is dict and score.keys() == {"baseline", "candidate", "total"}
                    and all(type(v) is int and 0 <= v <= score["total"] <= 96 for v in score.values()),
                    "invalid scores")
    require(row["scores"]["baseline"] < row["scores"]["candidate"] == row["scores"]["total"]
            and ((row["reserve"]["baseline"] < row["reserve"]["candidate"] == row["reserve"]["total"])
                 == (row["result"] == "pass")), "incorrect change grade")


def records(path, new=False, *, validation=False, alternatives=False, comparisons=False, fieldwork=False):
    settings, identity = plan(new, validation=validation, alternatives=alternatives, comparisons=comparisons, fieldwork=fieldwork)
    data = path.read_bytes()
    require(len(data) <= 3000000, "study exceeds maximum size")
    rows = []
    for line, (case, forum) in zip(data.splitlines(keepends=True), settings, strict=True):
        row = json.loads(line)
        require(canonical(row) + b"\n" == line, "noncanonical row")
        validate(row, case, forum, identity)
        require(not (comparisons or fieldwork) or "comparisons" in row, "missing comparison counters")
        rows.append((case, row))
    return rows

def application(source, change):
    """Apply the one whole-file hunk used by these short, single-file examples."""
    path, = source["files"]
    lines = change.splitlines(keepends=True)
    require(lines[:2] == ["--- a/" + path + "\n", "+++ b/" + path + "\n"]
            and re.fullmatch(r"@@ -1,\d+ \+1,\d+ @@\n", lines[2])
            and all(line[0] in " +-" for line in lines[3:]), "unexpected diff layout")
    old = [line[1:] for line in lines[3:] if line[0] != "+"]
    new = [line[1:] for line in lines[3:] if line[0] != "-"]
    require("".join(old) == source["files"][path]
            and lines[2] == f"@@ -1,{len(old)} +1,{len(new)} @@\n", "patch source mismatch")
    return new


def check_components(source, row):
    change = application(source, row["patch"])
    if not row["parts"]:
        return
    original = next(iter(source["files"].values())).splitlines(keepends=True)
    combined = original.copy()
    for part in row["parts"]:
        updated = application(source, part["patch"])
        removed, = [line[1:] for line in part["patch"].splitlines(keepends=True)[3:] if line.startswith("-")]
        added = [line[1:] for line in part["patch"].splitlines(keepends=True)[3:] if line.startswith("+")]
        require(original.count(removed) == 1 and len(added) <= 1, "ambiguous component")
        i = original.index(removed)
        require(combined[i] == removed and original[:i] + added + original[i+1:] == updated,
                "overlap or altered component")
        combined[i] = "".join(added)
    require("".join(combined) == "".join(change), "integrated result differs from the two components")


def replay(rows):
    checked = parts = total = reserve = 0
    with tempfile.TemporaryDirectory(dir=".local") as d:
        for i, (case, row) in enumerate(rows):
            root = Path(d).resolve() / str(i)
            root.mkdir()
            source = case.get("source")
            if case["group"] == "survey":
                _, source = launch_survey(os.environ, root, case)
            if "patch" not in row:
                continue
            check_components(source, row)
            primary, extra = recheck(os.environ, root, case, source, row["patch"])
            require(primary["scores"] == row["scores"] and primary["verified"]
                    and extra["scores"] == row["reserve"]
                    and extra["verified"] == (row["result"] == "pass"), "changed result for " + row["name"])
            for index, item in enumerate(row["parts"]):
                grade = graded(os.environ, root, source, item["patch"], str(index))
                require(not grade["verified"] and grade["scores"] == item["scores"]
                        and grade["base"] == primary["base"], "wrong component score")
                parts += 1
            if row["parts"]:
                require(len(set(p["patch"] for p in row["parts"])) == 2, "one component used twice")
            checked += 1
            total += primary["scores"]["total"]
            reserve += extra["scores"]["total"]
    print(checked, "deliveries replayed across", total, "protected and", reserve, "reserve examples")
    print(parts, "component patches rechecked separately")


def summarize(rows):
    affected = [row for _, row in rows if row["result"] != "no_change"]
    print("Setting     Passed  Calls   Input  Output   Tokens/pass   Posts   Reads  Elapsed s")
    for mode in (False, True):
        group = [r for r in affected if r["forum"] == mode]
        ok = sum(r["result"] == "pass" for r in group)
        calls, inputs, outputs, posts, reads, ms = (
            sum(r[k] for r in group) for k in ("calls", "inputs", "outputs", "posts", "postReads", "ms"))
        cost = str(round((inputs + outputs) / ok)) if ok else "n/a"
        name = "Team board" if mode else "No board"
        print(f"{name:<11} {ok:2}/{len(group)}  {calls:5} {inputs:7} {outputs:7} {cost:13} {posts:7} {reads:7} {ms/1000:10.1f}")
        if all("menus" in r for r in group):
            print("  Calls with suggested statements", sum(r["menus"] for r in group),
                  "patches from those calls", sum(r["menuPatches"] for r in group))
        for label in ("single", "paired", "research", "survey"):
            sub = [r for case, r in rows if case["group"] == label and r["forum"] == mode and "calls" in r]
            misses = [f"{r['name']} {r['result']}" for r in sub if r["result"] != "pass"]
            print(f"  {label} {len(sub) - len(misses)}/{len(sub)}", ", ".join(misses))
    sets = [{r["name"] for r in affected if r["forum"] == mode and r["result"] == "pass"} for mode in (False, True)]
    print("Only with the board", sorted(sets[1] - sets[0]))
    print("Only without the board", sorted(sets[0] - sets[1]))
    print("Controls scored separately", len(rows) - len(affected))


def new_comparison(before, after):
    require(len(before) == len(after) == 12, "expected two complete product samples")
    print("New product    Forum   Original        Calls   Revised         Calls")
    outcomes = Counter()
    for (job, a), (other, b) in zip(before, after, strict=True):
        require(job == other and a["forum"] == b["forum"], "mismatched product pair")
        label = "on" if a["forum"] else "off"
        print(f"{job['name']:<15}{label:<8}{a['result']:<15} {a['calls']:5}   {b['result']:<15} {b['calls']:5}")
        outcomes[a["result"] == "pass", b["result"] == "pass"] += 1
    print("Improved", outcomes[False, True], "regressed", outcomes[True, False],
          "passed both", outcomes[True, True], "missed both", outcomes[False, False])
    for name, rows in [("Original", before), ("Revised", after)]:
        print(name, sum(r["result"] == "pass" for _, r in rows), "of", len(rows), "jobs",
              sum(r["calls"] for _, r in rows), "calls",
              sum(r["inputs"] + r["outputs"] for _, r in rows), "tokens")


def main():
    if len(sys.argv) == 4 and sys.argv[1] in ("compare", "recheck"):
        a, b = [records(Path(arg), new=True) for arg in sys.argv[2:]]
        if sys.argv[1] == "recheck":
            replay(a)
            replay(b)
        return new_comparison(a, b)
    if len(sys.argv) != 3 or sys.argv[1] not in ("report", "replay"):
        raise SystemExit("use mission_bench.py report|replay FILE.ndjson or compare|recheck BEFORE.ndjson AFTER.ndjson")
    reports = records(Path(sys.argv[2]))
    if sys.argv[1] == "replay":
        replay(reports)
    summarize(reports)


if __name__ == "__main__":
    main()
