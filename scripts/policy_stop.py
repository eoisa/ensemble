"""Interrupt a real CEL swarm. A returned job earns no grade or activity."""

import gzip
import hashlib
import json
import re
import sys
import tempfile
import time
from pathlib import Path

sys.dont_write_bytecode = True

from fleet import require
from policy_cases import PolicyCapacity, PolicyReserve, board, supervisors
from recall import Recall, audit_stop, stamp


def snapshot(detail):
    fields = ("id", "state", "generation", "revision", "spent", "held", "lastRecall", "slots",
              "matrixRetries", "tally", "partial", "measurement")
    return dict(counts=detail["counts"], effects=detail["effects"], sampledNs=time.time_ns(),
                mission={k: detail["mission"][k] for k in fields if k in detail["mission"]})


class PolicyStop(PolicyCapacity):
    interrupts_plan = True
    workers, slots = 4, 525
    limit = workers * slots
    additional_jobs = 100
    supervisors = supervisors(limit + additional_jobs)
    # Let the earliest authorized jobs reach the same pause as the
    # later pools. A grade before pause still fails this zero-grade drill.
    ticks, seconds = 448, 1200
    plan = 2100, 30, 45

    def pause_primary(self, run, first, save):
        mid = first["id"]
        plan = first["measurement"]
        require(re.fullmatch(r"mission_[a-z0-9]+", mid), "unexpected mission ID")
        at = stamp(plan["created"]).timestamp() + plan["afterSeconds"] + plan["durationSeconds"]
        time.sleep(max(0, at-2-time.time()))
        before = save("before.json", snapshot(run("status", mid)))
        save("live.json", self.executors(run, mid))
        partial = before["mission"].get("partial", {})
        print(f"Before pause · {partial.get('jobs', 0):,} partitions reporting "
              f"{partial.get('cases', 0):,} provisional checks", flush=True)
        time.sleep(max(0, at-time.time()))
        stop = save("stop.json", Recall.stop(self, run, mid, self.limit, "northstar/alex"))
        run("recall", mid, "2", "--all", profile="juniper/alex", failure="404")
        run("activity", "--planned", mid, failure="409")
        run("intervals", "--planned", mid, failure="409")
        # Give work pickers a chance to violate the fence independently of
        # how long the client took to assemble the return evidence.
        time.sleep(2)
        save("paused.json", snapshot(run("status", mid)))
        save("processes.json", self.executors(run, mid))
        save("activity.json", run("activity", mid)["summary"])
        # Join the actual returned IDs, rather than relying solely on counters.
        query = f"""
        BEGIN READ ONLY;
        SET LOCAL ensemble.tenant = 'evaluation-northstar';
        SET LOCAL ensemble.space = 'product';
        SELECT json_build_object(
            'assignments', count(*), 'partitions', count(DISTINCT x.data->'pack'->>'number'),
            'checks', sum((x.data->'pack'->>'count')::bigint),
            'observed', count(o.attempt), 'graded', count(g.attempt))
          FROM ensemble.recalled_work w JOIN ensemble.exposures x ON x.id=w.attempt AND x.for_mission=w.mission
          LEFT JOIN ensemble.observations o ON o.attempt=x.id
          LEFT JOIN ensemble.corpus_grades g ON g.mission=x.for_mission AND g.task=x.data->>'task'
         WHERE w.mission='{mid}' AND w.generation=2 AND w.returned_at IS NOT NULL;
        COMMIT;
        """
        save("joined.json", json.loads(self.sql(query)))
        run("stop", mid)
        save("cancel.json", run("recall", mid))
        require(run("recall", mid, "2", "--all", seconds=180) == stop["receipt"],
                "the first stop changed after cancellation")

    @classmethod
    def review(cls, directory, sustained):
        check_directory(directory, cls)


class OriginalStop(PolicyStop):
    # The first comparisons used smaller partitions.
    ticks = 288


class LargeStop(PolicyStop):
    workers, slots = PolicyReserve.workers, PolicyReserve.slots
    limit = workers * slots
    additional_jobs = PolicyReserve.additional_jobs
    supervisors = supervisors(limit + additional_jobs)
    ticks, seconds, plan = 1024, PolicyReserve.seconds, PolicyReserve.plan


class SignalStop(LargeStop):
    """Leave a larger partition for each early worker through the same pause."""
    ticks = 1184


def read_session(directory):
    def load(name):
        return json.loads((directory / (name + ".json")).read_text())

    issued = load("issued")
    extra = {}
    if (directory / "placement.json").exists():
        extra["placement"] = load("placement")
    return dict(mission=issued["id"], plan=issued["measurement"], corpus=issued["corpus"],
                grants=load("scale")["decision"], ramp=load("ramp")[-1], before=load("before"),
                live=load("live")["items"], stop=load("stop"), paused=load("paused"),
                processes=load("processes")["items"], activity=load("activity"),
                joined=load("joined"), cancel=load("cancel"), probe=load("peer"), baseline=load("baseline"), **extra)


def local_reports(directory, scale):
    # The first worker is the unrelated customer. Fleet starts the
    # remaining processes in numeric order. Never copy raw logs.
    files = sorted(directory.glob("worker-*.log"), key=lambda p: int(p.stem.split("-")[1]))
    require([p.name for p in files] == [f"worker-{i}.log" for i in range(1, scale.workers+2)],
            "incomplete process logs")
    pattern = r" INFO interrupted calls returned locally calls=(\d+) signalUs=(\d+) leftUs=(\d+) elapsedUs=(\d+)$"
    rows = []
    for index, file in enumerate(files):
        log = file.read_text()
        size = scale.slots if index else 2
        require(log.count(" INFO ensemble worker ready slots=") == 1
                and f" INFO ensemble worker ready slots={size} demo=true" in log, "wrong worker")
        lines = [line for line in log.splitlines() if "interrupted calls returned locally" in line]
        require(len(lines) == int(index != 0), "need one complete local report per primary process")
        for line in lines:
            m = re.search(pattern, line)
            require(m, "bad local report")
            n, signal, end, elapsed = map(int, m.groups())
            rows.append(dict(worker=index, calls=n, signalUs=signal, leftUs=end, elapsedUs=elapsed))
    return rows


def check_signals(data, scale):
    # Diagnostic only. Assumes the worker and PostgreSQL use the same
    # host clock. A client return cannot resolve a provider's liability.
    receipt = data["stop"]["receipt"]
    begin, locked, closed = [round(stamp(receipt[k]).timestamp()*1e6)
                             for k in ("startedAt", "lockedAt", "fencedAt")]
    rows = data["signals"]
    require([r["worker"] for r in rows] == list(range(1, scale.workers+1)), "changed worker order")
    for row in rows:
        a, b, delta = row["signalUs"], row["leftUs"], row["elapsedUs"]
        require(all(type(v) is int for v in row.values()) and row["calls"] == scale.slots
                and locked <= a <= b <= closed and delta >= 0 and abs(b-a-delta) <= 1000,
                "missing local stop, different clocks or late exit")
    first = min(r["signalUs"] for r in rows)
    last = max(r["signalUs"] for r in rows)
    left = max(r["leftUs"] for r in rows)
    print(f"Same-host stop · {len(rows)} groups of {scale.slots:,} · notices "
          f"{(first-begin)/1000:,.3f}–{(last-begin)/1000:,.3f} ms · all left by {(left-begin)/1000:,.3f} ms "
          f"· {(closed-left)/1000:,.3f} ms before fence record")


def audit(data, scale):
    _check_stop(data, scale, prior=0)
    if scale == SignalStop:
        check_signals(data, scale)


def check_one_prior_grade(data):
    # Kept separately as a counterexample to the zero-grade requirement.
    _check_stop(data, OriginalStop, prior=1)


def _check_stop(data, scale, *, prior):
    from policy_audit import check_grants, check_peer, check_placement, cmd

    plan, mid, corpus = data["plan"], data["mission"], data["corpus"]
    seats, jobs = scale.limit, scale.limit + scale.additional_jobs
    total = jobs + supervisors(jobs)
    workload = board(scale.ticks, jobs, scale.seconds)
    with tempfile.TemporaryDirectory() as work:
        source = Path(work) / "matrix.ndjson"
        source.write_text(json.dumps(workload, separators=(",", ":")) + "\n")
        manifest = cmd("corpus", "check", str(source))
    require(re.fullmatch(r"mission_[a-z0-9]+", mid) and corpus == dict(manifest, checker=corpus["checker"])
            and re.fullmatch(r"[a-f0-9]{64}", corpus["checker"])
            and plan["revision"] == plan["generation"] == 1 and plan["maxGapNs"] in (500_000_000, 10**9)
            and (plan["target"], plan["afterSeconds"], plan["durationSeconds"]) == scale.plan,
            "different mission, workload or timing")
    if "placement" in data:
        check_placement(data["placement"], seats, scale.workers, plan["durationSeconds"], jobs, stopped=True)
    check_grants(data, mid, seats)
    check_peer(data, plan)
    stop, before, paused = data["stop"], data["before"], data["paused"]
    receipt = stop["receipt"]
    audit_stop(receipt, seats)
    start = stamp(plan["created"]).timestamp() + plan["afterSeconds"]
    requested = stamp(receipt["startedAt"]).timestamp()
    require(receipt["mission"] == mid and receipt["work"]["revision"] == 1
            and 0 <= stop["firstSeen"] <= seats and stop["requestNs"] > 0
            and requested >= start + plan["durationSeconds"] and start < before["sampledNs"]/1e9 <= requested
            and data["probe"]["active"]["endedNs"] <= before["sampledNs"]
            and stamp(receipt["lastReturn"]).timestamp() + 2 <= paused["sampledNs"]/1e9,
            "missing or misstimed observations")
    finished = dict(jobs=0, passing=0, cases=0, passed=0)
    if prior:
        finished = before["mission"]["tally"]
        require(finished["jobs"] == finished["passing"] == prior
                and prior * (corpus["cases"]//jobs) <= finished["cases"] == finished["passed"]
                <= prior * ((corpus["cases"]+jobs-1)//jobs), "wrong earlier grade")
    for record in (before, paused):
        state = record["mission"]
        require(state["id"] == mid and state["slots"] == seats and state["measurement"] == plan
                and state["revision"] == 1 and state["held"] == state["spent"] == 0
                and not (state.get("matrixRetries") or record["effects"])
                and state.get("tally") == (finished if prior else None),
                "unexpected retries, result, effects or charges")
    state, quiet = before["mission"], paused["mission"]
    progress = state["partial"]
    require(state["state"] == "running" and state["generation"] == 1 and progress["jobs"] == seats
            and 0 < progress["cases"] < data["joined"]["checks"]
            and start <= stamp(progress["at"]).timestamp() <= requested
            and before["counts"] == dict(leased=seats, ready=jobs-seats-prior, accepted=prior, total=total)
            and quiet["state"] == "paused" and quiet["generation"] == quiet["lastRecall"] == 2
            and not quiet.get("partial")
            and paused["counts"] == dict(ready=jobs-prior, leased=0, accepted=prior, total=total),
            "missing work at pause or work credited afterward")
    live, returned = data["live"], data["processes"]
    previous = {p["executor"]: p for p in live}
    require(len(live) == len(previous) == len(returned) == scale.workers
            == len({p["poolTag"] for p in live}) == len({p["executor"] for p in returned})
            and sum(p["issued"] for p in returned) == seats + supervisors(jobs) + prior
            and sum(p["graded"] for p in returned) == prior, "missing executor")
    for p in returned:
        row = previous[p["executor"]]
        require(row["poolTag"] == p["poolTag"] and row["outstanding"] == scale.slots
                and row["issued"] == row["settled"] + scale.slots == p["settled"] == p["issued"]
                and p["outstanding"] == 0
                and 0 <= row["graded"] == row["recorded"] == p["recorded"] == p["graded"] <= prior
                and all(r[k] == 0 for r in (row, p) for k in ("charged", "reserved", "expired", "unknown")),
                "unexpected issuance, activity or settlement")
    joined = data["joined"]
    require(joined["assignments"] == joined["partitions"] == seats
            and joined["observed"] == joined["graded"] == 0
            and seats * (corpus["cases"] // jobs) <= joined["checks"]
            <= seats * ((corpus["cases"] + jobs - 1) // jobs), "wrong partitions or credited attempts")
    activity = data["activity"]
    header = activity["window"]
    require(header["tenant"] == "evaluation-northstar" and header["workspace"] == "product"
            and header["principal"] == "alex" and header["mission"] == mid
            and header["corpus"] == corpus and header["assignments"] == total and not header.get("plan")
            and activity["belowTargetNs"] == header["durationNs"] > 0 and not activity["meetsOverlap"]
            and activity["coverage"] == dict(assigned=jobs, complete=False, finished=finished)
            and activity["minimumActive"] == activity["excludedIntervals"] == activity["meanWorkersOnModels"] == 0
            and 0 <= activity["averageActive"] == activity["meanWorkersOnTools"] <= prior
            and activity["peakActive"] == activity["eligibleIntervals"] == activity["distinctWorkersWithEvidence"]
            == prior, "false capacity credit")
    end = data["cancel"]
    require(end["mission"] == mid and end["actor"] == "alex" and end["state"] == "cancelled"
            and end["revision"] == 1 and end["generation"] == 3 and end["previous"] == 2
            and end["assigned"] == end["returned"] == end["earlierMissing"] == end["atRisk"]
            == end["unknownBills"] == end["unknownEffects"] == 0 and not end["work"]["items"]
            and stamp(end["startedAt"]).timestamp() >= paused["sampledNs"]/1e9, "bad final cancellation")
    print(f"{progress['cases']:,} provisional checks · all {seats:,} returned · "
          "no credit for recalled jobs or new charges", flush=True)
    if prior:
        print(f"Zero-grade trial failed · earlier grades and intervals preserved: {prior}")



# Only these checked-in, synthetic receipts are accepted during verification.
ARCHIVES = {
    SignalStop: "e40c0a7b00069eefc51cc5a503b8d5f7e0539733b478477e608ff30b58845fa2",
    LargeStop: "6d18678eed733682e15c4871d1bfe548bc3419d769d937fcd2f900452b3c70b7",
    OriginalStop: "f5ff6c4618e9ca8733101e8776081d979aabdd08caf43eadfdd8873b6aa215c5",
}


def path_for(scale):
    name = "signal" if scale == SignalStop else str(scale.limit)
    return Path(__file__).resolve().parents[1] / "docs" / "results" / f"policy-stop-{name}.json.gz"


def check_directory(directory, scale):
    data = read_session(directory)
    if scale == SignalStop:
        data["signals"] = local_reports(directory, scale)
    audit(data, scale)
    return data


def record(directory, scale):
    data = check_directory(directory, scale)
    body = (json.dumps(data, sort_keys=True, separators=(",", ":"))+"\n").encode()
    file = path_for(scale)
    with file.open("xb") as f:
        f.write(gzip.compress(body, mtime=0))
    print(file.name, hashlib.sha256(body).hexdigest())


def check_archive(scale, digest):
    with gzip.open(path_for(scale), "rb") as f:
        payload = f.read(16 << 20)
        require(not f.read(1) and hashlib.sha256(payload).hexdigest() == digest, "changed return evidence")
    audit(json.loads(payload), scale)


def check_early_pair():
    # A specific failed run. Never apply this exception to audit() or to
    # a directory supplied to --record-signal.
    path = path_for(LargeStop).with_name("policy-stop-two-grades.json.gz")
    with gzip.open(path, "rb") as f:
        payload = f.read(16 << 20)
        require(not f.read(1) and hashlib.sha256(payload).hexdigest() ==
                "b5ee230af19168ebff73d4da732871bf087779bdac611abf03dd6f03ac240a4b", "changed diagnostic")
    data = json.loads(payload)
    require(data["before"]["mission"]["tally"]["cases"] == 5090331, "changed earlier work")
    _check_stop(data, LargeStop, prior=2)
    check_signals(data, LargeStop)


def check_missed():
    # The timeout left no complete export. These are aggregate samples
    # read directly in separate, read-only transactions before teardown.
    from policy_audit import check_grants, check_peer

    raw = path_for(LargeStop).with_name("policy-stop-missed.json").read_bytes()
    require(hashlib.sha256(raw).hexdigest() == "19d6f01a21af23d877934328bd825a625e7c6c58510937506149335fa7395f5f",
            "changed incomplete stop")
    data = json.loads(raw)
    mid, plan, before = data["mission"], data["plan"], data["before"]
    check_grants(dict(data, ramp=data["reservations"]), mid, LargeStop.limit)
    check_peer(data, plan)
    require(before["mission"]["id"] == mid and before["mission"]["measurement"] == plan
            and before["mission"]["partial"]["jobs"] == before["counts"]["leased"] == 26000
            and before["mission"]["partial"]["cases"] == 1082654283
            and data["corpus"]["cases"] == 68719476736 and not before["counts"]["accepted"]
            # This failed trial captured just the first executor page.
            # The complete aggregate above comes from the mission record.
            and len({p["poolTag"] for p in data["live"]}) == 16
            and sum(p["outstanding"] for p in data["live"]) == 20800
            and data["firstStops"] == {"the lease renewal timed out": 20}
            and sum(data["missedReports"].values()) == 40
            and sum(data["turnTimeouts"].values()) == 22654 and len(data["samples"]) == 3,
            "different scale or failure")
    last = stamp(plan["created"])
    for row in data["samples"]:
        at = stamp(row["sampledAt"])
        require(row["mission"] == mid and row["assigned"] == 26000 and row["returned"] == 3346
                and row["resolved"] == 0 and last < at and stamp(row["startedAt"]) <= stamp(row["lockedAt"])
                <= stamp(row["fencedAt"]) <= stamp(row["firstReturn"]) <= stamp(row["lastReturn"]) <= at
                and (at - stamp(row["startedAt"])).total_seconds() > 30, "changed partial stop")
        last = at
    print("Incomplete pause · only 3,346 of 26,000 returns recorded · no capacity credit")


if __name__ == "__main__":
    if len(sys.argv) == 1:
        require(ARCHIVES, "no reference drill")
        check_missed()
        check_early_pair()
        for profile, checksum in ARCHIVES.items():
            check_archive(profile, checksum)
    elif sys.argv[1] == "--check-signal" and len(sys.argv) == 3:
        check_directory(Path(sys.argv[2]), SignalStop)
    elif sys.argv[1] == "--record-signal" and len(sys.argv) == 3:
        record(Path(sys.argv[2]), SignalStop)
    elif sys.argv[1] == "--record" and (len(sys.argv) == 3 or len(sys.argv) == 4 and sys.argv[3] == "--large"):
        record(Path(sys.argv[2]), LargeStop if len(sys.argv) == 4 else PolicyStop)
    else:
        sys.exit("use python3 -B scripts/policy_stop.py [--record DIRECTORY [--large] | --check-signal DIRECTORY | --record-signal DIRECTORY]")
