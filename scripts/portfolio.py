"""Verify both recorded area choices, handoffs and additional cases without a model."""
import hashlib
import json
import os
from pathlib import Path
import runpy
import subprocess as sp
import sys
import tempfile

sys.dont_write_bytecode = True
from handoff import cli, git, require

ROOT = Path(__file__).resolve().parents[1]
RESULTS = ROOT / "docs" / "results" / "portfolio"
BASE = "577e8d44419529e6f054c9bdd21f2f020bf35885"
CASES = (
    ("return", "Invitation return", 152, 23, 48, 24, 20, 12),
    ("setup", "Workspace setup", 223, 46, 54, 36, 14, 6),
)


def sha(data):
    return hashlib.sha256(data).hexdigest()


def inspect_bundle(copy, case, patch, selected, receipt):
    bundle = RESULTS / (case + ".bundle")
    require(sha(bundle.read_bytes()) == receipt["bundleSHA256"]
            and sha(patch.read_bytes()) == receipt["patchSHA256"], "changed patch or bundle")
    git(copy, "read-tree", BASE)
    git(copy, "apply", "--cached", patch)
    tree = git(copy, "write-tree")
    git(copy, "bundle", "verify", bundle)
    ref = f"refs/heads/isa-review/{receipt['mission']}-r1"
    commit = receipt["commit"]
    require(ref == receipt["ref"] and git(copy, "bundle", "list-heads", bundle) == commit + " " + ref,
            "unexpected bundle reference")
    git(copy, "-c", "maintenance.auto=false", "fetch", "-q", "--no-tags", "--no-recurse-submodules",
        bundle, ref + ":" + ref)
    require(git(copy, "rev-parse", ref) == commit, "the archived head was not installed")
    require(git(copy, "rev-list", "--parents", "--max-count=1", "FETCH_HEAD") == commit + " " + BASE
            and git(copy, "rev-parse", "FETCH_HEAD^{tree}") == tree
            and git(copy, "diff", "--name-only", BASE, commit).splitlines() == selected,
            "bundle tree differs from the verified change")
    trailers = git(copy, "show", "-s", "--format=%b", "FETCH_HEAD").splitlines()
    require(trailers == ["Isa-Review: " + receipt["reviewHash"], "Isa-Candidate: " + receipt["candidateHash"]],
            "commit references a different review or candidate")
    return tree


OWNER = {
    "return": ("3e482238f5a29f639385ae2e1050da6c2071c6cd48151d60d8defc9fafdb2efa",
               [("invitation", 3, 5), ("after-sign-in", 3, 5), ("expired", 2, 4), ("without-link", 2, 4)]),
    "setup": ("16c3e7b4d112168e3f21aab21b2fb86ef48d21d15115f0f39f968d0cec1acf51",
              [("short-checklist", 3, 4), ("long-checklist", 3, 4), ("partial-and-invalid", 4, 4)]),
}


def owner_checks(env, case, product, patch):
    file = ROOT / "examples" / "holdouts" / (case + ".json")
    grade = cli(env, "evaluate", "--holdout", file, product, patch)
    result = grade["holdout"]
    checksum, expected = OWNER[case]
    require(result["passed"] and sha(file.read_bytes()) == result["sha256"] == checksum
            and result["total"] == sum(n for _, _, n in expected)
            and result["groups"] == [dict(name=name, total=n, baseline=b, candidate=n) for name, b, n in expected],
            "owner examples or grades changed")
    print("Owner checks", case, " · ".join(f"{name} {b}/{n} → {n}/{n}" for name, b, n in expected))
    return grade


def reproduce(env, check_more, original, copy, out, case, winner, missed, before, total, extra_before, turns, tasks):
    out.mkdir()
    raw = original
    if case == "setup":
        require(raw.count(b"week1,187,250") == 1, "expected exactly one counterfactual input")
        raw = raw.replace(b"week1,187,250", b"week1,87,250")
    plan = out / "input.json"
    plan.write_bytes(raw)
    item = json.loads((RESULTS / (case + ".json")).read_text())
    receipt, patch = item["receipt"], out / "answer.patch"
    patch.write_text(item["patch"])
    require(item["goal"] == "Make onboarding better." and item["model"] == "isa-qwen3-4b"
            and (item["turns"], item["accepted"]) == (turns, tasks)
            and receipt["verified"] and receipt["revision"] == 1 and receipt["parent"] == BASE,
            "changed scenario")
    product = out / (case + ".json")
    survey = cli(env, "snapshot", "prepare", "--portfolio", "--repo", copy,
                 "--commit", BASE, "--out", product, plan)
    actual = survey["selection"]
    recorded = receipt["selection"]
    # Rebuilds can differ by toolchain and VCS stamp. Keep both identities
    # visible. Require the current checker for every reproduced grade.
    require(sha(raw) == actual["portfolioSHA256"] and actual["selected"] == winner
            and recorded["checker"] == receipt["checker"]
            and dict(recorded, checker=actual["checker"]) == actual,
            "survey, input or original checker changed")
    if recorded["checker"] != actual["checker"]:
        print(f"Current checker {actual['checker']} differs from recorded build {recorded['checker']}.")
    findings = {f["group"]: f for f in actual["areas"]}
    chosen = findings[winner]
    require(len(findings) == 3 and chosen["decision"] == "selected"
            and findings["Profile"]["nonCompletions"] == 800
            and findings["Profile"]["decision"] == "already_passing"
            and (chosen["nonCompletions"], chosen["passed"], chosen["checks"]["count"]) == (missed, before, total)
            and survey["sha256"] == sha(product.read_bytes()) == receipt["sourceSHA256"]
            and survey["files"] == chosen["files"] and receipt["suite"] == chosen["checks"]["digest"],
            "changed selected files, baseline or survey")
    grade = owner_checks(env, case, product, patch)
    require(grade["verified"] and grade["reviewHash"] == receipt["reviewHash"]
            and grade["checker"] == actual["checker"]
            and grade["scores"] == dict(baseline=before, candidate=total, total=total),
            "candidate did not reproduce the original grade")
    extra = check_more(env, out, 1, product, patch, receipt["baseHash"], receipt["candidateHash"], chosen["checks"])
    require(extra["verified"] and extra["checker"] == grade["checker"]
            and extra["scores"] == item["extra"] == dict(baseline=extra_before, candidate=48, total=48),
            "unseen examples changed")
    tree = inspect_bundle(copy, case, patch, [f["path"] for f in chosen["files"]], receipt)
    print(f"{winner} · {before}/{total} → {total}/{total} · additional {extra_before}/48 → 48/48 · tree {tree}")
    return receipt["commit"]


def main():
    require(sys.argv[1:] in ([], ["--walkthrough"]), "use portfolio.py [--walkthrough]")
    require(Path.cwd().resolve() == ROOT, "run from the project root")
    env = {"PATH": os.environ["PATH"], "LC_ALL": "C"}
    check_more = runpy.run_path(str(ROOT / "scripts/pilot"), run_name="suite")["offline"]
    with tempfile.TemporaryDirectory() as name:
        tmp = Path(name)
        copy = tmp / "inspection"
        git(tmp, "clone", "-q", "--no-hardlinks", "--no-checkout", "--template=", ROOT, copy)
        try:
            raw = sp.check_output(["git", "--no-replace-objects", "show", BASE + ":examples/intake/portfolio.json"],
                                  cwd=copy, env=dict(env, HOME=str(tmp), GIT_CONFIG_NOSYSTEM="1",
                                                     GIT_ALLOW_PROTOCOL="file"), timeout=15, stderr=sp.PIPE)
        except sp.CalledProcessError:
            sys.exit("This report needs a checkout containing the recorded base commit " + BASE)
        commits = {}
        for case in CASES:
            commits[case[0]] = reproduce(env, check_more, raw, copy, tmp / case[0], *case)
        # Give both imported commits persistent roots in the disposable clone.
        # Check each object pack and its index before traversing all references.
        db = copy.resolve() / ".git"
        packs = sorted((db / "objects" / "pack").glob("*.pack"))
        for pack in packs:
            index = pack.with_suffix(".idx")
            require(index.is_file(), f"missing index for {pack.name}")
            git(tmp, f"--git-dir={db}", "verify-pack", index)
        git(tmp, f"--git-dir={db}", "fsck", "--strict", "--no-dangling")
        print(f"Verified {len(packs)} packs and all reachable references in the disposable clone.")
        print("Both complete trees match. Model calls and task counts come from the original run.")
        if sys.argv[1:]:
            from first_day import render
            render(copy, BASE, commits, ROOT / ".local/first-day/index.html")


if __name__ == "__main__":
    main()
