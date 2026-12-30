"""Measure useful overlap while a dedicated evaluation process is replaced."""

import re
import statistics
import sys
import time

sys.dont_write_bytecode = True
from fleet import Fleet, require


class Recovery(Fleet):
    interrupts_plan = False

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
        data["matrix"]["retries"] = cls.slots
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
                and first["corpus"]["retries"] == self.slots, "unexpected authority")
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
                raise RuntimeError("evaluation stopped before process loss. See stopped.json")
            partial = before["mission"].get("partial", {})
            if partial.get("jobs") == self.limit:
                break
            time.sleep(.2)
        else:
            raise RuntimeError("no concurrent samples before the scheduled interruption")
        require(before["counts"]["leased"] == self.limit and not before["mission"].get("tally", {}).get("jobs"),
                "already settled")
        usage = run("executors", mid)["items"]
        require({r["poolTag"] for r in usage} == set(self.tags) - {self.other}
                and len(usage) == self.workers and all(r["outstanding"] == self.slots for r in usage),
                "incomplete process distribution")
        # Choose the first pool launched for this tenant. Never signal an
        # external PID. The only possible targets are our own children.
        tag = next(t for t in self.processes if t != self.other)
        self.interrupt(tag)
        after = time.monotonic() - started
        stopped = save("interrupted.json", run("executors", mid))["items"]
        lost = next(r for r in stopped if r["poolTag"] == tag)
        require(lost["outstanding"] == self.slots and not any(r["graded"] for r in stopped)
                and offset < after < offset + duration, "crash outside the intended window")
        print(f"At +{after:.3f}s · {partial['cases']:,} provisional checks · zero grades", flush=True)
        self.retire(lost)
        self.peer_seconds = self.probe(run, first)
        peers.append(self.peer_seconds)
        self.replacement = self.launch(0)
        while time.monotonic() - started < after + 80:
            rows = run("executors", mid)["items"]
            replacement = next((r for r in rows if r["poolTag"] == self.replacement), None)
            if replacement and replacement["outstanding"] == self.slots:
                break
            time.sleep(.5)
        else:
            raise RuntimeError(f"expected {self.slots} reassignments to the new process")
        resumed = time.monotonic() - started
        require(sum(r["outstanding"] for r in rows) == self.limit
                and sum(r["expired"] for r in rows) == self.slots
                and not any(r["graded"] for r in rows), "unexpected recovery counts")
        print(f"Replacement leased {self.slots} jobs after {resumed - after:.3f}s. "
              f"Second customer delivered in {self.peer_seconds:.3f}s including CLI polling.", flush=True)
        if sustained:
            # One request per minute from the other customer. Include
            # polling and subprocess startup in end-to-end wall times.
            for deadline in range(160, duration, 60):
                time.sleep(max(0, started + deadline - time.monotonic()))
                peers.append(self.probe(run, first))
                if len(peers) % 5 == 0:
                    current = run("status", mid)["mission"]
                    print(f"+{time.monotonic() - started:.1f}s · {len(peers)} peer missions · "
                          f"{current.get('partial', {}).get('cases', 0):,} provisional cases", flush=True)
        save("recovery.json", dict(interruptedAfter=after, assignedAfter=resumed, provisional=partial,
                                   peers=peers, peerMedian=statistics.median(peers)))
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


# Check the archived process ledger, both sets of intervals and original
# manifest. Runtime replay is an operator receipt. The separate V8 oracle
# tests the product against a different implementation of the policy.
ARCHIVES = {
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


def verify_epochs(record, sustained, profile):
    from fleet import check_processes

    rows, dead = check_processes(record, profile.limit, profile.slots)
    require(dead["graded"] == dead["recorded"] == 0 and dead["expired"] == profile.slots
            and all(r["graded"] == r["recorded"] == profile.slots for r in rows if r is not dead)
            and all(r["outstanding"] == profile.slots and r["graded"] == 0
                    for r in record["interrupted"]["items"]), "wrong grades across process change")
    require(sum(r["settled"] for r in rows) == profile.limit + profile.slots + 2,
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
    print("Other customer ·", len(peers), "deliveries · median", events["peerMedian"], "s · p95",
          sorted(peers)[(len(peers) * 95 - 1) // 100], "s · max", max(peers), "s including polling")
    return {p["after"] for p in record["handoff"]["pairs"]}


def read_receipt(directory, profile=Recovery):
    import json
    record = {key: json.loads((directory / (key + ".json")).read_text())
              for key in ("elapsed", "planned", "replayed", "processes", "interrupted", "handoff", "recovery")}
    if profile.limit > 16:
        record["scale"] = json.loads((directory / "scale.json").read_text())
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
    require(notice["requester"] == "isa-system" and notice["responder"] == window["principal"] == "alex"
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
    require(not remainder and jobs == profile.limit, "unbalanced manifest")
    recovered = verify_epochs(record, sustained, profile)
    lost = {p["before"] for p in record["handoff"]["pairs"]}
    require(len(recovered) == len(lost) == profile.slots, "incomplete recovery")
    plan = record["planned"]["summary"]["window"]["plan"]
    target, offset, duration = profile.window(sustained)
    if jobs > 16:
        audit_approval(record["scale"], record["planned"]["summary"]["window"])
    require(plan["afterSeconds"] == offset and plan["durationSeconds"] == duration
            and plan["target"] == target and record["planned"]["phase"] == "complete", "window changed")
    if published:
        preset, long_run, identity, source = ARCHIVES[directory.name]
        require(preset == profile and long_run == sustained and plan["id"] == identity
                and record["planned"]["summary"]["window"]["corpus"]["digest"] == source,
                "different experiment")
        summary = record["planned"]["summary"]
        require(summary["meetsOverlap"] and summary["minimumActive"] == target
                and summary["peakActive"] == jobs and summary["belowTargetNs"] == 0,
                "the archived result no longer supports the reported window")
    final = dict(passing=jobs, jobs=jobs, passed=cases, cases=cases)
    normalised = []
    for mode in ("planned", "elapsed"):
        path = directory / (mode + ".ndjson")
        activity = record[mode]
        stats = activity["summary"]
        header, *rows = [json.loads(s) for s in path.read_text().splitlines()]
        require(header == stats["window"] and header["assignments"] == jobs + 1 and header["final"] == final
                and header["maxGapNs"] == 10**9 and header["corpus"]["retries"] == profile.slots
                and activity["recordedAttempts"] == activity["testAttempts"] == jobs
                and activity["settledAttempts"] == jobs + profile.slots + 2
                and stats["coverage"] == dict(complete=True, assigned=jobs, finished=final)
                and stats["meanWorkersOnModels"] == 0 and stats["averageActive"] == stats["meanWorkersOnTools"],
                "missing jobs or unexpected credit")
        accepted = {r["job"]["attempt"] for r in rows if "job" in r}
        require(recovered < accepted and not lost & accepted and len(accepted) == jobs,
                "lost attempts were graded or replacement missing")
        args = ["isa", "capacity", "recount", "--corpus", str(manifest)]
        if mode == "planned":
            args.extend(["--plan-id", plan["id"]])
            require(header["target"] == target and header["durationNs"] == duration * 10**9,
                    "invalid planned window")
        else:
            require("plan" not in header and header["target"] == 25000 and not stats["meetsOverlap"]
                    and header["durationNs"] >= (duration + offset) * 10**9, "invalid reference window")
        result = json.loads(sp.check_output(args + [str(path)], timeout=45))["result"]
        require(result == stats, "Go recount changed")
        params = dict(jobs_expected=jobs, batch=batch, recovered=recovered)
        independent = independently_count(header, rows, **params)
        require(all(stats[k] == v for k, v in independent.items()), "independent activity recount differs")
        spans = [s for row in rows for a in row["attempts"] for s in a["spans"]]
        print(mode, "·", header["durationNs"] / 1e9, "s · minimum", stats["minimumActive"],
              "· peak", stats["peakActive"], "· mean", round(stats["averageActive"], 6),
              "· longest progress gap", max(s["maxGapNs"] for s in spans) / 1e6, "ms")
        if mode == "planned":
            shifted = copy.deepcopy(rows)
            # Delay one of the original survivors by one nanosecond past
            # the opening. The expired attempts never earn any credit.
            if stats["meetsOverlap"]:
                original = next(row for row in shifted if row.get("job", {}).get("generation") == 1)
                span = original["attempts"][0]["spans"][0]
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
    if preset == Expansion:
        window = data["planned"]["summary"]["window"]
        for changed in (dict(source="src_changed"), dict(after=window["plan"]["afterSeconds"]),
                        dict(decision=dict(data["scale"]["decision"], responder="isa-system"))):
            try:
                audit_approval(dict(data["scale"], **changed), window)
            except RuntimeError:
                continue
            raise RuntimeError("missed a changed approval")
        print("Rejected a different source, late decision and self-approval.")
