"""Run one local repair, then require a separate team to check its selected patch."""
from hashlib import sha256
from itertools import product
import json
from pathlib import Path
import subprocess as sp

from handoff import git, require, GOAL

PATH = "examples/intake/setup.js"
FINISH = "examples/intake/finish.js"
HANDLER = "examples/intake/destination.js"
INVITATION = "examples/intake/invitation.js"
HELPERS = [dict(path=INVITATION, function="currentInvitation")]


def return_cases(files, jobs, disagreement=False):
    """The owner fixes answers before the team edits either file."""
    require(1 <= jobs <= 35000, "choose 1 to 35000 groups")
    yield dict(name="Invitation return", base="local", brief="Test destination across invitation ages.",
               files={name: files[name] for name in (HANDLER, INVITATION)},
               path=HANDLER, function="destination", helpers=HELPERS,
               provenance="Synthetic adjoining values for the invitation handler and expiry rule",
               authorized=True, jobs=jobs, cases=jobs*8)
    # Reserve the development and private ages, including unused argument variants.
    ages = (i for i in range(jobs+9) if i not in (0, 2, 5, 23, 29, 30, 31, 46, 60))
    for n in range(jobs):
        group = []
        age = next(ages)
        for invite, member, consent in product((False, True), repeat=3):
            answer = "denied"
            if member and consent:
                answer = "workspace" if invite and age < 30 else "home"
            group.append(dict(args=[age, invite, member, consent], expect=answer))
        if disagreement and n == jobs-1:
            group[0]["expect"] = "workspace"
        yield dict(cases=group)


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


def finish_matrix(files, jobs, disagreement=False, event=False):
    """Cover both verification states and all pairs of progress and size."""
    require(1 <= jobs <= 16384, "use 1 to 16384 groups")
    rules = [[dict(left="verified", op="eq", value=True),
              dict(left="completed", op="ge", right="required")]]
    if disagreement:
        # Change only (false, 0, 32). Neither witness changes.
        rules.append([dict(left="verified", op="eq", value=False),
                      dict(left="completed", op="eq", value=0),
                      dict(left="required", op="eq", value=32)])
    yield dict(name="Checklist completion", base="local", brief="Test readiness across checklist sizes.",
               files={FINISH: files[FINISH]}, path=FINISH, function="canFinish",
               provenance="Synthetic checklist sizes above the original and private ranges",
               authorized=True, jobs=jobs, cases=32768, matrix=dict(
                   **({"objectInput": True} if event else {}),
                   axes=[dict(name="verified", values=[False, True]),
                         dict(name="completed", range=[0, 127]),
                         dict(name="required", range=[32, 159])],
                   anyOf=rules, allow=[True, 40, 40], deny=[True, 39, 40], jobSeconds=45, retries=1))


def run(env, root, out, *, browser=False, portfolio=False, matrix=False, module=False, event=False):
    if event:
        module = True
    if module:
        matrix = True
    if matrix:
        name, jobs, count, paths = "finish", 64, 32768, [FINISH]
        choice = ["--portfolio", "examples/intake/finish-portfolio.json"]
        inputs = [*paths, "examples/intake/profile.js"]
    elif portfolio:
        name, jobs, count, paths = "return", 36, 288, [HANDLER, INVITATION]
        choice = ["--portfolio", "examples/intake/portfolio.json"]
        inputs = [*paths, PATH, "examples/intake/profile.js"]
    else:
        name, jobs, count, paths = "setup", 48, 288, [PATH]
        choice = ["--plan", "examples/intake/setup-plan.json"]
        inputs = paths
    holdout = f"examples/holdouts/{name}.json"
    work = out / name
    repo = work / "repo"
    (repo / paths[0]).parent.mkdir(parents=True)
    source = {path: (root / path).read_text() for path in inputs}
    if module:
        source[FINISH] = "export " + source[FINISH]
        call = 'canFinish(true, 2, 2)'
        if event:
            fixture = json.loads((root / "examples/signup.json").read_text())
            source[FINISH] = fixture["files"][FINISH]
            survey = json.loads((root / choice[1]).read_text())
            selected = next(a for a in survey["areas"] if a["checks"]["path"] == FINISH)
            require(selected["checks"]["cases"] == fixture["checks"]["cases"], "different original examples")
            selected.update(checks=fixture["checks"], brief=fixture["brief"])
            choice[1] = str(work / "events.json")
            Path(choice[1]).write_text(json.dumps(survey) + "\n")
            call = 'canFinish({verified: true, completed: 2, required: 2})'
        (repo / "package.json").write_text('{"type":"module"}\n')
        (repo / "main.js").write_text('import { canFinish } from "./examples/intake/finish.js"\n'
                                      f'export const ready = {call}\n')
    for path, code in source.items():
        (repo / path).write_text(code)
    (repo / "unselected.txt").write_text("Local-only control\n")
    git(repo, "init", "-q", "--template=", "--object-format=sha1")
    git(repo, "add", "--all")
    git(repo, "-c", "user.name=Example", "-c", "user.email=demo@ensemble.invalid",
        "commit", "-qm", "Example before onboarding repair", stamp="1700000000 +0000")
    base = git(repo, "rev-parse", "HEAD")
    suite = work / "additional.ndjson"
    command = ["ensemble", "solve", "--repo", repo, "--commit", base, *choice,
               "--team-only", "--holdout", holdout, "--fleet", suite]

    def packages(files, bad):
        if matrix:
            return finish_matrix(files, jobs, bad, event)
        return return_cases(files, jobs, bad) if portfolio else cases(files[PATH], jobs, bad)

    def request(label, approve=None, allowed=True):
        bundle = work / f"{label}.bundle"
        args = command + ["--out", bundle]
        if approve:
            args += ["--approve", approve]
        ret = sp.run([*args, GOAL], env=env, stdout=sp.PIPE, stderr=sp.PIPE, timeout=600)
        print(ret.stderr.decode().strip(), flush=True)
        if label == "over-budget":
            require(b"workspace does not allow this delivery matrix" in ret.stderr, "unexpected reason for refusal")
        require((ret.returncode == 0) == allowed, label+" unexpected command status")
        require(bundle.exists() == (approve is not None and allowed), "review export gate failed")
        if ret.stdout:
            (work / f"{label}.json").write_bytes(ret.stdout)
            return json.loads(ret.stdout)
        return None

    def write(bad):
        with suite.open("w") as f:
            for row in packages(source, bad):
                print(json.dumps(row), file=f)

    if matrix:
        # An over-limit request must stop before model work.
        raw = next(finish_matrix(source, jobs, event=event))
        raw["matrix"]["jobSeconds"] = 60
        suite.write_text(json.dumps(raw) + "\n")
        require(request("over-budget", allowed=False) is None, "previewed a matrix over the worker allowance")
    write(True)
    refused = request("first-preview")
    require(refused["fleet"]["fileSHA256"] == sha256(suite.read_bytes()).hexdigest(), "wrong input pin")
    if matrix:
        require(refused["fleet"]["maximumWorkerSeconds"] == 2925 and
                refused["fleet"]["template"]["matrix"], "missing matrix or worker ceiling")
    if portfolio:
        require(refused["fleet"]["helpers"] == HELPERS and refused["fleet"]["template"]["helperCount"] == 1,
                "approval did not identify helper order")
    write(False)
    require(request("wrong-approval", refused["approval"], False) is None, "accepted changed answer")
    write(True)
    stopped = request("rejected", refused["approval"], False)
    first = stopped["fleet"]
    require(stopped["action"] == "withheld" and first["passed"] is False
            and first["jobsReplayed"] == jobs and first["grades"]["passed"] == count-1, "wrong withheld result")
    write(False)
    preview = request("second-preview")
    completed = request("accepted", preview["approval"])
    second = completed["fleet"]
    require(second["passed"] and second["grades"]["passed"] == count and second["jobsReplayed"] == jobs
            and second["delivery"]["pin"] == first["delivery"]["pin"]
            and completed["holdout"]["passed"] and first["mission"] != second["mission"]
            and second["delivery"]["patchSHA256"] == completed["patchSHA256"]
            and completed["mission"] == stopped["mission"] == second["delivery"]["mission"]
            and completed["verified"], "unexpected accepted delivery")
    repeated = request("retried", preview["approval"])
    require(second == repeated["fleet"], "repeated verification started new work")
    require(completed.get("verdictUnix", 0) > 0 and completed == repeated
            and (work / "accepted.bundle").read_bytes() == (work / "retried.bundle").read_bytes(),
            "exported receipt or Git objects changed on retry")
    git(repo, "bundle", "verify", str(work / "accepted.bundle"))
    require(git(repo, "rev-parse", "HEAD") == base and not git(repo, "status", "--porcelain"),
            "original repository changed")
    # Reconstruct the verified program from Git without moving the test
    # checkout or choosing a file from a received work item.
    git(repo, "bundle", "unbundle", str(work / "accepted.bundle"))
    commit = completed["commit"]
    require(git(repo, "rev-parse", commit+"^") == base, "wrong base commit")
    require(git(repo, "diff", "--name-only", base, commit).splitlines() == sorted(paths), "wrong files changed")
    checked = {}
    for path in paths:
        checked[path] = sp.check_output(["git", "-c", "core.hooksPath=/dev/null", "show", commit+":"+path],
                                        cwd=repo, env=dict(PATH=env["PATH"], HOME=str(repo), GIT_CONFIG_NOSYSTEM="1",
                                                          GIT_CONFIG_GLOBAL="/dev/null"), timeout=30).decode()
        require(checked[path] != source[path], "unchanged target")
    if module:
        # Never pass a proposed patch to a host interpreter. The separate
        # engine test accepts only its own two exact, repository-authored fixtures.
        if event:
            require(first["profile"]["objectInput"] and second["profile"]["objectInput"] and
                    preview["fleet"]["objectFields"] == ["verified", "completed", "required"], "lost the input layout")
        sp.run(["node", "web/scripts/check-named-module.mjs", *(["--event"] if event else [])], cwd=root, env={"PATH": env["PATH"]},
               input=json.dumps([source[FINISH], checked[FINISH]]).encode(), timeout=30, check=True)
    for label, record in [("rejected", first), ("accepted", second)]:
        copied = work / (label + ".ndjson")
        with copied.open("w") as f:
            for row in packages(checked, label=="rejected"):
                print(json.dumps(row), file=f)
        info = json.loads(sp.check_output(["ensemble", "corpus", "check", copied], env=env, timeout=30))
        require(info == {k:v for k,v in record["profile"].items() if k != "checker"},
                "independently rebuilt manifest differs")
        trace = sp.check_output(["ensemble", "intervals", record["mission"]], env=env, timeout=30)
        require(b'"args"' not in trace and b'"expect"' not in trace, "cases in timing record")
        (work / (label + "-trace.ndjson")).write_bytes(trace)
    require(first["profile"]["program"] == second["profile"]["program"] and
            first["profile"]["digest"] != second["profile"]["digest"], "changed patch or repeated suite")
    if browser:
        public = {key: env[key] for key in ("PATH", "HOME")}
        sp.run(["node", "web/scripts/delivery-pilot.mjs", env["ENSEMBLE_ORIGIN"], work],
               env=public, cwd=root, check=True, timeout=160)
    print(f"One revision · {completed['checks']} original + {completed['holdout']['total']} private · "
          f"{count-1}/{count} withheld · {count}/{count} exported · both independently replayed · retry matched", flush=True)


if __name__ == "__main__":
    import argparse
    parser = argparse.ArgumentParser(description="Generate extra synthetic checks for a sample onboarding change.")
    parser.add_argument("--jobs", type=int, default=48)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--finish-matrix", action="store_true", help="use a Boolean matrix for finish.js")
    mode.add_argument("--return-flow", action="store_true", help="use destination.js with invitation.js")
    args = parser.parse_args()
    root = Path(__file__).resolve().parents[1]
    if args.finish_matrix:
        suite = finish_matrix({FINISH: (root/FINISH).read_text()}, args.jobs)
    elif args.return_flow:
        suite = return_cases({name: (root/name).read_text() for name in (HANDLER, INVITATION)}, args.jobs)
    else:
        suite = cases((root/PATH).read_text(), args.jobs)
    for row in suite:
        print(json.dumps(row, separators=(",", ":")))
