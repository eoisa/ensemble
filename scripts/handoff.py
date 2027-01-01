"""Complete a synthetic local handoff using only an isolated demo and fresh Git repositories."""

import hashlib
import json
import os
from pathlib import Path
import re
import subprocess as sp
import tempfile

PRODUCTS = ("examples/setup.json", "examples/return.json")
GOAL = "Make onboarding better."
PAIR = "examples/intake/entry-plan.json"


def require(ok, message):
    if not ok:
        raise RuntimeError(message)


def git(repo, *args, stamp=None):
    env = dict(PATH=os.environ["PATH"], HOME=str(repo), LC_ALL="C", GIT_CONFIG_NOSYSTEM="1",
               GIT_CONFIG_GLOBAL=os.devnull, GIT_ALLOW_PROTOCOL="file", GIT_TERMINAL_PROMPT="0")
    if stamp:
        require(re.fullmatch(r"[0-9]{10} [-+][0-9]{4}", stamp), "unexpected commit time")
        env.update(GIT_AUTHOR_DATE=stamp, GIT_COMMITTER_DATE=stamp)
    return sp.check_output(["git", "-c", "core.hooksPath=" + os.devnull, *args],
                           env=env, cwd=repo, timeout=30, text=True).strip()


def cli(env, *args):
    return json.loads(sp.check_output(["ensemble", *args], env=env, timeout=90))


def example(env, out, product, stamp=None):
    sample = json.loads(Path(product).read_text())
    root = out / Path(product).stem
    repo = root / "product"
    repo.mkdir(parents=True)
    # Hard-coded demo paths. Neither Git nor a fixture supplies file names
    # to open on the developer's machine.
    files = {"examples/setup.json": ["src/setup.js"],
             "examples/return.json": ["src/destination.js", "src/invitation.js"],
             PAIR: ["examples/intake/entry.js"]}[product]
    if product == PAIR:
        require(sample["paths"] == files and sample["checks"].get("pairStatements") is True,
                "unexpected statement comparison")
        sample["files"] = {files[0]: Path(files[0]).read_text()}
    require(sorted(sample["files"]) == files, "unexpected example files")
    for path in files:
        (repo / path).parent.mkdir(parents=True, exist_ok=True)
        (repo / path).write_text(sample["files"][path])
    (repo / "unselected.txt").write_text("Local-only control\n")
    git(repo, "init", "-q", "--template=", "--object-format=sha1")
    git(repo, "add", "--all")
    git(repo, "-c", "user.name=Example", "-c", ("user.email=demo@isa.invalid" if stamp else "user.email=demo@ensemble.invalid"),
        "commit", "-qm", "Example before onboarding repair", stamp=stamp)
    base = git(repo, "rev-parse", "HEAD")
    source = root / Path(product).name
    plan = root / "plan.json"
    plan.write_text(json.dumps({**{k: sample[k] for k in ("name", "brief", "checks", "measurements") if k in sample},
                                "paths": files}))
    args = ["--repo", repo, "--commit", base]
    preview = cli(env, "snapshot", "prepare", *args, plan)
    created = cli(env, "snapshot", "prepare", *args, "--out", source, plan)
    matched = cli(env, "snapshot", "check", *args, plan, source)
    digest = hashlib.sha256(source.read_bytes()).hexdigest()
    require(preview["sha256"] == created["sha256"] == matched["sha256"] == digest
            and preview["base"] == base and matched["action"] == "matched"
            and json.loads(source.read_text())["files"] == sample["files"], "review mismatch")
    (root / "preview.json").write_text(json.dumps(preview, indent=2))
    return source, digest


def prepare(env, out, product):
    source, digest = example(env, out, product)
    # Automatic approval is confined to this built-in synthetic exercise.
    sid = cli(env, "import", "--sha256", digest, source)["id"]
    return dict(env, ENSEMBLE_SNAPSHOT=sid), source


def verify(env, out, number, source, mission):
    root, repo = source.parent, source.parent / "product"
    before = json.loads(source.read_text())
    bundle = root / "change.bundle"
    digest = hashlib.sha256(source.read_bytes()).hexdigest()
    patch = out / f"{number}.patch"
    receipt = cli(env, "review", "--repo", repo, "--snapshot", source,
                  "--sha256", digest, "--out", bundle, mission["id"])
    require(receipt["verified"] and receipt["snapshot"] == mission["snapshot"]
            and receipt["candidate"] == mission["candidate"] and receipt["revision"] == mission["revision"]
            and receipt["parent"] == before["base"] and receipt["sourceSHA256"] == digest
            and receipt["suite"] == mission["checks"]["digest"] and receipt["checks"] == len(before["checks"]["cases"])
            and receipt["bundleSHA256"] == hashlib.sha256(bundle.read_bytes()).hexdigest()
            and receipt["patchSHA256"] == hashlib.sha256(patch.read_bytes()).hexdigest()
            and bundle.stat().st_mode & 0o077 == 0, "bundle receipt mismatch")
    # Apply the exported patch to a second index, fetch the single commit
    # from the bundle and compare *entire* Git trees including unlisted files.
    copy = root / "inspection"
    git(root, "clone", "-q", "--template=", "--no-hardlinks", "--no-checkout", repo, copy)
    git(copy, "read-tree", before["base"])
    git(copy, "apply", "--cached", patch)
    patched = git(copy, "write-tree")
    git(copy, "bundle", "verify", bundle)
    git(copy, "fetch", "-q", "--no-tags", bundle, receipt["ref"])
    git(copy, "fsck", "--strict", "--no-dangling")
    require(git(copy, "rev-list", "--parents", "--max-count=1", "FETCH_HEAD")
            == receipt["commit"] + " " + before["base"]
            and git(copy, "rev-parse", "FETCH_HEAD^{tree}") == patched
            and git(repo, "rev-parse", "HEAD") == before["base"]
            and not git(repo, "status", "--porcelain"), "exported commit differs from approved patch")
    (root / "receipt.json").write_text(json.dumps(receipt, indent=2))
    print(f"{root.name} · {receipt['checks']} protected + 48 fresh checks · commit {receipt['commit'][:12]} · trees match", flush=True)
    return dict(source=digest, commit=receipt["commit"], tree=patched,
                bundle=receipt["bundleSHA256"], checks=receipt["checks"], extra=48)

def stamp(repo, commit):
    raw = git(repo, "cat-file", "commit", commit)
    line = next(s for s in raw.splitlines() if s.startswith("committer "))
    return line.rsplit("> ", 1)[1]


def export(out, rows, paired=False):
    """Keep the packs, server config and raw ledgers local."""
    products = (PAIR,) if paired else PRODUCTS
    require(len(rows) == len(products), "missing handoff")
    data = []
    for i, (product, row) in enumerate(zip(products, rows), 1):
        detail = json.loads((out / f"{i}.json").read_text())
        m = detail["mission"]
        root = out / Path(product).stem
        receipt = json.loads((root / "receipt.json").read_text())
        require(m["goal"] == row["goal"] == GOAL and m["teamOnly"] and m["state"] == "delivered"
                and m["revision"] == 1 and m["id"] == receipt["mission"]
                and row["outcome"] == "verified change" and row["passed_extra"], "incomplete handoff")
        data.append(dict(product=product, goal=GOAL, mission=m["id"], suite=m["checks"],
                         calls=row["calls"], posts=row["posts"], assignments=row["assignments"],
                         seconds=row["seconds"], rejected=row["rejected"], patch=(out / f"{i}.patch").read_text(),
                         parentTime=stamp(root / "product", "HEAD"), reviewTime=stamp(root / "inspection", "FETCH_HEAD"),
                         parent=receipt["parent"], reviewHash=receipt["reviewHash"], base=receipt["baseHash"],
                         candidate=receipt["candidateHash"], patchSHA256=receipt["patchSHA256"], **row["handoff"]))
        if paired:
            artifacts = detail["artifacts"]
            selected = next(a for a in artifacts if a["id"] == m["candidate"])
            parts = {p["patch"]: p["verdict"] for p in selected["parts"]}
            require(len(parts) == 2, "expected two components")
            grades = []
            for item in artifacts:
                if item["kind"] != "patch" or item["id"] == selected["id"]:
                    continue
                proof = next(a for a in artifacts if a.get("verifies") == item["id"])
                require(not proof.get("passed") and proof["hash"] == item["hash"] and
                        proof["base"] == item["base"] == selected["base"] and
                        proof["author"] != item["author"], "incorrect partial grade")
                grades.append(dict(patch=item["body"], candidate=item["hash"], scores=proof["scores"],
                                   selected=parts.get(item["id"]) == proof["id"]))
            data[-1]["components"] = grades
    path = out / ("entry.json" if paired else "handoffs.json")
    path.write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n")


def replay_components(env, out, repo, source, row, patch):
    """Check all the recorded failures and reassemble the selected pair by line."""
    target = "examples/intake/entry.js"
    original = git(repo, "show", "HEAD:" + target).splitlines()
    combined, changed, partial = list(original), set(), []
    require(len(row["components"]) == row["rejected"] and row["suite"]["pairStatements"] is True,
            "missing component or scope")
    for n, component in enumerate(row["components"], 1):
        path = out / f"part-{n}.patch"
        path.write_text(component["patch"])
        proc = sp.run(["ensemble", "evaluate", source, path], env=env, capture_output=True, timeout=90)
        grade = json.loads(proc.stdout)
        require(proc.returncode and not grade.get("verified") and grade["checks"] == row["suite"] and
                grade["candidate"] == component["candidate"] and grade["base"] == row["base"] and
                grade["scores"] == component["scores"], "component unexpectedly passed or changed")
        partial.append(grade["scores"]["candidate"])
        # The evaluator has already required the exact exported diff. Use a
        # new Git index view of the same original for each candidate.
        git(repo, "read-tree", "HEAD")
        git(repo, "apply", "--cached", path)
        require(git(repo, "diff", "--cached", "--name-only") == target, "different edited file")
        lines = git(repo, "show", ":" + target).splitlines()
        if component["selected"]:
            differences = [i for i, (x, y) in enumerate(zip(lines, original)) if x != y]
            require(len(lines) == len(original) and len(differences) == 1 and differences[0] not in changed,
                    "overlapping or unbounded component")
            pos = differences[0]
            combined[pos] = lines[pos]
            changed.add(pos)
    require(len(changed) == 2, "wrong component count")
    git(repo, "read-tree", "HEAD")
    git(repo, "apply", "--cached", patch)
    require(git(repo, "show", ":" + target).splitlines() == combined, "unexpected combined contents")
    git(repo, "read-tree", "HEAD")
    print(f"Individual failures {partial}, then the exact two selected statements passed 48 checks.")


def replay(offline, paired=False):
    """Recreate Git histories from source and text without importing a pack or invoking a model."""
    products = (PAIR,) if paired else PRODUCTS
    rows = json.loads(Path("docs/results/entry.json" if paired else "docs/results/handoffs.json").read_text())
    require(len(rows) == len(products), "missing example")
    env = {"PATH": os.environ["PATH"]}
    with tempfile.TemporaryDirectory() as tmp:
        out = Path(tmp).resolve()
        for i, (product, row) in enumerate(zip(products, rows), 1):
            require(row["goal"] == GOAL and row["product"] == product and 1 <= row["calls"] <= 96
                    and row["assignments"] > 0 and row["extra"] == 48
                    and re.fullmatch(r"mission_[a-z2-7]{26}", row["mission"])
                    and re.fullmatch(r"[a-f0-9]{64}", row["reviewHash"])
                    and re.fullmatch(r"[a-f0-9]{64}", row["bundle"]), "invalid trial metadata")
            source, digest = example(env, out, product, row["parentTime"])
            repo = source.parent / "product"
            require(digest == row["source"] and git(repo, "rev-parse", "HEAD") == row["parent"],
                    "wrong base commit or input")
            patch = out / f"{i}.patch"
            patch.write_bytes(row["patch"].encode())
            require(hashlib.sha256(patch.read_bytes()).hexdigest() == row["patchSHA256"], "wrong patch")
            result = offline(env, out, i, source, patch, row["base"], row["candidate"], row["suite"])
            require(result["verified"] and row["suite"]["count"] == row["checks"], "result changed")
            if paired:
                require(result["scores"] == dict(baseline=20, candidate=48, total=48), "additional examples changed")
                replay_components(env, out, repo, source, row, patch)
            git(repo, "apply", "--cached", patch)
            tree = git(repo, "write-tree")
            require(tree == row["tree"], "review tree mismatch")
            message = (f"Review verified change for {row['mission']} (revision 1)\n\n"
                       f"Isa-Review: {row['reviewHash']}\nIsa-Candidate: {row['candidate']}")
            commit = git(repo, "-c", "user.name=Isa Harness", "-c", "user.email=review@isa.invalid",
                         "commit-tree", tree, "-p", "HEAD", "-m", message, stamp=row["reviewTime"])
            require(commit == row["commit"], "review commit mismatch")
            git(repo, "fsck", "--strict", "--no-dangling", commit)
            print(f"{product} · {row['checks']} + 48 checks passed and reproduced commit {commit[:12]}")
