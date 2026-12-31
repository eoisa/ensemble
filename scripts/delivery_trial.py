"""Run one local repair, then require a separate team to check its selected patch."""
from hashlib import sha256
import json
from pathlib import Path
import subprocess as sp

from handoff import git, require, GOAL

PATH = "examples/intake/setup.js"


def cases(src, jobs, disagreement=False):
    require(1 <= jobs <= 35000, "choose 1 to 35000 groups")
    yield dict(name="Checklist boundaries", base="local", brief="Test setupStatus on extra checklist lengths.",
               files={PATH: src}, path=PATH, function="setupStatus",
               provenance="Synthetic adjoining values for setup.js", authorized=True, jobs=jobs, cases=jobs*6)
    for i in range(jobs):
        length = 2000+i
        group = [dict(args=[length, 0], expect="invalid"), dict(args=[-1, length], expect="invalid"),
                 dict(args=[0, length], expect="continue"), dict(args=[length-1, length], expect="continue"),
                 dict(args=[length, length], expect="ready"), dict(args=[length+1, length], expect="invalid")]
        if disagreement and i == jobs-1:
            group[-1]["expect"] = "ready"
        yield dict(cases=group)


def run(env, root, out, *, browser=False):
    work = out / "setup"
    repo = work / "repo"
    (repo / PATH).parent.mkdir(parents=True)
    source = (root / PATH).read_text()
    (repo / PATH).write_text(source)
    (repo / "unselected.txt").write_text("Local-only control\n")
    git(repo, "init", "-q", "--template=", "--object-format=sha1")
    git(repo, "add", "--all")
    git(repo, "-c", "user.name=Example", "-c", "user.email=demo@isa.invalid",
        "commit", "-qm", "Example before onboarding repair", stamp="1700000000 +0000")
    base = git(repo, "rev-parse", "HEAD")
    suite = work / "additional.ndjson"
    command = ["isa", "solve", "--repo", repo, "--commit", base, "--plan", "examples/intake/setup-plan.json",
               "--team-only", "--holdout", "examples/holdouts/setup.json", "--fleet", suite]
    jobs = 48

    def request(label, approve=None, allowed=True):
        bundle = work / f"{label}.bundle"
        args = command + ["--out", bundle]
        if approve:
            args += ["--approve", approve]
        ret = sp.run([*args, GOAL], env=env, stdout=sp.PIPE, stderr=sp.PIPE, timeout=600)
        print(ret.stderr.decode().strip(), flush=True)
        require((ret.returncode == 0) == allowed, label+" unexpected command status")
        require(bundle.exists() == (approve is not None and allowed), "review export gate failed")
        if ret.stdout:
            (work / f"{label}.json").write_bytes(ret.stdout)
            return json.loads(ret.stdout)
        return None

    def write(bad):
        with suite.open("w") as f:
            for row in cases(source, jobs, bad):
                print(json.dumps(row), file=f)

    write(True)
    refused = request("first-preview")
    require(refused["fleet"]["fileSHA256"] == sha256(suite.read_bytes()).hexdigest(), "wrong input pin")
    write(False)
    require(request("wrong-approval", refused["approval"], False) is None, "accepted changed answer")
    write(True)
    stopped = request("rejected", refused["approval"], False)
    first = stopped["fleet"]
    require(stopped["action"] == "withheld" and first["passed"] is False
            and first["jobsReplayed"] == jobs and first["grades"]["passed"] == 6*jobs-1, "wrong withheld result")
    write(False)
    preview = request("second-preview")
    completed = request("accepted", preview["approval"])
    second = completed["fleet"]
    require(second["passed"] and second["grades"]["passed"] == 6*jobs and second["jobsReplayed"] == jobs
            and second["delivery"]["pin"] == first["delivery"]["pin"]
            and completed["holdout"]["passed"] and first["mission"] != second["mission"]
            and second["delivery"]["patchSHA256"] == completed["patchSHA256"]
            and completed["mission"] == stopped["mission"] == second["delivery"]["mission"]
            and completed["verified"], "unexpected accepted delivery")
    repeated = request("retried", preview["approval"])
    require(second == repeated["fleet"], "repeated verification started new work")
    git(repo, "bundle", "verify", str(work / "accepted.bundle"))
    require(git(repo, "rev-parse", "HEAD") == base and not git(repo, "status", "--porcelain"),
            "original repository changed")
    # Reconstruct the verified program from Git without moving the test
    # checkout or choosing a file from a received work item.
    git(repo, "bundle", "unbundle", str(work / "accepted.bundle"))
    commit = completed["commit"]
    require(git(repo, "rev-parse", commit+"^") == base, "wrong base commit")
    require(git(repo, "diff", "--name-only", base, commit) == PATH, "unrelated files changed")
    checked = sp.check_output(["git", "-c", "core.hooksPath=/dev/null", "show", commit+":"+PATH],
                              cwd=repo, env=dict(PATH=env["PATH"], HOME=str(repo), GIT_CONFIG_NOSYSTEM="1",
                                                GIT_CONFIG_GLOBAL="/dev/null"), timeout=30).decode()
    require(checked != source, "unchanged program")
    for label, record in [("rejected", first), ("accepted", second)]:
        copied = work / (label + ".ndjson")
        with copied.open("w") as f:
            for row in cases(checked, jobs, disagreement=label=="rejected"):
                print(json.dumps(row), file=f)
        info = json.loads(sp.check_output(["isa", "corpus", "check", copied], env=env, timeout=30))
        require(info == {k:v for k,v in record["profile"].items() if k != "checker"},
                "independently rebuilt manifest differs")
        trace = sp.check_output(["isa", "intervals", record["mission"]], env=env, timeout=30)
        require(b'"args"' not in trace and b'"expect"' not in trace, "cases in timing record")
        (work / (label + "-trace.ndjson")).write_bytes(trace)
    require(first["profile"]["program"] == second["profile"]["program"] and
            first["profile"]["digest"] != second["profile"]["digest"], "changed patch or repeated suite")
    if browser:
        public = {key: env[key] for key in ("PATH", "HOME")}
        sp.run(["node", "web/scripts/delivery-pilot.mjs", env["ISA_ORIGIN"], work],
               env=public, cwd=root, check=True, timeout=160)
    print(f"One revision · {completed['checks']} original + {completed['holdout']['total']} private · "
          f"{6*jobs-1}/{6*jobs} withheld · {6*jobs}/{6*jobs} exported · both independently replayed · retry matched", flush=True)


if __name__ == "__main__":
    import argparse
    parser = argparse.ArgumentParser(description="Generate extra synthetic checks for the original setup.js.")
    parser.add_argument("--jobs", type=int, default=48)
    count = parser.parse_args().jobs
    for row in cases((Path(__file__).resolve().parents[1] / PATH).read_text(), count):
        print(json.dumps(row, separators=(",", ":")))
