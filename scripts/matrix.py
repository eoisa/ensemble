"""Measure real progress on a bounded, exhaustive three-person invitation queue."""

import hashlib
import json
import os
from pathlib import Path
import subprocess as sp
import time


def run_timed(args, *, timeout, window=86400, **kwargs):
    """Keep long CLI timeouts representable by a signed millisecond poll."""
    if timeout <= window:
        return sp.run(args, timeout=timeout, **kwargs)
    # A matrix can have thousands of waves. Polling its full worst-case
    # duration at once overflows on some platforms, even on an immediate
    # response. Rejoin the same process, retaining all output and deadline.
    with sp.Popen(args, **kwargs) as child:
        deadline = time.monotonic() + timeout
        try:
            while True:
                left = deadline - time.monotonic()
                if left <= 0:
                    raise sp.TimeoutExpired(args, timeout)
                try:
                    out, err = child.communicate(timeout=min(window, left))
                except sp.TimeoutExpired:
                    continue
                return sp.CompletedProcess(args, child.returncode, out, err)
        except BaseException:
            child.kill()
            child.wait()
            raise


def definition(days, seconds):
    # Sort in the product. Derive the expected winner from comparisons,
    # including the losing tie for the last person to join the queue.
    axes = []
    for name in ("last", "first", "second"):
        axes.extend([dict(name=name + "Days", range=[1, days]),
                     dict(name=name + "Tier", range=[0, 1])])
    axes += [dict(name="available", range=[1, 2]), dict(name="verified", values=[True, False])]

    def ahead(name):
        return [[dict(left="lastTier", op="gt", right=name + "Tier")],
                [dict(left="lastTier", op="eq", right=name + "Tier"),
                 dict(left="lastDays", op="gt", right=name + "Days")]]

    either = ahead("first") + ahead("second")
    wins = [a + b for a in ahead("first") for b in ahead("second")]
    wins += [a + [dict(left="available", op="eq", value=2)] for a in either]
    rules = [[dict(left="verified", op="eq", value=True)] + rule for rule in wins]
    source = """function invite(days, tier, firstDays, firstTier, secondDays, secondTier, seats, verified) {
  const people = [
    {days: firstDays, tier: firstTier, order: 0},
    {days: secondDays, tier: secondTier, order: 1},
    {days, tier, order: 2}
  ];
  people.sort((a, b) => b.tier - a.tier || b.days - a.days || a.order - b.order);
  const selected = people.slice(0, seats).some(person => person.order === 2);
  return verified && selected;
}
"""
    return dict(name="Last invitation in a three-person queue", base="queue-v1",
                brief="Select by membership tier and days waiting. Earlier applicants win ties. "
                      "Check whether the last applicant is selected and verified.",
                files={"queue.js": source}, path="queue.js", function="invite", jobs=4,
                cases=32 * days**3, authorized=True,
                provenance="Synthetic queues covering every tier, waiting time, seat count and verification status",
                matrix=dict(axes=axes, anyOf=rules, allow=[2, 1, 1, 0, 1, 0, 1, True],
                            deny=[2, 1, 2, 1, 2, 1, 2, True], jobSeconds=seconds))


def prepare(env, out, sustained, recovery=None):
    if recovery:
        data = recovery.queue(sustained)
    else:
        data = definition(78 if sustained else 10, 3600 if sustained else 60)
    if recovery or sustained:
        # Only the disposable northstar workspace opts into the exact job.
        cfg = Path(env["ENSEMBLE_CONFIG"])
        current = json.loads(cfg.read_text())
        module = Path(env["ENSEMBLE_EVALUATOR"])
        limit = data["matrix"]["jobSeconds"]
        calls = data["jobs"] + data["matrix"].get("retries", 0)
        settings = dict(cases=data["cases"], jobSeconds=limit, workerSeconds=limit * calls)
        tenant = next(w for w in current["workspaces"] if w["tenant"] == "evaluation-northstar")
        if data["matrix"].get("engine") == "cel-v1":
            evaluator = json.loads(sp.check_output(["ensemble", "corpus", "policy-digest"], env=env, timeout=20))
        else:
            evaluator = dict(module=str(module), sha256=hashlib.sha256(module.read_bytes()).hexdigest())
        tenant["evaluator"] = dict(evaluator, matrix=settings)
        cfg.write_text(json.dumps(current))
        sp.run(["ensemble", "sync"], env=env, check=True, timeout=30)
    path = out / "matrix.ndjson"
    path.write_text(json.dumps(data, separators=(",", ":")) + "\n")
    return path


def process_diagnostic(run, mid, seconds=120):
    """Follow executor cursors even after a failure. Never label a prefix complete."""
    deadline = time.monotonic() + seconds
    combined = dict(items=[], incomplete=True)
    seen, after = set(), []
    while True:
        try:
            budget = deadline - time.monotonic()
            ensure(budget > 0, "executor capture deadline")
            page = run("executors", mid, *after, seconds=budget)
            current = page["revision"]
            ensure(type(current) is int and current > 0 and
                   combined.get("revision", current) == current, "different executor revision")
            items = page["items"]
            ensure(isinstance(items, list) and len(items) <= 16 and (items or not after),
                   "wrong number of executors")
            names = [entry["executor"] for entry in items]
            cursor = page.get("next")
            ensure(all(type(k) is str and k for k in names) and len(set(names)) == len(names)
                   and seen.isdisjoint(names) and (cursor is None or
                   len(names) == 16 and cursor == names[-1]), "invalid executor cursor or overlap")
            seen.update(names)
            combined.update(revision=current)
            combined["items"].extend(items)
            if cursor is None:
                del combined["incomplete"]
                combined.pop("next", None)
                return combined
            combined["next"] = cursor
            after = [cursor]
        except Exception:
            # The original failure is more important than a later request
            # or parsing error. Keep every independently valid page so far.
            print("Incomplete executor diagnostic after", len(seen), "processes", flush=True)
            return combined


def save_failed_run(run, save, mid):
    # Private diagnostics only. Never feed an incomplete run to the
    # published archive reader or overwrite successful evidence.
    for command in ("status", "executors", "activity", "intervals"):
        args = [command]
        if command in ("activity", "intervals"):
            args.append("--planned")
        try:
            out = "failure-intervals.ndjson" if command == "intervals" else None
            value = (process_diagnostic(run, mid, seconds=15) if command == "executors"
                     else run(*args, mid, seconds=15, output=out))
            if out is None:
                save("failure-" + command + ".json", value)
        except Exception:
            print("No failure diagnostic for", command, flush=True)


def exercise(path, sustained, run, save, require, fleet=None, *, stop_only=False, selection_only=False):
    if fleet:
        target, offset, duration = fleet.window(sustained)
        slots = fleet.limit
    else:
        target, offset, duration = 3, 15 if sustained else 1, 1800 if sustained else 1
        slots = 4
    src = save("source.json", run("corpus", "import", str(path)))
    manifest = src["manifest"]
    require(manifest == run("corpus", "check", str(path)), "registration changed")
    digest = manifest["digest"]
    limit = manifest["jobSeconds"]
    cases = manifest["cases"]
    jobs = manifest["jobs"]
    require(jobs == slots + getattr(fleet, "additional_jobs", 0), "unexpected number of partitions")
    if selection_only:
        print(f"Rehearsing a choice of two programs with {cases:,} combinations each. "
              "No checkers will start.", flush=True)
    else:
        print(f"Starting {cases:,} real input combinations in {jobs:,} jobs on {slots:,} workers. "
              f"Predeclared {target} active for {duration} s starting at +{offset} s.", flush=True)
    params = ["run", "--corpus", src["id"], "--measure", str(target),
              "--seconds", str(duration), "--after", str(offset)]
    if fleet and slots > 16:
        params += ["--review-slots", str(slots)]
        if slots > 1000:
            params += ["--review-large"]
    title = "Check private thread reads at expiry" if manifest.get("engine") == "cel-v1" else "Check eligibility for an invitation"
    run(*params, title, failure="400")
    led = fleet is not None and getattr(fleet, "selection", False)
    if led:
        alternate = fleet.prepare_offer(path, run, save)
    if selection_only:
        require(led and not stop_only, "choose a selection rehearsal")
    if fleet and hasattr(fleet, "baseline") and not selection_only:
        fleet.baseline(run, save)
    if "ENSEMBLE_TRIAL_EPOCH" in os.environ:
        from peer_cell import align_primary
        align_primary(os.environ["ENSEMBLE_TRIAL_EPOCH"], manifest, target, offset, duration, led=led, seats=slots)
    started = time.monotonic()
    if led:
        initial = fleet.select(run, save, src, params, alternate)
        mid = initial["id"]
        save("issued.json", initial)
        if selection_only:
            return fleet.stop_after_choice(run, save, initial)
    else:
        mid = run(*params, "--matrix-id", digest, title)["id"]
        initial = save("issued.json", run("status", mid)["mission"])
    plan = initial["measurement"]["id"]
    if manifest.get("engine") == "cel-v1" and target in (2100, 25000):
        # Only the synthetic exercise's public timing crosses to an optional
        # observer. Do not copy any endpoint, credential or configuration.
        keys = ("id", "created", "generation", "revision", "target", "afterSeconds", "durationSeconds")
        schedule = {k: initial["measurement"][k] for k in keys}
        print("ENSEMBLE_WINDOW " + json.dumps(dict(id=mid, measurement=schedule), separators=(",", ":")), flush=True)
    require(initial["corpus"]["digest"] == digest, "matrix changed")
    run("status", mid, failure="404", profile="juniper/alex")
    other = "juniper/alex"
    if fleet and slots > 16:
        try:
            approval = fleet.increase(run, initial)
        except Exception:
            save("stopped.json", run("status", mid))
            save("ledger.json", process_diagnostic(run, mid))
            raise
        save("scale.json", dict(decision=approval, after=time.monotonic() - started, source=initial["snapshot"]))
    observations = []
    for _ in range(600 if jobs > 1000 else 100):
        latest = run("status", mid)
        count = latest["counts"]["leased"]
        if not observations or observations[-1]["leased"] != count:
            observations.append(dict(after=time.monotonic() - started, leased=count))
            if jobs > 1000 and len(observations) % 10 == 1:
                print(f"Leased {count:,} at +{observations[-1]['after']:.3f}s", flush=True)
        if count == slots:
            break
        if latest["mission"]["state"] != "running":
            save("stopped.json", latest)
            save("ledger.json", process_diagnostic(run, mid))
            save("ramp.json", observations)
            raise RuntimeError(f"stopped before full admission after reaching {max(r['leased'] for r in observations)} leases")
        time.sleep(0.1)
    else:
        save("stopped.json", latest)
        save("ledger.json", process_diagnostic(run, mid))
        save("ramp.json", observations)
        raise RuntimeError("no concurrent reservations")
    if jobs > 40 or manifest.get("engine") == "cel-v1":
        save("ramp.json", observations)
        print(f"Observed all {slots:,} reservations at +{observations[-1]['after']:.3f}s", flush=True)
    if fleet:
        try:
            peer_time = fleet.recover(run, initial, save, sustained, started)
        except Exception:
            # The disposable database will be dropped on exit. A failing
            # probe must not erase the primary outcome or mask its own error.
            if manifest.get("engine") != "cel-v1":
                save_failed_run(run, save, mid)
            raise
        if stop_only:
            require(fleet.interrupts_plan and manifest.get("engine") == "cel-v1", "expected a policy drill")
            fleet.pause_primary(run, initial, save)
            return lambda: fleet.review(path.parent, sustained)
    else:
        start = time.monotonic()
        peer = run("run", "Make onboarding better.", profile=other)["id"]
        run("watch", peer, output="peer.log", seconds=120, profile=other)
        peer_time = time.monotonic() - start
        require(len(run("status", peer, profile=other)["effects"]) == 4, "peer mission incomplete")
        require(run("status", mid)["mission"]["state"] == "running",
                "the second customer did not finish during evaluation")
        print(f"Second workspace delivered in {peer_time:.3f}s including CLI polling", flush=True)
    try:
        run("watch", mid, output="run.log", seconds=limit+300)
    except Exception:
        save("stopped.json", run("status", mid))
        save("ledger.json", process_diagnostic(run, mid))
        raise
    wall = time.monotonic() - started
    detail = run("status", mid)
    m = detail["mission"]
    want = dict(jobs=jobs, passing=jobs, cases=cases, passed=cases)
    require(m["state"] == "delivered" and m["measurement"]["id"] == plan and
            m["tally"] == want and m["spent"] == m["held"] == 0 and not m["forum"] and
            not m["publish"] and not detail["effects"] and detail["counts"]["accepted"] == jobs + (fleet.supervisors if fleet else 1),
            "incomplete matrix or unexpected effect")
    if fleet:
        require(m["slots"] == max(16, slots) and not m.get("partial"), "changed slots or leftover progress")
        fleet.check(run, mid, save, jobs)
    save("latencies.json", dict(firstMission=wall, otherMission=peer_time))
    print(f"All combinations matched. {wall:.3f}s including peer probes and CLI polling", flush=True)
    interrupted = fleet is not None and fleet.interrupts_plan
    if interrupted:
        run("activity", "--planned", mid, failure="409")
        run("intervals", "--planned", mid, failure="409")
    for mode in (("elapsed",) if interrupted else ("elapsed", "planned")):
        flags = ["--planned"] if mode == "planned" else []
        key = ["--plan-id", plan] if flags else []
        result = save(mode + ".json", run("activity", *flags, mid))["summary"]
        trace = path.parent / (mode + ".ndjson")
        run("intervals", *flags, mid, output=trace.name)
        record = run("capacity", "recount", "--corpus", str(path), *key, str(trace))
        require(record["result"] == result and result["coverage"]["finished"] == want
                and result["coverage"]["complete"] and result["meanWorkersOnModels"] == 0
                and result["peakActive"] <= slots, "inconsistent activity evidence")
        if flags:
            require(result["window"]["target"] == target and result["window"]["durationNs"] == duration * 10**9,
                    "changed target")
        print(f"{mode} · {result['window']['durationNs']/1e9:.3f}s · peak {result['peakActive']} · "
              f"mean {result['averageActive']:.3f} · minimum {result['minimumActive']} · "
              f"below target {result['belowTargetNs']/1e9:.6f}s", flush=True)

    def compare():
        print("Independently replaying every combination outside the service", flush=True)
        # Recheck at most six partitions at once. The proof checks outcomes,
        # independent of the concurrency or timing in the first execution.
        width = min(jobs, 6)
        timeout = limit * ((jobs + width - 1) // width) + 120
        replay = ["corpus", "replay", "--workers", str(width)]
        if not interrupted:
            replay.extend(["--plan-id", plan])
        run(*replay, str(path), str(trace), failure="requires --matrix-id")
        log = path.parent / "replay-progress.log"
        print(f"Comparison progress every 30 seconds in {log}", flush=True)
        proof = run(*replay, "--progress", "--matrix-id", digest, str(path), str(trace),
                    seconds=timeout, progress=log)
        updates = [json.loads(line) for line in log.read_text().splitlines()]
        require(len(updates) >= 2 and updates[0]["phase"] == "started"
                and updates[-1]["phase"] == "compared" and updates[-1]["comparedCases"] == cases
                and updates[-1]["comparedJobs"] == jobs and updates[-1]["unfinished"] == {},
                "missing replay progress")
        for previous, item in zip(updates, updates[1:]):
            require(item["jobs"] == jobs and item["cases"] == cases and len(item["unfinished"]) <= width
                    and 0 <= previous["comparedJobs"] <= item["comparedJobs"] <= jobs
                    and 0 <= previous["comparedCases"] <= item["comparedCases"] <= cases,
                    "inconsistent replay progress")
        require(proof["result"] == result and proof["source"] == "replayed_grades_unverified_timing",
                "different offline grade")
        save("replayed.json", proof)
        if fleet is not None:
            fleet.review(path.parent, sustained)
        outcome = "Plan invalidated by pause." if interrupted else f"Predeclared overlap met: {result['meetsOverlap']}"
        print(f"{cases:,} checks passed twice. {outcome}", flush=True)

    return compare

# Recount the two archived traces without using the service. This fixed
# experiment has one uninterrupted interval per worker and no retries.
# The general ledger also supports fragmented spans and reassignments.
PLAN = "703e83d4079499f70cb52890176da9a1f86938aa41dc87038e4391e814b4fba6"
SOURCE = "c4a42901b17567fcd5c6b85be393f929d86cb378ade728412619605262bdf6be"
RESULTS = Path("docs/results")


def ensure(ok, message):
    if not ok:
        raise ValueError(message)


def independently_count(header, rows, *, jobs_expected=4, batch=3796416, recovered=frozenset(),
                        supervisors=1, strict_gap_ns=None, shortfalls=None, minimum_at=None):
    if strict_gap_ns is not None:
        ensure(0 < strict_gap_ns < header["maxGapNs"], "sensitivity analysis must be stricter than the plan")
    duration = header["durationNs"]
    target = header["target"]
    steps = {0: 0, duration: 0}
    seen = set()
    jobs = set()
    for row in rows:
        if "job" not in row:
            ensure(row["attempts"] == [], "supervisor credited")
            continue
        job = row["job"]
        n = job["number"]
        size = batch
        if size is None:
            cases = header["corpus"]["cases"]
            size = n * cases // jobs_expected - (n - 1) * cases // jobs_expected
        ensure(job["count"] == job["passed"] == size, "incomplete partition")
        jobs.add(job["number"])
        attempt, = row["attempts"]
        epoch = 3 if job["attempt"] in recovered else 1
        ensure(attempt["role"] == "worker" and attempt["worker"] == row["id"]
               and attempt["generation"] == job["generation"] == epoch, "wrong assignment")
        ensure(attempt["worker"] not in seen, "duplicate worker")
        seen.add(attempt["worker"])
        last = None
        ensure(attempt["spans"], "missing observations")
        for span in attempt["spans"]:
            margin = span["uncertaintyNs"]
            ensure(span["evidence"] == "test_progress" and 0 <= span["maxGapNs"] <= header["maxGapNs"]
                   and margin >= 0 and (last is None or last <= span["startNs"]), "unusable observation")
            last = span["endNs"]
            # The export gives the maximum gap over a whole span. It cannot
            # locate the individual slow transitions. Discarding that entire
            # span gives a conservative lower bound at a shorter threshold.
            if strict_gap_ns is not None and span["maxGapNs"] > strict_gap_ns:
                continue
            start = max(0, max(span["startNs"], attempt["grantedNs"]) + margin)
            end = min(duration, min(last, attempt["untilNs"]) - margin)
            if start < end:
                steps[start] = steps.get(start, 0) + 1
                steps[end] = steps.get(end, 0) - 1
    ensure(jobs == set(range(1, jobs_expected + 1)) and len(seen) == jobs_expected
           and len(rows) == jobs_expected + supervisors and len({r["id"] for r in rows}) == len(rows), "incomplete manifest")
    previous = current = peak = below = area = 0
    low = len(seen)
    for at, delta in sorted(steps.items()):
        if at > previous:
            area += current * (at - previous)
            if minimum_at is not None and (not minimum_at or current < low):
                minimum_at[:] = [previous]
            low = min(low, current)
            peak = max(peak, current)
            if current < target:
                below += at - previous
                if shortfalls is not None:
                    # Report each uninterrupted period below target once.
                    if shortfalls and shortfalls[-1][1] == previous:
                        start, _, prior_low = shortfalls.pop()
                        shortfalls.append((start, at, min(prior_low, current)))
                    else:
                        shortfalls.append((previous, at, current))
        previous = at
        current += delta
    ensure(previous == duration and current == 0, "unclosed intervals")
    return dict(minimumActive=low, peakActive=peak, belowTargetNs=below,
                averageActive=area / duration, meetsOverlap=not below)


def audit_trace(mode, activity):
    import copy

    planned = mode == "planned"
    trace = RESULTS / ("matrix-window.ndjson" if planned else "matrix-elapsed.ndjson")
    source = RESULTS / "queue-matrix.ndjson"
    ensure(json.loads(source.read_text()) == definition(78, 3600), "different queue fixture")
    header, *rows = [json.loads(line) for line in trace.read_text().splitlines()]
    stats = activity["summary"]
    ensure(stats["window"] == header and header["corpus"]["digest"] == SOURCE,
           "trace and activity refer to different work")
    ensure(stats["coverage"] == dict(complete=True, assigned=4, finished=header["final"])
           and header["final"] == dict(jobs=4, passing=4, cases=15185664, passed=15185664)
           and header["assignments"] == 5 and header["maxGapNs"] == 10**9
           and activity["settledAttempts"] == 6 and activity["recordedAttempts"] == 4
           and activity["testAttempts"] == 4 and stats["meanWorkersOnModels"] == 0
           and stats["meanWorkersOnTools"] == stats["averageActive"], "unexpected coverage")
    args = ["ensemble", "capacity", "recount", "--corpus", str(source)]
    if planned:
        ensure(activity["phase"] == "complete" and header["plan"]["id"] == PLAN
               and header["target"] == 3 and header["durationNs"] == 1800 * 10**9
               and header["plan"]["afterSeconds"] == 15, "wrong declared window")
        args += ["--plan-id", PLAN]
        # An interval shifted a nanosecond past the window start loses
        # that instant. Two such workers must fail the target of three.
        shifted = copy.deepcopy(rows)
        for row in [r for r in shifted if "job" in r][:2]:
            span = row["attempts"][0]["spans"][0]
            span["startNs"] = 1 - span["uncertaintyNs"]
        ensure(independently_count(header, shifted)["belowTargetNs"] == 1, "lost a one-ns shortfall")
        slower = copy.deepcopy(rows)
        first = next(r for r in slower if "job" in r)["attempts"][0]["spans"][0]
        first["maxGapNs"] = 250_000_000
        ensure(independently_count(header, slower, strict_gap_ns=250_000_000)["minimumActive"] == 4
               and independently_count(header, slower, strict_gap_ns=249_999_999)["minimumActive"] == 3,
               "stricter threshold lost its boundary")
    else:
        ensure("plan" not in header and header["target"] == 25000 and not stats["meetsOverlap"],
               "wrong full-run reference target")
    raw = sp.check_output(args + [str(trace)], timeout=30)
    ensure(json.loads(raw)["result"] == stats, "Go recount changed")
    result = independently_count(header, rows)
    ensure(all(stats[key] == value for key, value in result.items()), "independent recount differs")
    gap = max(row["attempts"][0]["spans"][0]["maxGapNs"] for row in rows if "job" in row)
    print(mode, "·", header["durationNs"] / 1e9, "s · minimum", result["minimumActive"],
          "· mean", round(result["averageActive"], 6), "· peak", result["peakActive"],
          "· longest progress gap", gap / 1e6, "ms")
    return header, rows


def audit_archive():
    record = json.loads((RESULTS / "matrix-window.json").read_text())
    planned, shifted = audit_trace("planned", record["planned"])
    elapsed, original = audit_trace("elapsed", record["elapsed"])
    # Both files should describe exactly the same run in different
    # coordinates. Normalise all worker and lease endpoints first.
    lag = planned["plan"]["afterSeconds"] * 10**9
    for row in shifted:
        ensure(row.pop("planId") == PLAN, "changed assignment plan")
        for attempt in row["attempts"]:
            for key in ("grantedNs", "untilNs"):
                attempt[key] += lag
            for span in attempt["spans"]:
                for key in ("startNs", "endNs"):
                    span[key] += lag
    ensure(shifted == original and planned["durationNs"] + lag <= elapsed["durationNs"],
           "planned trace differs from full run")
    ensure(record["replay"]["source"] == "replayed_grades_unverified_timing"
           and record["replay"]["result"] == record["planned"]["summary"], "replay outcome differs")
    print("Both traces agree with the archived summaries. Timing is operator supplied.")


def check_long_timeout():
    import sys
    command = [sys.executable, "-c", "import time; print(1, flush=True); time.sleep(.06); print(2)"]
    for window in (86400, .01):
        result = run_timed(command, timeout=16200120, window=window, stdout=sp.PIPE, stderr=sp.PIPE)
        ensure(result.returncode == 0 and result.stdout == b"1\n2\n" and not result.stderr,
               "lost output during long poll")
    try:
        run_timed([sys.executable, "-c", "import time; time.sleep(30)"],
                  timeout=.04, window=.01, stdout=sp.PIPE)
    except sp.TimeoutExpired as e:
        ensure(e.timeout == .04, "changed total deadline")
    else:
        raise RuntimeError("deadline did not terminate child")


if __name__ == "__main__":
    check_long_timeout()
    audit_archive()
