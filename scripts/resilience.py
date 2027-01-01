"""Measure useful overlap while a dedicated evaluation process is replaced."""

import re
import statistics
import sys
import time

sys.dont_write_bytecode = True
from fleet import Fleet, require


class Recovery(Fleet):
    interrupts_plan = False
    failures = 1
    supervisors = 1

    @classmethod
    def review(cls, directory, sustained):
        audit(directory, read_receipt(directory, cls), sustained=sustained,
              published=False, profile=cls)

    slots = 4
    limit = Fleet.workers * slots
    quick_days, days, quick_limit, quick_loss = 36, 105, 300, 12

    @classmethod
    def queue(cls, sustained):
        from matrix import definition
        data = definition(cls.days if sustained else cls.quick_days, 3600 if sustained else cls.quick_limit)
        data["jobs"] = cls.limit
        data["matrix"]["retries"] = cls.slots * cls.failures
        return data

    @classmethod
    def window(cls, sustained):
        return cls.limit - cls.slots, 15 if sustained else 5, 1800 if sustained else 15

    def recover(self, run, first, save, sustained, started):
        mid = first["id"]
        require(re.fullmatch(r"mission_[a-z0-9]+", mid) and first["mode"] == "evaluation"
                and first["owner"] == "alex" and not first["publish"], "unrecognized mission")
        _, offset, duration = self.window(sustained)
        require(first["slots"] == 16 and first["corpus"]["jobs"] == self.limit
                and first["corpus"]["retries"] == self.slots * self.failures, "unexpected authority")
        peers = []
        if sustained:
            time.sleep(max(0, started + 40 - time.monotonic()))
            peers.append(self.probe(run, first))
        crash = 100 if sustained else self.quick_loss
        time.sleep(max(0, started + crash - time.monotonic()))
        while time.monotonic() - started < offset + duration:
            before = run("status", mid)
            if before["mission"]["state"] != "running":
                save("stopped.json", before)
                save("ledger.json", run("executors", mid))
                raise RuntimeError("evaluation stopped before process loss. See stopped.json")
            partial = before["mission"].get("partial", {})
            if partial.get("jobs") == self.limit:
                break
            time.sleep(.2)
        else:
            save("stopped.json", run("status", mid))
            save("ledger.json", run("executors", mid))
            raise RuntimeError("no concurrent samples before the scheduled interruption")
        require(before["counts"]["leased"] == self.limit and not before["mission"].get("tally", {}).get("jobs"),
                "already settled")
        usage = run("executors", mid)["items"]
        require({r["poolTag"] for r in usage} == set(self.tags) - {self.other}
                and len(usage) == self.workers and all(r["outstanding"] == self.slots for r in usage),
                "incomplete process distribution")
        # Choose the first pools launched for this tenant. Never signal an
        # external PID. The only possible targets are our own children.
        tags = [t for t in self.processes if t != self.other][:self.failures]
        interrupted = self.slots * self.failures
        self.interrupt(*tags)
        after = time.monotonic() - started
        stopped = save("interrupted.json", run("executors", mid))["items"]
        lost = [r for r in stopped if r["poolTag"] in tags]
        require(len(lost) == self.failures and all(r["outstanding"] == self.slots for r in stopped)
                and not any(r["graded"] for r in stopped) and self.signal_span < 10**9
                and offset < after < offset + duration, "crash outside the intended window")
        print(f"At +{after:.3f}s · {partial['cases']:,} provisional checks · zero grades", flush=True)
        for row in lost:
            self.retire(row)
        self.peer_seconds = self.probe(run, first)
        peers.append(self.peer_seconds)
        self.replacements = [self.launch(0) for _ in lost]
        while time.monotonic() - started < after + 80:
            rows = run("executors", mid)["items"]
            new = [r for r in rows if r["poolTag"] in self.replacements]
            if len(new) == self.failures and all(r["outstanding"] == self.slots for r in new):
                break
            time.sleep(.5)
        else:
            raise RuntimeError(f"expected {interrupted} reassignments to the new pools")
        resumed = time.monotonic() - started
        require(sum(r["outstanding"] for r in rows) == self.limit
                and sum(r["expired"] for r in rows) == interrupted
                and not any(r["graded"] for r in rows), "unexpected recovery counts")
        print(f"Replacements leased {interrupted} jobs after {resumed - after:.3f}s. "
              f"Second customer delivered in {self.peer_seconds:.3f}s including CLI polling.", flush=True)
        followups = []
        if sustained:
            # One request per minute from the other customer. Include
            # polling and subprocess startup in end-to-end wall times.
            for deadline in range(160, duration, 60):
                time.sleep(max(0, started + deadline - time.monotonic()))
                peers.append(self.probe(run, first, followups=followups))
                if len(peers) % 5 == 0:
                    current = run("status", mid)["mission"]
                    print(f"+{time.monotonic() - started:.1f}s · {len(peers)} peer missions · "
                          f"primary {current['state']} · {current.get('partial', {}).get('cases', 0):,} provisional cases", flush=True)
        save("recovery.json", dict(interruptedAfter=after, assignedAfter=resumed, provisional=partial,
                                   peers=peers, followups=followups, peerMedian=statistics.median(peers)))
        return self.peer_seconds


class Expansion(Recovery):
    # Fixed workload and worker count. A worker is only credited between
    # fresh progress observations on a distinct, successfully graded job.
    slots = 12
    limit = Fleet.workers * slots
    quick_days, days, quick_limit, quick_loss = 36, 84, 420, 30

    @classmethod
    def window(cls, sustained):
        return cls.limit - cls.slots, 20, 1800 if sustained else 45


class Paired(Recovery):
    # The first genuinely nested matrix in this suite. One lead and two
    # subleads each have a planning and a reconciliation turn. None count.
    workers, slots, failures, supervisors = 6, 10, 2, 3
    worker_threads = 2
    child_threads = 2
    limit = workers * slots
    quick_days, days, quick_limit, quick_loss = 30, 80, 480, 40

    @classmethod
    def window(cls, sustained):
        return 32, 25, 1800 if sustained else 60


    def check(self, run, mid, save, jobs):
        super().check(run, mid, save, jobs)
        page = run("tasks", mid)
        require(not page.get("next") and len(page["items"]) == self.supervisors + jobs, "partial task tree")
        keys = "id parent mission revision depth role turn state epoch divided tally partition pack".split()
        save("tasks.json", [{k: row[k] for k in keys if k in row} for row in page["items"]])


class Extended(Paired):
    # A separate, fixed workload for a faster host. Keep the 80-day
    # manifest and all earlier windows available for exact comparison.
    days = 100


def audit_tree(tasks, window, rows):
    """Match the two delegated ranges, all inputs and each complete tally to the exported execution records."""
    top, = [t for t in tasks if not t.get("parent")]
    teams = {t["id"]: t for t in tasks if t.get("parent") == top["id"]}
    files = {r["id"]: r for r in rows}
    jobs = window["corpus"]["jobs"]
    cases = window["corpus"]["cases"]
    require(jobs == 60 and len(teams) == 2 and len(tasks) == len(files) == 63
            and set(files) == {t["id"] for t in tasks}
            and top["role"] == "lead" and top["partition"] == dict(first=1, last=60) and top["depth"] == 1
            and sorted((t["partition"]["first"], t["partition"]["last"]) for t in teams.values())
            == [(1, 30), (31, 60)], "wrong delegation")
    for t in tasks:
        first, last = t["partition"]["first"], t["partition"]["last"]
        row = files[t["id"]]
        size = last - first + 1
        total = last * cases // jobs - (first - 1) * cases // jobs
        require(t["mission"] == window["mission"] and t["revision"] == 1 and t["state"] == "accepted"
                and t["tally"] == dict(cases=total, passed=total, jobs=size, passing=size), "unverified tally")
        if t is top or t["id"] in teams:
            require(t["divided"] and t["turn"] == t["epoch"] == 2 and not t.get("pack")
                    and not row.get("job") and not row["attempts"]
                    and (t is top or t["role"] == "coordinator" and t["depth"] == 2), "invalid supervisor")
        else:
            parent = teams[t["parent"]]["partition"]
            job = row["job"]
            require(parent["first"] <= first == last <= parent["last"] and t["depth"] == 3
                    and t["role"] == "analyst" and t["turn"] == 1 and t["epoch"] == job["generation"]
                    and not t.get("divided") and first == job["number"]
                    and t["pack"] == dict(number=first, count=total, digest=job["digest"]), "wrong job receipt")


# Check the archived process ledger, both sets of intervals and original
# manifest. Runtime replay is an operator receipt. The separate V8 oracle
# tests the product against a different implementation of the policy.
ARCHIVES = {
    "paired-repeat": (Extended, True,
                      "0d3c458eca48070d188720b2aa90dce5f73ad8fbcc811e09eb24243b9f090966",
                      "6e8359277ddad765179bac550662b1d0d93331d88fe7f996f5e771129a6d2865"),
    "paired-extended": (Extended, True,
                        "5e30e72eab155890ce0692e1f4f54e142bd85a8f5d55dc079b1c39face55b4d9",
                        "6e8359277ddad765179bac550662b1d0d93331d88fe7f996f5e771129a6d2865"),
    "paired-short": (Paired, False,
                     "373d821113d3838589a35669de9d62eb5819590f499dd24c7f078a697836ab63",
                     "df11c464f80b9476d7bf8e85cc1fbdb7a0896ffc2064f9734f9184bfa81a55c7"),
    "paired-priority": (Paired, False,
                        "85c142ef4e2d7f7c64c4e82ed645dfef3a31cf50ee7c1fb7dfab893fd901fa86",
                        "df11c464f80b9476d7bf8e85cc1fbdb7a0896ffc2064f9734f9184bfa81a55c7"),
    "paired-fair": (Paired, False,
                    "f80fa94b70d5ca2f585c8ac84539b0db83766749c5c2723c324234b86f075d24",
                    "df11c464f80b9476d7bf8e85cc1fbdb7a0896ffc2064f9734f9184bfa81a55c7"),
    "paired-fair-window": (Paired, True,
                           "e23faf95698751f6597b21ca6b3161c6d305263c85d916d60c735110425a1ff9",
                           "6caf735f0485868f60a48cf77ef510ec63cb3370cb5f2a8dc98868ccbf7633c1"),
    "paired-window": (Paired, True,
                      "9ca12c3c896fa6cd571c89363646502ed466d7b1cf3f7c7965c387cd6bdb8e25",
                      "6caf735f0485868f60a48cf77ef510ec63cb3370cb5f2a8dc98868ccbf7633c1"),
    "paired-dip": (Paired, False,
                   "9b488ced5f038e5bf15b8811952918d1090712f7c8b169e3080a29b16dbf4bf2",
                   "df11c464f80b9476d7bf8e85cc1fbdb7a0896ffc2064f9734f9184bfa81a55c7"),
    "resilience": (Recovery, True,
                   "aafe94d079a71822bcd8f6e9eb7029f72e855e3a526ea7b9b281fc2b19a0fad6",
                   "f935b3880011ff18b903a3fab03bddd4646f5f21b23c6602e25593ed4189c9ae"),
    "expansion": (Expansion, True,
                  "30176b1abbf5bb5ce1fc9c57609665616456aca6ecc122aaab0dff3e63876cbe",
                  "a823c2d1bdd84c3e20614eafda06c2b2954c2a7b70bf09806cbb048f714e490d"),
    "expansion-short": (Expansion, False,
                        "eabea0c69f8b595f30b13a4c7c34f598641bf686c3eb479f16766b9769c00f24",
                        "840b09eba630b2d53e03289e37c2746590cb49562a6e6c54ea99866d2034778f"),
}


def verify_followups(events, sustained):
    followups = events["followups"]
    require(isinstance(followups, list) and len(followups) == (28 if sustained else 0)
            and all(isinstance(pair, list) and len(pair) == 2 for pair in followups),
            "missing peer state observations")
    states = [state for pair in followups for state in pair]
    require(all(state in ("running", "delivered") for state in states)
            and states == ["running"] * states.count("running") + ["delivered"] * states.count("delivered"), "primary restarted during peer probes")
    print("Peer probes after recovery · primary running throughout",
          followups.count(["running","running"]), "· delivered during",
          followups.count(["running","delivered"]), "· delivered before",
          followups.count(["delivered","delivered"]))


def verify_epochs(record, sustained, profile):
    from fleet import check_processes

    rows, dead = check_processes(record, profile.limit, profile.slots, profile.failures)
    require(all(r["graded"] == r["recorded"] == 0 and r["expired"] == profile.slots for r in dead.values())
            and all(r["graded"] == r["recorded"] == profile.slots for r in rows if r["poolTag"] not in dead)
            and all(r["outstanding"] == profile.slots and r["graded"] == 0
                    for r in record["interrupted"]["items"]), "wrong grades across process change")
    require(sum(r["settled"] for r in rows) == profile.limit + profile.slots * profile.failures + 2 * profile.supervisors,
            "unexpected number of attempts")
    events = record["recovery"]
    partial = events["provisional"]
    peers = events["peers"]
    require(partial["jobs"] == profile.limit and 0 < partial["cases"] < profile.queue(sustained)["cases"]
            and len(peers) == (30 if sustained else 1) and min(peers) > 0
            and statistics.median(peers) == events["peerMedian"]
            and record["handoff"]["otherSeconds"] == peers[int(sustained)]
            and (100 if sustained else profile.quick_loss) <= events["interruptedAfter"] < events["assignedAfter"],
            "inconsistent crash or peer records")
    if issubclass(profile, Extended) or record["planned"]["phase"] == "early_finish":
        require("followups" in events, "peer states required for this run")
    if "followups" in events:
        verify_followups(events, sustained)
    print("Other customer ·", len(peers), "deliveries · median", events["peerMedian"], "s · p95",
          sorted(peers)[(len(peers) * 95 - 1) // 100], "s · max", max(peers), "s including polling")
    return {p["after"] for p in record["handoff"]["pairs"]}


def read_receipt(directory, profile=Recovery):
    import json
    record = {key: json.loads((directory / (key + ".json")).read_text())
              for key in ("elapsed", "planned", "replayed", "processes", "interrupted", "handoff", "recovery")}
    if profile.limit > 16:
        record["scale"] = json.loads((directory / "scale.json").read_text())
    if profile.supervisors > 1:
        record["ramp"] = json.loads((directory / "ramp.json").read_text())
        record["tasks"] = json.loads((directory / "tasks.json").read_text())
    record.update(slots=profile.limit, replay=record["replayed"]["source"])
    return record


def audit_approval(approval, window):
    """Rebuild the pending decision in Go field order for this one synthetic policy."""
    from datetime import datetime, timedelta
    import hashlib
    import json

    def ordered(value, fields):
        names = fields.split()
        require(set(value) == set(names), "unexpected decision terms")
        return {key: value[key] for key in names}

    jobs = window["corpus"]["jobs"]
    plan = window["plan"]
    notice = approval["decision"]
    capacity = notice["forecast"]
    at = datetime.fromisoformat(capacity["at"].replace("Z", "+00:00"))
    start = datetime.fromisoformat(plan["created"].replace("Z", "+00:00"))
    expires = datetime.fromisoformat(notice["expires"].replace("Z", "+00:00"))
    require(notice["requester"] in ("ensemble-system", "isa-system") and notice["responder"] == window["principal"] == "alex"
            and notice["kind"] == "scale" and notice["state"] == "approved"
            and notice["proposed"] == notice["reviewThrough"] == jobs
            and capacity["slots"] == jobs and capacity["leased"] == 16
            and capacity["free"] == capacity["ready"] == capacity["fits"] == jobs - 16
            and capacity["reserve"] == capacity["maxTurn"] == 0 and capacity["state"] == "running"
            and notice["mission"] == capacity["mission"] == window["mission"]
            and all(notice[k] == capacity[k] == plan[k] for k in ("revision", "generation"))
            and start <= at < start + timedelta(seconds=plan["afterSeconds"])
            and at + timedelta(minutes=15) == expires
            and 0 < approval["after"] < plan["afterSeconds"], "missing owner decision before measurement")
    original = dict(notice, state="pending", digest="")
    del original["responder"]
    original["forecast"] = ordered(capacity, "mission revision generation at state slots free leased ready "
                                   "considered fits budget remaining workspaceRemaining available reserve "
                                   "maxTurn budgetLimited rateLimited unpriced")
    pending = ordered(original, "reviewThrough forecast id mission revision generation requester kind "
                      "state proposed rationale digest expires")
    terms = [pending, 5000000, 16, "alex", approval["source"], False, 100000000, 35000, True]
    encoded = json.dumps(terms, separators=(",", ":"), ensure_ascii=False).encode()
    require(hashlib.sha256(encoded).hexdigest() == notice["digest"], "changed owner approval digest")


def check_prior_starts(directory, window):
    """The pilot commits to reporting each earlier failure on this workload."""
    import json
    from datetime import datetime
    starts = json.loads((directory / "starts.json").read_text())
    plan = window["plan"]
    require(len(starts) == 4 and len({plan["id"]} | {s["plan"] for s in starts}) == 5,
            "missing or repeated starts")
    times = [datetime.fromisoformat(s["created"].replace("Z","+00:00")) for s in starts + [plan]]
    require(all(a < b for a,b in zip(times,times[1:])), "changed start order")
    for item, completed in zip(starts, (None, 19, 1, 0), strict=True):
        require(item["work"] == plan["work"] and item["corpus"] == window["corpus"]["digest"]
                and 0 < item["approvalAfter"] < plan["afterSeconds"] and item["workerNice"] == 10,
                "changed earlier workload")
        if completed is None:
            require(item["outcome"] == "incomplete_ramp" and "final" not in item and "ramp" not in item,
                    "invented an early observation")
            continue
        final = item["final"]
        require(final["state"] == "blocked" and final["spent"] == final["held"] == 0
                and final["matrixRetries"] == 20 and item["ramp"][-1]["leased"] == 60
                and final.get("tally",{}).get("jobs",0) == completed
                and final["counts"] == dict(accepted=completed, ready=60-completed, leased=0, total=63),
                "incorrect prior failure")
    print("All four earlier failed starts retained, including the first with no final snapshot.")
    interrupted, mixed = json.loads((directory / "experiments.json").read_text())
    for item in (interrupted, mixed):
        require(item["work"] == plan["work"] and item["corpus"] == window["corpus"]["digest"]
                and item["ramp"][-1]["leased"] == 60 and item["controlNice"] == 0
                and item["workerNice"] == 10 and 0 < item["approvalAfter"] < plan["afterSeconds"],
                "different experiment or decision")
    require(interrupted["outcome"] == "lease_timeout" and interrupted["parallelism"] == 3
            and interrupted["final"]["state"] == "blocked" and interrupted["final"]["matrixRetries"] == 20
            and interrupted["final"]["counts"]["accepted"] == 0
            and "3072 of 14400" in interrupted["final"]["result"], "missing scheduling failure")
    old = {r["poolTag"] for r in mixed["old"]}
    require(mixed["outcome"] == "mixed_recovery" and mixed["parallelism"] == 12
            and len(old) == len(mixed["old"]) == 6 and mixed["retries"] == 20
            and all(r["graded"] == 0 and r["outstanding"] == 10 for r in mixed["old"]),
            "pre-interruption record changed")
    for key, grades in (("observed",40),("later",43)):
        rows = mixed[key]
        tags = {r["poolTag"] for r in rows}
        require(len(tags) == len(rows) == 8 and old.issubset(tags)
                and sorted(r["issued"] for r in rows if r["poolTag"] not in old) == [7,10]
                and sorted(r["expired"] for r in rows) == [0]*6+[10]*2
                and sum(r["issued"] for r in rows) == 83 and sum(r["graded"] for r in rows) == grades
                and all(r["charged"] == r["unknown"] == 0 and
                        r["issued"] == r["settled"] + r["outstanding"] for r in rows),
                "incorrect split recovery")
    print("Rechecked the blocked attempt and 17 + 3 replacement split. Neither meets the protocol.")


def audit_phase(record, offset, duration):
    # A faster run can finish the whole workload before the agreed end.
    # Require the entire empty suffix in the miss. Never trim the plan.
    activity = record["planned"]
    elapsed = record["elapsed"]["summary"]["window"]["durationNs"]
    missing = (duration + offset) * 10**9 - elapsed
    if missing <= 0:
        require(activity["phase"] == "complete", "window did not complete")
        return
    stats = activity["summary"]
    require(elapsed > 0 and activity["phase"] == "early_finish"
            and not stats["meetsOverlap"] and stats["minimumActive"] == 0
            and stats["belowTargetNs"] >= min(missing, duration * 10**9),
            "unaccounted early finish")
    print("Workload finished before the end. The entire planned window is a miss.")


def audit(directory, record, *, sustained=True, published=False, profile=Recovery):
    import copy
    import json
    import subprocess as sp
    from matrix import independently_count

    manifest = directory / "matrix.ndjson"
    expected = profile.queue(sustained)
    require(json.loads(manifest.read_text()) == expected, "unexpected policy or source")
    jobs = expected["jobs"]
    cases = expected["cases"]
    batch, remainder = divmod(cases, jobs)
    require(jobs == profile.limit and (not remainder or issubclass(profile, Paired)), "unexpected partition size")
    recovered = verify_epochs(record, sustained, profile)
    lost = {p["before"] for p in record["handoff"]["pairs"]}
    require(len(recovered) == len(lost) == profile.slots * profile.failures, "incomplete recovery")
    plan = record["planned"]["summary"]["window"]["plan"]
    target, offset, duration = profile.window(sustained)
    if issubclass(profile, Paired):
        ramp = record["ramp"]
        require(ramp and 0 < record["scale"]["after"] <= ramp[0]["after"]
                and ramp[-1]["after"] < offset and ramp[-1]["leased"] == jobs
                and all(16 <= r["leased"] <= jobs for r in ramp)
                and all(a["after"] < b["after"] for a, b in zip(ramp,ramp[1:])), "unexpected ramp")
    if jobs > 16:
        audit_approval(record["scale"], record["planned"]["summary"]["window"])
    require(plan["afterSeconds"] == offset and plan["durationSeconds"] == duration
            and plan["target"] == target, "window changed")
    audit_phase(record, offset, duration)
    if published:
        preset, long_run, identity, source = ARCHIVES[directory.name]
        require(preset == profile and long_run == sustained and plan["id"] == identity
                and record["planned"]["summary"]["window"]["corpus"]["digest"] == source,
                "different experiment")
        summary = record["planned"]["summary"]
        misses = {"paired-dip": (31,60,152658816), "paired-priority": (23,44,15847700867),
                  "paired-window": (5,60,146782457081),
                  "paired-fair-window": (27,60,1836955900),
                  "paired-extended": (12,60,32514499936)}
        if directory.name == "paired-dip":
            check_prior_starts(directory, record["planned"]["summary"]["window"])
        if directory.name in misses:
            require(not summary["meetsOverlap"] and misses[directory.name] ==
                    (summary["minimumActive"],summary["peakActive"],summary["belowTargetNs"]),
                    "the earlier miss was changed")
        else:
            require(summary["meetsOverlap"] and summary["minimumActive"] >= target
                    and summary["peakActive"] == jobs and summary["belowTargetNs"] == 0,
                    "the archived result no longer supports the reported window")
    final = dict(passing=jobs, jobs=jobs, passed=cases, cases=cases)
    normalised = []
    for mode in ("planned", "elapsed"):
        path = directory / (mode + ".ndjson")
        activity = record[mode]
        stats = activity["summary"]
        header, *rows = [json.loads(s) for s in path.read_text().splitlines()]
        require(header == stats["window"] and header["assignments"] == jobs + profile.supervisors and header["final"] == final
                and header["maxGapNs"] == 10**9 and header["corpus"]["retries"] == profile.slots * profile.failures
                and activity["recordedAttempts"] == activity["testAttempts"] == jobs
                and activity["settledAttempts"] == jobs + profile.slots * profile.failures + 2 * profile.supervisors
                and stats["coverage"] == dict(complete=True, assigned=jobs, finished=final)
                and stats["meanWorkersOnModels"] == 0 and stats["averageActive"] == stats["meanWorkersOnTools"],
                "missing jobs or unexpected credit")
        accepted = {r["job"]["attempt"] for r in rows if "job" in r}
        require(recovered < accepted and not lost & accepted and len(accepted) == jobs,
                "lost attempts were graded or replacement missing")
        if profile.supervisors > 1:
            audit_tree(record["tasks"], header, rows)
        if profile.failures > 1:
            receipts = {r["job"]["attempt"]: r for r in rows if "job" in r}
            for p in record["handoff"]["pairs"]:
                row = receipts[p["after"]]
                require(row["id"] == p["task"] and row["job"]["number"] == p["job"]
                        and row["job"]["digest"] == p["digest"], "substituted replacement job")
        args = ["ensemble", "capacity", "recount", "--corpus", str(manifest)]
        if mode == "planned":
            args.extend(["--plan-id", plan["id"]])
            require(header["target"] == target and header["durationNs"] == duration * 10**9,
                    "invalid planned window")
        else:
            require("plan" not in header and header["target"] == 25000 and not stats["meetsOverlap"]
                    and header["durationNs"] > 0, "invalid reference window")
        result = json.loads(sp.check_output(args + [str(path)], timeout=45))["result"]
        require(result == stats, "Go recount changed")
        params = dict(jobs_expected=jobs, batch=None if remainder else batch, recovered=recovered, supervisors=profile.supervisors)
        dips = []
        independent = independently_count(header, rows, shortfalls=dips, **params)
        require(sum(b-a for a,b,_ in dips)==stats["belowTargetNs"], "missing time below plan")
        if mode == "planned" and dips:
            longest = max(dips, key=lambda x:x[1]-x[0])
            require(dips[0][0] == stats["firstDipNs"], "first shortfall changed")
            print("Periods below target ·",len(dips),
                  "· first start", round(offset+dips[0][0]/1e9,6),
                  "s · last end", round(offset+dips[-1][1]/1e9,6),
                  "s · longest duration", round((longest[1]-longest[0])/1e9,6), "s")
            if published and directory.name == "paired-extended":
                require((len(dips),dips[-1][1],longest)==
                        (28,436033763136,(214171015921,220022816224,19)), "incorrect recovery timing")
        require(all(stats[k] == v for k, v in independent.items()), "independent activity recount differs")
        spans = [s for row in rows for a in row["attempts"] for s in a["spans"]]
        print(mode, "·", header["durationNs"] / 1e9, "s · minimum", stats["minimumActive"],
              "· peak", stats["peakActive"], "· mean", round(stats["averageActive"], 6),
              "· longest progress gap", max(s["maxGapNs"] for s in spans) / 1e6, "ms")
        if mode == "planned":
            shifted = copy.deepcopy(rows)
            # Shift enough initial intervals to miss the target for one
            # nanosecond. Recoveries may leave a margin above the target.
            if stats["meetsOverlap"]:
                initial = [s for row in shifted for a in row["attempts"] for s in a["spans"]
                           if max(a["grantedNs"], s["startNs"]) + s["uncertaintyNs"] <= 0
                           < min(a["untilNs"], s["endNs"]) - s["uncertaintyNs"]]
                require(len(initial) >= target, "missing opening intervals")
                for span in initial[target-1:]:
                    span["startNs"] = 1 - span["uncertaintyNs"]
                require(independently_count(header, shifted, **params)["belowTargetNs"] == 1,
                        "missed a one-nanosecond shortfall")
            for row in rows:
                require(row.pop("planId") == plan["id"], "wrong plan on worker")
                for attempt in row["attempts"]:
                    for field in ("grantedNs", "untilNs"):
                        attempt[field] += offset * 10**9
                    for span in attempt["spans"]:
                        for field in ("startNs", "endNs"):
                            span[field] += offset * 10**9
        normalised.append(rows)
    require(normalised[0] == normalised[1] and record["replayed"]["result"] == record["planned"]["summary"]
            and record["replay"] == record["replayed"]["source"], "discrepancy across ledger exports")
    print("The two traces name the same jobs. Timing and the original replay are operator supplied.")


if __name__ == "__main__":
    import json
    from pathlib import Path
    base = Path(__file__).resolve().parents[1] / "docs" / "results"
    key = sys.argv[1] if len(sys.argv) == 2 else "resilience"
    require(key in ARCHIVES and len(sys.argv) <= 2, "unknown archive")
    folder = base / key
    preset, sustained, *_ = ARCHIVES[key]
    data = json.loads((folder / "receipt.json").read_text())
    audit(folder, data, profile=preset, sustained=sustained, published=True)
    if issubclass(preset, (Expansion, Paired)):
        window = data["planned"]["summary"]["window"]
        for changed in (dict(source="src_changed"), dict(after=window["plan"]["afterSeconds"]),
                        dict(decision=dict(data["scale"]["decision"], responder="isa-system"))):
            try:
                audit_approval(dict(data["scale"], **changed), window)
            except RuntimeError:
                continue
            raise RuntimeError("missed a changed approval")
        print("Rejected a different source, late decision and self-approval.")
    if issubclass(preset, Paired):
        import copy
        header, *rows = [json.loads(s) for s in (folder / "planned.ndjson").read_text().splitlines()]
        _, offset, duration = preset.window(sustained)
        changed = copy.deepcopy(data)
        prior = changed["planned"]["phase"]
        changed["planned"]["phase"] = "early_finish" if prior == "complete" else "complete"
        try:
            audit_phase(changed, offset, duration)
        except RuntimeError:
            pass
        else:
            raise RuntimeError("missed a forged completion phase")
        changed = copy.deepcopy(data["tasks"])
        first = next(t for t in changed if t["role"] == "analyst")
        second = next(t for t in changed if t["role"] == "analyst" and t["parent"] != first["parent"])
        first["parent"], second["parent"] = second["parent"], first["parent"]
        try:
            audit_tree(changed, header, rows)
        except RuntimeError:
            pass
        else:
            raise RuntimeError("missed a job swapped between teams")
        for what in ("duplicate", "changed return", "delayed signal"):
            changed = copy.deepcopy(data)
            handoff = changed["handoff"]
            if what == "duplicate":
                handoff["pairs"][1]["after"] = handoff["pairs"][0]["after"]
            elif what == "changed return":
                handoff["pairs"][0]["newPool"] = handoff["pairs"][0]["oldPool"]
            else:
                handoff["signalSpanNs"] = 10**9
            try:
                verify_epochs(changed, sustained, preset)
            except RuntimeError:
                continue
            raise RuntimeError("missed " + what)
        print("Rejected a team swap, duplicate grade, false handoff and delayed second signal.")
