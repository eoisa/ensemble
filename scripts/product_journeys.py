"""Synthetic four-file changes for the ordinary local owner trial."""

from collections import Counter
from collections.abc import Callable, Iterator
from dataclasses import dataclass
from itertools import product
import hashlib
import json
import os
from pathlib import Path
import subprocess as sp


class Files:
    def plan(self, directory, faults):
        records = self.files(faults)
        for path, _, source in records:
            name = directory / path
            name.parent.mkdir(parents=True, exist_ok=True)
            name.write_text(source)
        target, *helpers = (dict(path=p, function=fn) for p, fn, _ in records)
        return dict(group=self.name, brief=self.brief, checks=dict(**target, helpers=helpers, cases=list(self.examples(False))))

    def owner(self):
        path, name, _ = self.files(())[0]
        return dict(path=path, function=name, groups=[dict(name="offsite", cases=list(self.examples(True)))])


@dataclass(frozen=True)
class ScenarioArea(Files):
    name: str
    brief: str
    route: str
    programs: tuple[tuple[str, str, str, str, str], ...]
    examples: Callable[[bool], Iterator[dict]]

    def files(self, changes):
        result = []
        for i, (name, args, body, replacement, wrong) in enumerate(self.programs):
            if body.count(replacement) != 1:
                raise ValueError("the editable expression must be unique")
            if i in changes:
                body = body.replace(replacement, wrong)
            js = f"function {name}({args}) {{\n  " + "\n  ".join(body.splitlines()) + "\n}\n"
            result.append((f"src/{self.route}/{name}.js", name, js))
        return result


@dataclass(frozen=True)
class Area(Files):
    name: str
    brief: str
    route: str
    checks: tuple
    # Conditions in the order they apply. The model sees the brief and
    # selected source. The operator's independent expected tables stay here.
    flags: tuple
    boundary: int
    age: tuple
    capacity: tuple
    answers: tuple
    args: tuple

    def files(self, changes):
        role, timing, space = (rule[0] for rule in self.checks)
        first, second, hours, count, limit, pause = self.args
        invalid, late, full, held, final = self.answers
        files = []
        # The entry point is always the first path. Keep file names the same
        # on the broken and reference commits.
        code = [
            f'if (!{role}({first}, {second})) return "{invalid}";',
            f'if (!{timing}({hours})) return "{late}";',
            f'if (!{space}({count}, {limit})) return "{full}";',
            f'if ({pause}) return "{final if 0 in changes else held}";',
            f'return "{final}";',
        ]

        def add(name, args, body):
            path = f"src/{self.route}/{name}.js"
            js = f"function {name}({', '.join(args)}) {{\n  " + "\n  ".join(body) + "\n}\n"
            files.append((path, name, js))

        add(self.route, self.args, code)
        for i, (name, healthy, defect) in enumerate(self.checks, 1):
            values = [(first, second), (hours,), (count, limit)][i-1]
            add(name, values, (defect if i in changes else healthy).splitlines())
        return files

    def examples(self, private):
        # The expected states below use enumerated truth tables, independent
        # of the source expression and of which statement was changed.
        limit = 37 if private else 5
        ages = (0, self.boundary, self.boundary + 25) if private else (
            self.boundary-1, self.boundary, self.boundary+1)
        counts = (0, limit, limit+12) if private else (limit-1, limit, limit+1)
        for i, j, k, pause in product(range(4), range(3), range(3), (False, True)):
            a, b = divmod(i, 2)
            result = next(n for n, ok in enumerate((
                self.flags[i], self.age[j], self.capacity[k], not pause, False)) if not ok)
            yield dict(args=[bool(a), bool(b), ages[j], counts[k], limit, pause], expect=self.answers[result])


# (helper name, healthy statements, defective statements)
AREAS = [
    Area("Workshop",
         "For a first workshop, return confirm unless the attendee registered and agreed to the rules. "
         "Then return expired for an offer at least 24 hours old. Return waitlist when attendance "
         "has reached the seat count. Otherwise return paused during a pause, or enrolled.",
         "enroll", (
             ("mayAttend", "if (!registered || !agreed) return false;\nreturn true;",
              "if (!registered && !agreed) return false;\nreturn true;"),
             ("validOffer", "return hours < 24;", "return hours <= 24;"),
             ("roomLeft", "return attendance < seats;", "return attendance <= seats;")),
         (0, 0, 0, 1), 24, (1, 0, 0), (1, 0, 0),
         ("confirm", "expired", "waitlist", "paused", "enrolled"),
         ("registered", "agreed", "hours", "attendance", "seats", "paused")),
    Area("Showcase",
         "For someone's first showcase, an author or an editor can submit. Return role when neither "
         "applies. Return pending until at least 8 hours have passed. Then return oversize only if "
         "the image count exceeds the allowance. Otherwise return draft for a draft, or visible.",
         "showcase", (
             ("canSubmit", "if (!author && !editor) return false;\nreturn true;",
              "if (!author || !editor) return false;\nreturn true;"),
             ("reviewReady", "return hours >= 8;", "return hours > 8;"),
             ("withinQuota", "return images <= allowance;", "return images < allowance;")),
         (0, 1, 1, 1), 8, (0, 1, 1), (1, 1, 0),
         ("role", "pending", "oversize", "draft", "visible"),
         ("author", "editor", "hours", "images", "allowance", "draft")),
    Area("Orientation",
         "A new learner needs a profile and a mentor. Return match if either is missing. Return "
         "reschedule for a booking more than 72 hours old. Return practice if fewer than the required "
         "lessons have been completed. After that return review for a flagged submission, or ready.",
         "orient", (
             ("hasMatch", "if (!profile || !mentor) return false;\nreturn true;",
              "if (!profile && !mentor) return false;\nreturn true;"),
             ("stillBooked", "return hours <= 72;", "return hours < 72;"),
             ("enoughLessons", "return lessons >= required;", "return lessons > required;")),
         (0, 0, 0, 1), 72, (1, 1, 0), (0, 1, 1),
         ("match", "reschedule", "practice", "review", "ready"),
         ("profile", "mentor", "hours", "lessons", "required", "flagged")),
]


@dataclass(frozen=True)
class Study:
    key: str
    name: str
    outcome: str
    areas: tuple
    counts: tuple
    middle: tuple
    expected: tuple


COMMUNITY = Study("community-four-files", "Learning community",
                  "First visit completed in 24 hours", tuple(AREAS),
                  ((120, 200), (30, 70), (150, 260)), ((0, 1), (1, 2), (2, 3)),
                  ((80, 140, "lower_priority", False), (160, 400, "selected", False),
                   (220, 520, "already_passing", True)))


def schedule(study=COMMUNITY):
    # Three defect counts per area. Each pair gets the
    # same commit and question. Alternate the discussion order.
    for i, area in enumerate(study.areas):
        for j, defects in enumerate(([(i+1) % 4], study.middle[i], [0, 1, 2, 3])):
            yield f"{area.route}_{len(defects)}", i, defects, bool((i+j) % 2)
    yield "clean", 0, [], True


def portfolio(repo, selected, faults, study):
    # The busiest area has the most incompletions but passes every
    # example. Of the two failing areas the desired one has the larger
    # count, while the other one has the higher failure rate.
    areas, csv = [], ["path,period,finished,started"]
    for i, area in enumerate(study.areas):
        order = (i-selected) % len(study.areas)
        bad = [faults, [2] if faults else [], []][order]
        areas.append(area.plan(repo, bad))
        success, size = study.counts[order]
        for week in (1, 2):
            csv.append(f"{area.name},week{week},{success},{size}")
    return dict(name=study.name, areas=areas, outcome=dict(
        name=study.outcome, group="path", successes="finished",
        trials="started", csv="\n".join(csv)+"\n"))


def dump(path, value):
    with path.open("x") as f:
        json.dump(value, f, indent=2)
        f.write("\n")


def prepare(base, env, study=COMMUNITY):
    repo = base / "product"
    repo.mkdir()
    git_env = dict(env, GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_SYSTEM=os.devnull,
                   GIT_AUTHOR_NAME=study.name, GIT_COMMITTER_NAME=study.name,
                   GIT_AUTHOR_EMAIL="test@example.invalid", GIT_COMMITTER_EMAIL="test@example.invalid",
                   GIT_AUTHOR_DATE="2026-12-01T10:00:00Z", GIT_COMMITTER_DATE="2026-12-01T10:00:00Z")

    def git(*args):
        return sp.check_output(["git", "-c", "core.hooksPath=" + os.devnull, *args],
                               env=git_env, cwd=repo, text=True, timeout=30).strip()

    git("init", "--template=", "-q", "--initial-branch=main", "--object-format=sha1")
    tests, truth = [], {}
    for key, index, defects, order in schedule(study):
        plan = portfolio(repo, index, defects, study)
        git("add", "src")
        git("commit", "-qm", "Synthetic product revision")
        commit = git("rev-parse", "HEAD")
        path = key+".json"
        dump(base / path, plan)
        owner = key+"-extra.json"
        if defects:
            dump(base / owner, study.areas[index].owner())
        for team in (order, not order):
            name = key + ("_team" if team else "_alone")
            case = dict(id=name, goal="Make onboarding better.", commit=commit, portfolio=path, teamOnly=team)
            if defects:
                case["holdout"] = owner
            tests.append(case)
            area = study.areas[index]
            files = [f for f, _, _ in area.files(())]
            truth[name] = dict(group=area.name if defects else "", files=sorted(files),
                               broken=sorted(files[j] for j in defects))
    suite = base / "goals.json"
    dump(suite, dict(version=1, study=study.key, cases=tests))
    return repo, suite, truth

def require(ok, message):
    if not ok:
        raise RuntimeError(message)


def digest(file):
    return hashlib.sha256(file.read_bytes()).hexdigest()


def validate(plan, suite, truth, origin, study=COMMUNITY, *, profile="ensemble-qwen3-4b"):
    require(plan["version"] == 1 and plan["study"] == study.key and
            plan["suiteSHA256"] == digest(suite) and len(plan["cases"]) == len(truth) == 20
            and plan["missions"] == 18 and plan["maxModelTurns"] == 18*96,
            "incomplete trial preview")
    for test, row in zip(json.loads(suite.read_bytes())["cases"], plan["cases"], strict=True):
        key = test["id"]
        want = truth[key]
        require(key == row["id"], "changed trial order")
        if not want["broken"]:
            src = row["noChange"]
            areas = src["selection"]["areas"]
            require(src["action"] == "no_change" and "solve" not in row and src["base"] == test["commit"]
                    and len(areas) == 3 and all(a["decision"] == "already_passing" and a["passed"] == 72
                                              for a in areas), "clean product should stay unchanged")
            continue
        p = row["solve"]
        src = p["source"]
        checks = row["privateChecks"]
        require(p["tenant"] == "pilot-northstar" and p["workspace"] == "product" and p["actor"] == "alex"
                and p["origin"] == origin and p["profile"] == profile
                and p["goal"] == test["goal"] and p["teamOnly"] is test["teamOnly"]
                and p["callLimit"] == 96 and src["base"] == test["commit"] and src["checks"] == 72
                and checks["total"] == 72 and checks["sha256"] == digest(suite.parent / test["holdout"])
                and sorted(f["path"] for f in src["files"]) == want["files"]
                and src["selection"]["selected"] == want["group"] and p["checker"] == src["selection"]["checker"],
                "unexpected account, job limit, source or area for "+key)
        areas = src["selection"]["areas"]
        require(sorted((a["nonCompletions"], a["trials"], a["decision"], a["passed"] == 72)
                       for a in areas) == list(study.expected),
                "unexpected evidence for "+key)
    print("18 local missions and two clean controls · three surveys each · selection checked", flush=True)


def summarize(target, plan, report, truth):
    require(report["approval"] == plan["approval"] and report["plannedMissions"] == 18
            and report["complete"] is True and report["noChange"] == 2 and report["unassessed"] == 0,
            "incomplete study. Keep all cases and inspect the report")
    files = {"report.json", "plan.json"}
    seen = set()
    totals = Counter()
    turns = 0
    for i, (job, row) in enumerate(zip(plan["cases"], report["cases"], strict=True), 1):
        key = job["id"]
        want = truth[key]
        status = row["status"]
        require(key == row["id"] and 0 <= row["modelTurns"] <= 96, "changed case or cost")
        if not want["broken"]:
            require(status == "no_change" and not row.get("mission") and not row["modelTurns"],
                    "attempted a change on the clean control")
            continue
        mission = row["mission"]
        require(mission and mission not in seen and status in {"accepted", "stopped", "withheld"},
                "missing or repeated mission")
        seen.add(mission)
        totals[status] += 1
        turns += row["modelTurns"]
        stem = f"case-{i:02d}"
        changed = []
        if status == "stopped":
            require(row["missionState"] in {"blocked", "failed"}, "invalid stopped case")
        else:
            require(row["missionState"] == "delivered" and row["privateExamples"] == 72
                    and row["before"] == job["privateChecks"]["groups"][0]["baseline"]
                    and 0 <= row["after"] <= 72 and (row["after"] == 72) == (status == "accepted"),
                    "invalid private grade")
            for ext, key_hash in (("json", "receipt"), ("patch", "patch"), ("bundle", "bundle")):
                if status == "withheld" and ext != "json":
                    continue
                path = target / (stem+"."+ext)
                require(not path.is_symlink() and digest(path) == row[key_hash+"SHA256"], "delivery digest changed")
                files.add(path.name)
            if status == "accepted":
                changed = sorted(line[6:] for line in (target / (stem+".patch")).read_text().splitlines()
                                 if line.startswith("--- a/"))
                require(changed and set(changed) <= set(want["files"]), "unapproved path")
                totals["exact"] += int(changed == want["broken"])
        print(f'{key} · {status} · {row["modelTurns"]} turns · {len(changed)} files · '
              f'{len(set(changed) - set(want["broken"]))} extra', flush=True)
    require(files == {p.name for p in target.iterdir()} and len(seen) == 18 and turns == report["modelTurns"]
            and all(totals[k] == report[k] for k in ("accepted", "withheld", "stopped"))
            and report["allAccepted"] is (totals["accepted"] == 18), "report totals or evidence changed")
    print(f'{totals["accepted"]}/18 accepted · {totals["exact"]}/18 changed exactly the faulty files · '
          f'{turns} total model turns · 2/2 clean controls', flush=True)
    return totals


def replay(repo, suite, target, report, env):
    sha = digest(target / "report.json")
    print("Retain this report SHA-256", sha, flush=True)
    if report["accepted"] == 0:
        print("No accepted changes to replay.", flush=True)
        return
    row = json.loads(sp.check_output(["ensemble", "trial-replay", "--repo", repo, "--suite", suite,
                                      "--results", target, "--report-sha256", sha],
                                     env={"PATH": env["PATH"]}, timeout=900))
    require(row["reportSHA256"] == sha and row["replayed"] == report["accepted"] == row["accepted"]
            and row["protectedExamples"] == row["privateExamples"] == row["replayed"] * 72,
            "incomplete replay")
    print("Independent replay", json.dumps(row, sort_keys=True), flush=True)


def check_collector(verify_requests, verify_discussion):
    """Check all usage call signatures before the first local model turn."""
    from inspect import signature
    from mission_bench import measure
    from handoff import cli

    for fn, n, options in ((measure, 7, {"count_invalidated": True}), (cli, 3, {}),
                           (verify_requests, 4, {}), (verify_discussion, 5, {})):
        try:
            signature(fn).bind(*([None] * n), **options)
        except (TypeError, ValueError) as error:
            raise RuntimeError("incompatible trial collector before dispatch. "
                               "Use matching versions of pilot, handoff, product_journeys and mission_bench") from error


def measure_all(env, out, plan, report, verify_requests, verify_discussion):
    from handoff import cli
    from mission_bench import measure

    def call(*args):
        return cli(env, *args)

    observed = []
    errors = []
    for i, (job, row) in enumerate(zip(plan["cases"], report["cases"], strict=True), 1):
        if not row.get("mission"):
            continue
        root = out / f"activity-{i:02d}"
        root.mkdir()
        try:
            detail = call("status", row["mission"])
            mode = job["solve"]["teamOnly"]
            activity = measure(call, root, job["solve"]["goal"], mode, detail,
                               verify_requests, verify_discussion, count_invalidated=True)
            require(activity["calls"] == row["modelTurns"] and
                    detail["mission"]["state"] == row["missionState"], "usage or final state differs")
            # Keep each verified usage row before moving to the next mission.
            # Only a complete, validated run produces the top-level usage file.
            value = dict(id=row["id"], mission=row["mission"], teamOnly=mode, **activity)
            dump(root / "verified-usage.json", value)
            observed.append(value)
        except Exception as error:
            # Collect the remaining rows before the disposable workspace is removed.
            errors.append(f"{row['id']} ({error})")
    require(not errors, "usage validation failed for " + ", ".join(errors))
    dump(out / "usage.json", observed)
    print("Matched request and usage ledgers for", len(observed), "missions", flush=True)


def run(env, out, verify_requests, verify_discussion, *, preview, study=COMMUNITY):
    repo, suite, truth = prepare(out, env, study)
    target = out / "result"
    command = ["ensemble", "trial", "--repo", repo, "--suite", suite, "--out", target]
    print("Reproducing the current behavior of all three areas for each case", flush=True)
    with (out / "preview.json").open("xb") as f:
        sp.run(command, env=env, stdout=f, check=True, timeout=600)
    plan = json.loads((out / "preview.json").read_bytes())
    validate(plan, suite, truth, env["ENSEMBLE_ORIGIN"], study)
    if preview:
        return
    check_collector(verify_requests, verify_discussion)
    print("Starting the frozen 18-mission trial on the disposable local service", flush=True)
    with (out / "trial.json").open("xb") as f:
        run = sp.run([*command, "--approve", plan["approval"]], env=env, stdout=f, timeout=10800)
    # ensemble trial intentionally exits nonzero when any delivery is withheld
    # or stopped. Keep that outcome in the denominator.
    report = json.loads((target / "report.json").read_bytes())
    require(run.returncode >= 0 and (run.returncode == 0) == report["allAccepted"] and
            (out / "trial.json").read_bytes() == (target / "report.json").read_bytes() and
            plan == json.loads((target / "plan.json").read_bytes()), "unexpected trial status or changed plan")
    summarize(target, plan, report, truth)
    # The disposable database goes away at exit. Preserve the usage
    # evidence even when offline replay fails, and vice versa.
    try:
        measure_all(env, out, plan, report, verify_requests, verify_discussion)
    finally:
        replay(repo, suite, target, report, env)
