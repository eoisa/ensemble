"""Check the policy trial's partitions, admissions, activity and recorded replay.

Only built-in synthetic examples are eligible. No child execution during an
archive review. A recount checks consistency and cannot attest historical time.
"""

import gzip
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess as sp
import tempfile

from fleet import require
from matrix import independently_count
from policy_cases import allowed, board, supervisors


def load(file):
    return json.loads(file.read_bytes())


def cmd(*args):
    return json.loads(sp.check_output(["ensemble", *args], env=dict(PATH=os.environ["PATH"]), timeout=240))


def read_session(directory):
    scale = load(directory / "scale.json")["decision"]
    extra = {}
    if (directory / "peer.json").exists():
        extra = dict(probe=load(directory / "peer.json"), baseline=load(directory / "baseline.json"))
    if (directory / "loss-timing.json").exists():
        extra["recovery"] = {k: load(directory / f"loss-{k}.json") for k in ("timing", "starts", "processes", "pairs")}
        extra["recovery"]["leases"] = load(directory / "lost-leases.json")
        if (directory / "loss-earlier.json").exists():
            extra["recovery"]["earlier"] = load(directory / "loss-earlier.json")
        if (directory / "loss-pace.json").exists():
            extra["recovery"]["pace"] = load(directory / "loss-pace.json")
        if (directory / "loss-observer.json").exists():
            extra["recovery"]["observer"] = load(directory / "loss-observer.json")
    if (directory / "placement.json").exists():
        extra["placement"] = load(directory / "placement.json")
    if (directory / "consent.json").exists():
        from selection_receipt import capture
        extra["selection"] = capture(directory)
    return dict(processes=load(directory / "processes.json")["items"], **extra,
                grants=scale if isinstance(scale, list) else [scale],
                peers=load(directory / "latencies.json"),
                ramp=load(directory / "ramp.json")[-1],
                planned=load(directory / "planned.json"), elapsed=load(directory / "elapsed.json"),
                replay=load(directory / "replayed.json"),
                terminal=json.loads((directory / "replay-progress.log").read_text().splitlines()[-1]))


def check_grants(receipt, mission, seats):
    current = 16
    expected = []
    for threshold in (100, 1000, 5000, 10000, 25000, 35000):
        expected.append(min(threshold, seats))
        if threshold >= seats:
            break
    require([d["proposed"] for d in receipt["grants"]] == expected, "missing scale band")
    seen = set()
    # Each run must use one system identity, including pre-rename archives.
    system = receipt["grants"][0]["requester"]
    require(system in ("ensemble-system", "isa-system"), "unexpected system identity")
    for d in receipt["grants"]:
        f = d["forecast"]
        require(d["mission"] == f["mission"] == mission and d["requester"] == system
                and d["responder"] == "alex" and d["state"] == "approved" and d["kind"] == "scale"
                and d["reviewThrough"] == seats and d["id"] not in seen
                and f["slots"] == d["proposed"] and f["fits"] == f["free"] == d["proposed"] - current
                and f["leased"] == current and f["ready"] >= f["fits"] and f["reserve"] == 0
                and re.fullmatch(r"[a-f0-9]{64}", d["digest"]), "missing decision or different terms")
        seen.add(d["id"])
        current = d["proposed"]
    require(receipt["ramp"]["leased"] == seats and receipt["ramp"]["after"] > 0, "missing ramp")


def check_admission(receipt, jobs, pools, mission, seats):
    check_grants(receipt, mission, seats)
    require(0 < receipt["peers"]["otherMission"] < receipt["peers"]["firstMission"],
            "missing ramp or peer mission")
    processes = receipt["processes"]
    lead = "selection" in receipt
    if lead:
        require(len(processes) == pools + 1 and len({p["executor"] for p in processes}) == len(processes),
                "lead shared a checker identity")
        processes = [p for p in processes if p["poolTag"] != "shared"]
    require(len({p["poolTag"] for p in processes}) == len({p["executor"] for p in processes})
            == len(processes) == pools, "missing process")
    for p in processes:
        require(p["graded"] == p["recorded"] and p["graded"] * pools >= seats
                and p["issued"] == p["settled"] and p["charged"] == p["unknown"] == p["reserved"]
                == p["outstanding"] == p["expired"] == 0, "missing, uncertain or charged work")
    require(sum(p["graded"] for p in processes) == jobs, "unverified assignments")
    require(sum(p["settled"] for p in processes) == jobs + 2 * supervisors(jobs) - int(lead),
            "different number of settlements")


def check_placement(record, seats, pools, duration, jobs, *, stopped=False):
    profile = {(500, 60): "policy-trial", (5000, 120): "policy-spread" if jobs == 5400 else "policy-scale",
               (25000, 60): "policy-capacity", (26000, 60): "policy-reserve", (28000, 1800): "policy-window"}
    if stopped:
        profile = {(2100, 45): "policy-stop", (26000, 60): "policy-stop-scale"}
    require(record["succeeded"] is True and record["profile"] == profile.get((seats, duration))
            and re.fullmatch(r"[a-f0-9]{64}", record["binarySha256"])
            and re.fullmatch(r"[A-Za-z0-9._+-]{1,80}", record["machine"])
            and re.fullmatch(r"[A-Za-z0-9._+-]{1,100}", record["kernel"])
            and record["postgres"].startswith("postgres (PostgreSQL) "), "changed placement profile")
    groups = record["requested"]
    launches = record["observedLaunches"]
    expected = dict(api=1, peer=1, worker=pools)
    if not stopped:
        require(type(launches.get("replay")) is int and launches["replay"] >= 1, "no replay")
        expected["replay"] = launches["replay"]
    require(set(groups) == {"database", "control", "workers"}
            and record["observedPostgres"] == groups["database"]
            and launches == expected, "wrong placement observations")
    seen = set()
    for group in groups.values():
        require(group and sorted(set(group)) == group and all(type(n) is int and n >= 0 for n in group)
                and seen.isdisjoint(group), "invalid or overlapping CPU sets")
        seen.update(group)
    print(f"Linux · {record['machine']} · {record['profile']} · {len(seen)} logical CPUs")


def check_peer(receipt, plan):
    from recall import stamp, audit_stop
    probe = receipt["probe"]
    stop = probe["stop"]
    active, baseline = probe["active"], receipt["baseline"]
    later = probe.get("later", [])
    offsets = (600, 1200, 1740) if plan["durationSeconds"] == 1800 else ()
    require(len(later) == len(offsets), "incomplete peer time series")
    for row in (active, baseline, *later):
        times = row["samplesNs"]
        require(len(times) == 1000 and min(times) > 0 and sorted(times)[949] == row["p95Ns"]
                and sum(times) <= row["endedNs"] - row["startedNs"], "inconsistent peer observations")
    require(active["mission"] == baseline["mission"] != stop["receipt"]["mission"] and stop["requestNs"] > 0,
            "different comparison workloads")
    audit_stop(stop["receipt"], 1)
    created = round(stamp(plan["created"]).timestamp()*1e9)
    start = created + plan["afterSeconds"]*10**9
    end = start + plan["durationSeconds"]*10**9
    pause = round(stamp(stop["receipt"]["startedAt"]).timestamp()*1e9)
    resumed = round(stamp(stop["receipt"]["lastReturn"]).timestamp()*1e9)
    in_window = baseline["endedNs"] < created < start < pause < resumed <= active["startedNs"] < active["endedNs"] < end
    relative = active["p95Ns"] / baseline["p95Ns"]
    passed = in_window and relative <= 1.2 and active["p95Ns"] <= 100_000_000 and stop["requestNs"] <= 2_000_000_000
    print(f"Peer · p95 {baseline['p95Ns']/1e6:.3f} → {active['p95Ns']/1e6:.3f} ms · {relative:.3f}× · "
          f"pause CLI {stop['requestNs']/1e6:.3f} ms · within window {in_window} · peer target met {passed}")
    last = active["endedNs"]
    for row, offset in zip(later, offsets):
        require(row["mission"] == baseline["mission"] and last < row["startedNs"]
                and start + offset*10**9 <= row["startedNs"] < row["endedNs"], "wrong follow-up sample")
        relative = row["p95Ns"] / baseline["p95Ns"]
        last = row["endedNs"]
        met = last <= end and relative <= 1.2 and row["p95Ns"] <= 100_000_000
        print(f"Peer at +{offset} s · {row['p95Ns']/1e6:.3f} ms · {relative:.3f}× · met {met}")
        passed = passed and met
    return passed


def explain_shortfall(rows, duration, target, gaps, below):
    """Split an already verified shortfall by remaining jobs and grant overlap.

    Jobs have exactly one final accepted attempt each. Ended grants
    eliminate jobs permanently. Grants on rejected attempts never count.
    The categories describe evidence limits, not the cause of an outage.
    """
    from collections import Counter
    require(duration > 0 and target > 0, "wrong window")
    changes = {}
    jobs = 0

    def change(at, name, delta):
        changes.setdefault(max(0, min(duration, at)), Counter())[name] += delta

    for row in rows:
        if "job" not in row:
            continue
        attempt, = row["attempts"]
        start, end = attempt["grantedNs"], attempt["untilNs"]
        require(start <= end, "reversed grant")
        jobs += 1
        change(start, "grants", 1)
        change(end, "grants", -1)
        change(end, "ended", 1)
    last = 0
    for start, end, low in gaps:
        require(last <= start < end <= duration and 0 <= low < target, "invalid shortfall")
        change(start, "below", 1)
        change(end, "below", -1)
        last = end
    change(duration, "below", 0)

    result = dict(ended=0, grants=0, progress=0)
    state = Counter()
    previous = 0
    for at, delta in sorted(changes.items()):
        if at > previous:
            shortage = jobs - state["ended"] < target
            grant_gap = state["grants"] < target
            require(not grant_gap or state["below"], "credit above the grant limit")
            if state["below"]:
                key = "ended" if shortage else "grants" if grant_gap else "progress"
                result[key] += at - previous
        state.update(delta)
        previous = at
    require(sum(result.values()) == below, "unexplained shortfall")
    return result


def at_minimum(rows, at, expected):
    """Explain one instant from independently_count, after checking every interval.

    Count only a final accepted grant. Original interrupted attempts, even
    those with recorded progress, cannot be used to fill in missing time.
    """
    from collections import Counter
    counts = Counter()
    for row in rows:
        if "job" not in row:
            continue
        attempt, = row["attempts"]
        if not attempt["grantedNs"] <= at < attempt["untilNs"]:
            continue
        spans = attempt["spans"]
        if at < spans[0]["startNs"]:
            state = "beforeProgress"
        elif at >= spans[-1]["endNs"]:
            state = "afterProgress"
        else:
            state = "betweenSpans"
            for span in spans:
                if span["startNs"] <= at < span["endNs"]:
                    uncertainty = span["uncertaintyNs"]
                    lo = max(span["startNs"], attempt["grantedNs"]) + uncertainty
                    hi = min(span["endNs"], attempt["untilNs"]) - uncertainty
                    state = "active" if lo <= at < hi else "clockMargin"
                    break
        counts[state] += 1
    require(counts["active"] == expected, "minimum disagrees with interval classification")
    print(f"At +{at/1e9:.9f}s · {sum(counts.values()):,} accepted grants in force ·", dict(counts))
    return counts


def confirm_gap_analysis(observed, header, rows, recovered, summary):
    """Independently replay the result, including one nanosecond below its boundary."""
    maximum = header["maxGapNs"]
    target = header["target"]

    def recount(cutoff):
        spans = []
        stats = independently_count(header, rows, jobs_expected=header["corpus"]["jobs"],
                                    supervisors=supervisors(header["corpus"]["jobs"]), batch=None,
                                    strict_gap_ns=cutoff if cutoff < maximum else None,
                                    shortfalls=spans, recovered=recovered)
        bound = dict(maxGapNs=cutoff, minimumActive=stats["minimumActive"], belowTargetNs=stats["belowTargetNs"])
        return bound, spans

    require(observed["wholeSpanBounds"] == [recount(maximum*pct//100)[0]
                                             for pct in (25, 50, 60, 70, 80, 90, 100)],
            "stricter whole-span count differs from the stored evidence")
    if summary["minimumActive"] < target:
        require("targetSupport" not in observed, "relaxed the requested concurrency target")
        return
    support = observed["targetSupport"]
    cutoff = support["tightest"]["maxGapNs"]
    # Each archived policy assignment made multiple timed comparisons.
    require(1 < cutoff <= maximum, "unexpected policy gap")
    bound, missed = recount(cutoff)
    require(bound == support["tightest"] and not missed, "cutoff did not sustain target")
    prior, missed = recount(cutoff - 1)
    require(missed and prior["minimumActive"] < target and
            missed[0][0] == support["firstMissWithOneNsLess"], "cutoff is not minimal")
    print(f"Smallest whole-span gap supporting {target:,} · {cutoff} ns · "
          f"one ns less misses at +{missed[0][0]/1e9:.9f}s")


def analyze(header, rows, activity, directory, source, mode, *, led=False, recovered=frozenset()):
    jobs = header["corpus"]["jobs"]
    stats = activity["summary"]
    plan = header.get("plan", {})
    require(header == stats["window"] and activity.get("phase") == ("complete" if plan else None)
            and activity["revision"] == 1
            and activity["recordedAttempts"] == activity["testAttempts"] == jobs
            and activity["settledAttempts"] == jobs + 2 * supervisors(jobs) + int(led) + len(recovered)
            and header["assignments"] == jobs + supervisors(jobs)
            and header["maxGapNs"] in (500_000_000, 10**9) and stats["meanWorkersOnModels"] == 0
            and stats["coverage"] == dict(complete=True, assigned=jobs, finished=header["final"]),
            "incomplete measurement")
    args = ["capacity", "recount", "--trace", "--corpus", str(source)]
    if mode == "planned":
        args += ["--timeline", "--gap-analysis", "--plan-id", plan["id"]]
    calculation = cmd(*args, str(directory / (mode + ".ndjson")))
    result = calculation["result"]
    seconds = result.pop("perSecondMinima")
    if mode == "planned":
        peaks = result.pop("perSecondPeaks")
        missed = result.pop("perSecondBelowTargetNs")
        limits = result.pop("shortfallLimits", None)
        require(len(peaks) == len(missed) == len(seconds) and sum(missed) == stats["belowTargetNs"]
                and max(peaks) == stats["peakActive"], "inconsistent timeline")
    require(result == stats and min(seconds) == result["minimumActive"]
            and len(seconds) == (header["durationNs"]+10**9-1)//10**9,
            "service result changed during recount")
    require(len({r["job"]["attempt"] for r in rows if "job" in r}) == jobs
            and all(r.get("planId") == plan.get("id") for r in rows), "duplicate attempt or wrong plan")
    minimum_at, gaps = [], []
    independent = independently_count(header, rows, jobs_expected=jobs, batch=None, supervisors=supervisors(jobs),
                                      recovered=recovered, minimum_at=minimum_at, shortfalls=gaps)
    for k, v in independent.items():
        require(abs(stats[k] - v) < 1e-8, f"different {k}")
    if mode == "planned":
        at_minimum(rows, minimum_at[0], stats["minimumActive"])
        confirm_gap_analysis(calculation["progressGaps"], header, rows, recovered, independent)
        split = explain_shortfall(rows, header["durationNs"], header["target"], gaps, stats["belowTargetNs"])
        expected_limits = dict(tooFewJobsNs=split["ended"], tooFewGrantsNs=split["grants"],
                               tooLittleProgressNs=split["progress"]) if gaps else None
        require(limits == expected_limits, "independent shortfall analysis differs")
        if gaps:
            print(f"{len(gaps)} shortfalls · first at +{gaps[0][0]/1e9:.9f} s · "
                  f"not enough remaining jobs {split['ended']/1e9:.9f} s · "
                  f"not enough accepted grants {split['grants']/1e9:.9f} s · "
                  f"not enough verified progress {split['progress']/1e9:.9f} s")
        lower = []
        thresholds = [100, 200, 250, 350, 400, 420, 500]
        if header["maxGapNs"] == 500_000_000:
            thresholds = [50, 100, 125, 150, 175, 200, 250, 300, 350, 400, 450]
        if header["durationNs"] >= 1800*10**9:
            thresholds.extend([550, 600, 650, 700, 750, 800, 850, 900])
        thresholds = [ms for ms in thresholds if ms * 10**6 < header["maxGapNs"]]
        for ms in thresholds:
            strict = independently_count(header, rows, jobs_expected=jobs, batch=None, supervisors=supervisors(jobs),
                                         strict_gap_ns=ms*10**6, recovered=recovered)
            lower.append(strict["minimumActive"])
        require(lower == sorted(lower) and lower[-1] <= independent["minimumActive"],
                "stricter gaps improved concurrent progress")
        labels = "/".join(map(str, thresholds))
        print(f"Conservative minima under {labels} ms gap limits ·", *lower)
    spans = [s for row in rows for a in row["attempts"] for s in a["spans"]]
    longest = max(s["maxGapNs"] for s in spans)
    require(len(spans) == stats["eligibleIntervals"] + stats["excludedIntervals"], "lost span")
    print(f"{mode} · minimum {stats['minimumActive']:,} · peak {stats['peakActive']:,} · "
          f"mean {stats['averageActive']:.3f} · below target {stats['belowTargetNs']/1e9:.6f}s · "
          f"longest admitted progress gap {longest/1e6:.3f} ms")
    return seconds


def shift_to_elapsed(row, plan):
    require(row.pop("planId") == plan["id"], "wrong planned row")
    delta = plan["afterSeconds"] * 10**9
    for a in row["attempts"]:
        a["grantedNs"] += delta
        a["untilNs"] += delta
        for s in a["spans"]:
            s["startNs"] += delta
            s["endNs"] += delta
    return row


def verify(directory, receipt, *, ticks, jobs, pools, limit, target, offset, duration, seats=None, led=False, loss=0, uniform=False):
    require(type(led) is bool and led == ("selection" in receipt), "missing or unexpected selection")
    source = directory / "matrix.ndjson"
    require(type(loss) is int and loss >= 0 and bool(loss) == ("recovery" in receipt),
            "missing or unexpected recovery evidence")
    require(type(uniform) is bool and (not uniform or loss), "uniform protocol needs a loss trial")
    approved = board(ticks, jobs, limit, retries=loss)
    require(source.read_bytes() == (json.dumps(approved, separators=(",", ":"))+"\n").encode(),
            "policy, table or cases changed")
    cases = approved["cases"]
    manifest = cmd("corpus", "check", str(source))
    with (directory / "planned.ndjson").open() as f:
        header = json.loads(next(f))
        rows = [json.loads(line) for line in f]
    plan = header["plan"]
    identity = header["corpus"]
    require(header["tenant"] == "evaluation-northstar" and header["workspace"] == "product"
            and header["principal"] == "alex" and identity["engine"] == "cel-v1"
            and identity == dict(manifest, checker=identity["checker"])
            and plan["target"] == header["target"] == target and plan["afterSeconds"] == offset
            and plan["durationSeconds"] == duration and header["durationNs"] == duration*10**9
            and header["final"] == dict(jobs=jobs, passing=jobs, cases=cases, passed=cases),
            "wrong mission, owner, target or totals")
    if led:
        from selection_receipt import validate
        validate(receipt, header, directory, source, cmd, ticks, jobs, limit)
    recovered = frozenset()
    if loss:
        from loss_trial import check_recovery
        require(led and "probe" in receipt and "placement" not in receipt, "missing lead or peer in recovery trial")
        check_grants(receipt, header["mission"], seats)
        recovered = check_recovery(receipt, header, rows, dict(
            ticks=ticks, jobs=jobs, pools=pools, limit=limit, target=target, offset=offset,
            duration=duration, seats=seats, led=led, loss=loss, **(dict(uniform=True) if uniform else {})))
    else:
        check_admission(receipt, jobs, pools, header["mission"], seats or jobs)
    if "placement" in receipt:
        check_placement(receipt["placement"], seats or jobs, pools, duration, jobs)
    if target == 25000 or "probe" in receipt:
        check_peer(receipt, plan)
    require(receipt["replay"] == dict(source="replayed_grades_unverified_timing",
                                       result=receipt["planned"]["summary"])
            and receipt["terminal"] == dict(phase="compared", jobs=jobs, cases=cases,
                                          comparedJobs=jobs, comparedCases=cases, unfinished={}),
            "missing replay")
    seconds = analyze(header, rows, receipt["planned"], directory, source, "planned", led=led, recovered=recovered)
    for r in rows:
        shift_to_elapsed(r, plan)
    elapsed = receipt["elapsed"]["summary"]["window"]
    original = dict(header, durationNs=elapsed["durationNs"], target=25000)
    del original["plan"]
    require(original == elapsed, "different elapsed scope")
    with (directory / "elapsed.ndjson").open() as f:
        require(json.loads(next(f)) == elapsed and all(json.loads(line) == row
                for line, row in zip(f, rows, strict=True)), "traces disagree after shifting clock")
    analyze(elapsed, rows, receipt["elapsed"], directory, source, "elapsed", led=led, recovered=recovered)
    print(f"{jobs:,} jobs · {cases:,} combinations · expected {allowed(ticks):,} allows and "
          f"{cases-allowed(ticks):,} denials · {pools} pools · {len(receipt['grants'])} decisions")
    return seconds

# Keep a single set of clock samples. Elapsed and planned records differ
# only by the declared origin and plan identity. Reconstruct and recount
# the untrimmed view during every archive check.
def archive(directory, dest, params):
    record = read_session(directory)
    seconds = verify(directory, record, **params)
    trace = (directory / "planned.ndjson").read_bytes()
    blob = gzip.compress(trace, mtime=0)
    dest.mkdir()
    (dest / "matrix.ndjson").write_bytes((directory / "matrix.ndjson").read_bytes())
    (dest / "planned.ndjson.gz").write_bytes(blob)
    document = dict(parameters=params, measurements=record, perSecondMinima=seconds,
                    traceSHA256=hashlib.sha256(trace).hexdigest())
    b = (json.dumps(document, indent=2, sort_keys=True) + "\n").encode()
    (dest / "receipt.json").write_bytes(b)
    print("Receipt SHA256", hashlib.sha256(b).hexdigest())
    return hashlib.sha256(b).hexdigest()


def read_archive(path, digest):
    doc = (path / "receipt.json").read_bytes()
    require(hashlib.sha256(doc).hexdigest() == digest, "changed trial receipt")
    data = json.loads(doc)
    with gzip.open(path / "planned.ndjson.gz", "rb") as f:
        trace = f.read(128 << 20)
        require(not f.read(1) and hashlib.sha256(trace).hexdigest() == data["traceSHA256"], "changed trace")
    record = data["measurements"]
    plan = record["planned"]["summary"]["window"]["plan"]
    with tempfile.TemporaryDirectory() as work:
        d = Path(work)
        (d / "matrix.ndjson").write_bytes((path / "matrix.ndjson").read_bytes())
        (d / "planned.ndjson").write_bytes(trace)
        with (d / "planned.ndjson").open() as src, (d / "elapsed.ndjson").open("w") as out:
            next(src)
            print(json.dumps(record["elapsed"]["summary"]["window"]), file=out)
            for line in src:
                print(json.dumps(shift_to_elapsed(json.loads(line), plan)), file=out)
        seconds = verify(d, record, **data["parameters"])
        require(seconds == data["perSecondMinima"], "second-by-second trace differs")


ARCHIVES = {
    "private-read-reserve-window": "ccf8aee171a97bd7ad23e567a39755f763f8bb1350cd713ae775c871e95865fc",
    "private-read-reserve-recovery": "0adc67b32cf7cb7ef8ae69307b043be37fdff25d563f35eb63bd6a7712219340",
    "private-read-uniform-recovery": "ed30ef7b23505ec8fbb6a4e67363b6f9e861738887c433765c74df575de9df7f",
    "private-read-warning": "4493782084fc1ef7c12a324c71fec78dccc46f3ee0568b4d3b49e7a2ca609798",
    "private-read-recovery": "21e65671dc08d4a4ce6441bc553d9d45515802a3ade2629375fab32f20d30fe1",
    "private-read-model-lead": "a148f1afc5f53601bb6ac2f0c0707af3bc4f841522048568d06bcadceaba7471",
    "private-read-half-second-window": "d1b3922a45c34a658342054bb5b108c6b20b0c259efcab6f8fc43737cfc92f70",
    "private-read-half-second-reserve": "6038f5be5168ce96a14066a543c700c4ef4d283ec82c3c25173c6bedccf0bb9a",
    "private-read-half-second-small": "d28e9cbcfb1391d46f75dce4a03e32174e87002471eebad7944ab80ab8e4e9a0",
    "private-read-half-hour": "851b70c8cada26eee24bab241942efeefc497ab00aa13207fc5c9ae6da387db6",
    "private-read-placed": "a1067fb0ecd251ba3131d657506cd380271539f976e62e5454ff32a39fdac4c7",
    "private-read-linux": "dea562a6500dd67384206344ff3f1d1956883cace5a97f16ec872d094c4503bd",
    "private-read-25000": "cb21c845c0f72c27c72b2478f01d3e1fb6a0dd4215225047832e7879c6544857",
    "private-read-5000": "0a21679b3a03e2508b4f2556659db8f041bcaf992c3d4dcbc8ba4157d2c9d920",
    "private-read-500": "98c044bd9bf86246c798f0c3429a4d20db1e758ee6f8257caad4fdf6b5c45a73",
}


def check_incomplete_returns(root):
    """Inspect the loss receipts and stop without inferring any successful intervals."""
    from collections import Counter
    from loss_trial import FullLoss, check_pool_pace
    from selection_receipt import check_selection
    from recall import stamp
    raw = (root / "private-read-return-stop.json.gz").read_bytes()
    require(hashlib.sha256(raw).hexdigest() == "f3729a777fe1934a222d1d6917dc94443cc0a8505fc558c760f6090c9f312e3c", "changed return failure")
    r = json.loads(gzip.decompress(raw))
    source, plan, last = r["corpus"], r["plan"], r["last"]
    require(r["source"] == "f410bcc" and source["retries"] == 1000 and source["jobs"] == 33600
            and source["jobSeconds"] == FullLoss.seconds and source["cases"] == 64 * 912 ** 3
            and (plan["target"], plan["afterSeconds"], plan["durationSeconds"]) == FullLoss.plan
            and plan["maxGapNs"] == 500_000_000 and r["ramp"][-1]["leased"] == FullLoss.limit
            and r["ramp"][-1]["after"] < plan["afterSeconds"] and not any(k in r for k in ("planned", "replay")),
            "different return trial")
    start, agreed = check_selection(r, r)
    require(start == stamp(plan["created"]) and (agreed-start).total_seconds() < r["ramp"][-1]["after"],
            "different model selection")
    check_grants(dict(r, ramp=r["ramp"][-1]), r["mission"], FullLoss.limit)
    require(not check_peer(r, plan), "changed peer finding")
    loss = r["recovery"]
    timing, restarted = loss["timing"], loss["starts"]
    departed = set(restarted["retired"])
    fresh = set(restarted["fresh"])
    leases = loss["leases"]
    before = {p["poolTag"]: p for p in loss["processes"]["items"]}
    after = {p["poolTag"]: p for p in r["processes"]}
    # This version saved only the first executor page. Preserve that
    # limitation. The two new identities are known from the launch receipt.
    known = (set(before) | fresh) - {"shared"}
    require(r["processRevision"] == 1 and r["moreProcesses"] is True and len(r["processes"]) == 16
            and len(known) == 23 and sum(p["graded"] for p in after.values()) == 2904,
            "changed incomplete ledger")
    require(len(before) == 22 and len(after) == 16 and len(departed) == len(fresh) == 2
            and departed < before.keys() and set(after) < set(before) | fresh and not departed & fresh
            and start.timestamp()+FullLoss.cut <= timing["before"]/1e9 <= timing["after"]/1e9
            < start.timestamp()+FullLoss.cut+2 and 0 <= timing["span"] < 10**9
            and {e["poolTag"] for e in restarted["retirements"] if e["retirement"] == "POOL-LOSS"
                 and timing["after"]/1e9 <= stamp(e["retiredAt"]).timestamp() <= restarted["started"]/1e9}
                == departed, "changed interrupted processes")
    require(Counter(e["lost"] for e in leases) == {tag:500 for tag in departed}
            and all(len({e[k] for e in leases}) == 1000 for k in ("first","task","number"))
            and all(e["partial"] > 0 and stamp(e["until"]).timestamp() > timing["after"]/1e9 for e in leases)
            and all(before[t]["outstanding"] == 500
                    and before[t]["graded"] == 0 for t in departed)
            and last["matrixRetries"] == 1000, "different loss or replacement")
    require(check_pool_pace(loss["pace"], r, leases, known, source["jobs"]),
            "expected timely staff warning")
    sample = r["supplement"]
    require(sample["revision"] == r["source"] and len(sample["status"]) == 33, "wrong reading series")
    prior = start
    for row in sample["status"]:
        at = stamp(row["at"])
        require(row["state"] == "running" and prior < at and row["revision"] == row["generation"] == 1
                and stamp(row["created"]) == start and row["slots"] == FullLoss.limit and row["jobs"] == source["jobs"]
                and row["total"] == source["cases"] and 0 <= row["retries"] <= 1000
                and 0 <= row["provisional"] < row["total"] and 0 <= row["inProgress"] <= row["slots"],
                "inconsistent owner reading")
        prior = at
    staff = sample["pace"]
    require(len(staff) == 10 and [s["behind"] for s in staff] ==
            [2120,4623,4878,7964,0,0,0,0,10155,0], "different pressure series")
    for s in staff:
        require(s["mission"] == r["mission"] and s["revision"] == s["generation"] == 1
                and s["pools"]["count"] == len(s["pools"]["rows"]) == FullLoss.workers
                and s["graded"] + s["unassigned"] + s["unexpired"] + s["expired"] == source["jobs"]
                and {p["tag"] for p in s["pools"]["rows"]} == known-departed
                and all(sum(p[k] for p in s["pools"]["rows"]) == s[k]
                        for k in ("unexpired","expired","behind","assessed","noPage")), "invalid staff reading")
    require(staff[-1]["unexpired"] == 0 and staff[-1]["expired"] == 16619
            and last["id"] == r["mission"] and last["owner"] == r["owner"] == "alex"
            and last["state"] == "blocked" and last["spent"] == last["held"] == 0
            and last["result"].startswith("Matrix retry allowance reached.")
            and last["counts"] == dict(accepted=3193, leased=0, ready=30452, total=34462)
            and last["tally"] == dict(passing=3193, jobs=3193, passed=4613432050, cases=4613432050)
            and stamp(last["updated"]) > max(prior, stamp(staff[-1]["at"])), "wrong stopped state")
    workers = r["workers"]
    stops = [w["stop"] for w in workers if "stop" in w]
    require([w["ordinal"] for w in workers] == list(range(1,25))
            and [w["slots"] for w in workers] == [2,500,500] + [1400]*19 + [500,500]
            and Counter(s["reason"] for s in stops) == Counter({"the caller's deadline elapsed":15,
                                                               "the lease renewal timed out":6})
            and all(0 <= s["completed"] < s["count"] for s in stops)
            and sum(w["missed"] for w in workers) == 158
            and sum((Counter(w["turns"]) for w in workers),Counter()) == Counter(deadline=25860),
            "changed worker diagnostics")
    print("Blocked after two pool losses and 3,193 grades. 16 of 24 process rows retained. No activity credited.")


def check_uniform_gap(results):
    """Recheck early stops without ever crediting the lost provisional counts."""
    from loss_trial import ShortReserveLoss, ShortUniformLoss
    check_progress_gap(results, "uniform", ShortUniformLoss, "43c39d4", 66_141_760,
                       "77421e9b0218e629fede7e6bd4dc919e83cfd4bb5de7c9d3ea324298e84d945d", ages=False)
    check_progress_gap(results, "reserve", ShortReserveLoss, "1e86b47", 93_632_223,
                       "28aff8fb6696a7365bd60cd2ffdca42e3ca41176d9054559d002fdd630d1ca2e", ages=True)


def check_progress_gap(results, name, profile, revision, completed, digest, *, ages):
    from collections import Counter
    from loss_trial import grant_ages
    from recall import stamp
    raw = (results / f"private-read-{name}-gap.json.gz").read_bytes()
    require(hashlib.sha256(raw).hexdigest() == digest,
            "changed incomplete uniform trial")
    item = json.loads(gzip.decompress(raw))
    plan, source, stop, leases = (item[k] for k in ("plan", "corpus", "stop", "leases"))
    start = stamp(plan["created"]).timestamp()
    require(item["source"] == revision and source["retries"] == 1000 and source["jobs"] == 35000
            and source["jobSeconds"] == profile.seconds and source["cases"] == 64 * profile.ticks ** 3
            and (plan["target"], plan["afterSeconds"], plan["durationSeconds"]) == profile.plan
            and plan["maxGapNs"] == 500_000_000 and item["ramp"][-1]["leased"] == profile.limit
            and item["ramp"][-1]["after"] < plan["afterSeconds"]
            and start+profile.cut <= stop["before"]/1e9 <= stop["after"]/1e9 < start+profile.cut+2
            and 0 <= stop["span"] < 10**9, "inconsistent uniform interruption")
    lost = Counter(a["lost"] for a in leases)
    require(len(lost) == 2 and all(n == profile.lost_slots for n in lost.values())
            and all(len({a[k] for a in leases}) == len(leases) for k in ("first", "task", "number"))
            and all(type(a["partial"]) is int and a["partial"] >= 0
                    and stamp(a["until"]).timestamp() > stop["after"]/1e9 for a in leases),
            "missing or duplicated interrupted assignments")
    missing = Counter(a["lost"] for a in leases if not a["partial"])
    require(list(missing.values()) == [32] and sum(a["partial"] for a in leases) == completed
            and item["reason"] == "expected provisional work for each interrupted assignment",
            "unexpected provisional work")
    if ages:
        require(grant_ages(leases, plan, stop["before"]) == Counter(reported=968, young=32),
                "unexpected ages for interrupted assignments")
        gaps = [stop["before"]/1e9 - stamp(row["grantedAt"]).timestamp()
                for row in leases if not row["partial"]]
        require(5.5 < min(gaps) < 5.6 and 6.7 < max(gaps) < 6.8, "changed grant age range")
    print(f"Trial with {profile.workers} pools stopped before recovery. 32 of 1,000 interrupted leases without progress. No credit.")


def check_loss_stops(results):
    """These trials failed before replacement. Never feed their counts to the activity verifier."""
    from collections import Counter
    from loss_trial import FullLoss
    from recall import stamp
    raw = (results / "private-read-loss-stops.json.gz").read_bytes()
    require(hashlib.sha256(raw).hexdigest() == "31aa6547e7cc34c3797a955b4de26b4d038f9cb477d6ae4a76c8b2c6fb020df9",
            "changed incomplete interruption results")
    cases = json.loads(gzip.decompress(raw))
    require(len(cases) == 1, "wrong incomplete trial count")
    for item in cases:
        plan, source = item["plan"], item["corpus"]
        created = stamp(plan["created"]).timestamp()
        timing = item["stop"]
        require(item["source"] == "f410bcc" and source["retries"] == 1000 and source["jobs"] == 33600
                and source["jobSeconds"] == FullLoss.seconds and source["cases"] == 64 * 912 ** 3
                and (plan["target"], plan["afterSeconds"], plan["durationSeconds"]) == FullLoss.plan
                and plan["maxGapNs"] == 500_000_000 and item["ramp"][-1]["leased"] == FullLoss.limit
                and item["ramp"][-1]["after"] < plan["afterSeconds"]
                and created+FullLoss.cut <= timing["before"]/1e9 <= timing["after"]/1e9 < created+FullLoss.cut+2
                and 0 <= timing["span"] < 10**9, "inconsistent aborted loss trial")
        leases = item["leases"]
        lost = Counter(a["lost"] for a in leases)
        pools = {p["poolTag"]: p for p in item["pools"]}
        require(len(lost) == 2 and len(pools) == len(item["pools"]) == FullLoss.workers + 1
                and len(leases) == 1000 and all(len({a[k] for a in leases}) == len(leases)
                                                for k in ("first", "task", "number"))
                and all(a["partial"] > 0 and stamp(a["until"]).timestamp() > timing["after"]/1e9 for a in leases)
                and all(n == FullLoss.lost_slots == pools[t]["outstanding"] and pools[t]["expired"] == 0
                        and pools[t]["recorded"] == pools[t]["graded"] for t, n in lost.items()),
                "missing provisional work on stopped pools")
        done = sum(pools[t]["graded"] for t in lost)
        require(done > 0 and item["reason"] == "an interrupted pool had finished or lost a job before shutdown",
                "missing cause of incomplete loss trial")
        print(f"Stopped without replacement. {done} earlier grades on retired pools. No overlap credited.")


def check_starts(file):
    first, second = load(file)
    require(first["corpus"]["digest"] == second["corpus"]["digest"]
            and first["mission"] != second["mission"] and first["plan"]["id"] != second["plan"]["id"],
            "changed diagnostic example")
    for run in (first, second):
        p, source = run["plan"], run["corpus"]
        require(run["owner"] == "alex" and source["jobs"] == p["target"] == 5000
                and source["cases"] == 2097152000 and source["engine"] == "cel-v1"
                and p["durationSeconds"] == 120 and p["afterSeconds"] == 35 and p["maxGapNs"] == 10**9
                and not source.get("retries") and all(d["state"] == "approved" for d in run["decisions"]),
                "different original workload")
    require([d["proposed"] for d in first["decisions"]] == [100, 1000, 5000]
            and first["lastAdmission"]["leased"] == 5000 and sum(first["timeoutCountsByLocalSecond"].values()) == 734
            and first["observedEnd"][0] == "blocked · 5133 tasks · 0 leased · 4354 accepted"
            and first["observedEnd"][1].startswith("Matrix retry allowance reached."), "lost timeout record")
    require([d["proposed"] for d in second["decisions"]] == [100, 1000]
            and len(second["admissionSamples"]) == 2, "wrong admission history")
    for sample in second["admissionSamples"]:
        counts = sample["counts"]
        require(sample["slots"] == counts["leased"] == 1000 and counts["ready"] < 4000
                and sample["tally"]["jobs"] > 0 and sample["state"] == "running",
                "early work cannot count as simultaneous")
    print("Both earlier attempts retained · missing settlements and insufficient backlog")


def check_window_start(results):
    path = results / "policy-window-start.json"
    require(hashlib.sha256(path.read_bytes()).hexdigest() ==
            "7291dfcf20c590deb13e0becc9db07ea3b36ae4ec2f4f26e3dbcf63f1ed1cd7e", "changed window diagnostic")
    item = load(path)
    plan, final = item["plan"], item["last"]
    require(item["pools"] == 20 and item["owner"] == final["owner"] == "alex"
            and plan["target"] == 25000 and plan["afterSeconds"] == 150 and plan["durationSeconds"] == 1800
            and final["id"] == item["mission"] and final["slots"] == 28000 and final["state"] == "blocked"
            and item["corpus"]["digest"] == "073d62b8514198c22c637fe04cbd8944daf47ed301bde01d92c46175c5d3fcde"
            and final["spent"] == final["held"] == 0 and final["counts"]["leased"] == 0
            and final["counts"]["accepted"] == final["tally"]["jobs"] == 6 and final["tally"]["passed"] == 4466097
            and item["firstStops"] == {"the lease renewal timed out": 20}
            and sum(item["turnTimeouts"].values()) == 27805 and sum(item["missedReports"].values()) == 60
            and item["peakReservation"]["leased"] == 27808 and item["ramp"]["leased"] == 0 and "probe" not in item,
            "unexpected window stop")
    require([d["proposed"] for d in item["grants"]] == [100, 1000, 5000, 10000, 25000, 28000] and all(
        d["mission"] == item["mission"] and d["requester"] == "isa-system" and d["responder"] == "alex"
        and d["state"] == "approved" for d in item["grants"]), "missing window scale decision")
    print("Half-hour admission failed after 27,808 reservations. No overlap credited.")

    # A second trial completed admission and collected every peer
    # sample, then lost renewals during settlement. Never infer activity
    # from occupancy, provisional page counts or even passing fragments.
    record = results / "policy-window-return.json"
    require(hashlib.sha256(record.read_bytes()).hexdigest() ==
            "ec843d9203fb960290bb4e08cb344151f72168f056cc28fd8516ce7d0f41853f", "changed return diagnostic")
    retry = load(record)
    p, last = retry["plan"], retry["last"]
    require(retry["mission"] != item["mission"] and retry["corpus"] ==
            dict(item["corpus"], checker="c87dc9b70e9cce003a922a93f8b7d12f699cabce82519e02ea92eb879d9fde03")
            and retry["pools"] == 20 and retry["owner"] == last["owner"] == "alex"
            and retry["mission"] == last["id"] and last["state"] == "blocked"
            and p["target"] == 25000 and p["afterSeconds"] == 150 and p["durationSeconds"] == 1800
            and p["maxGapNs"] == 10**9 and retry["ramp"]["leased"] == last["slots"] == 28000
            and retry["ramp"]["after"] < p["afterSeconds"] and last["spent"] == last["held"] == 0
            and last["counts"] == dict(accepted=10312, ready=19823, leased=0, total=30780)
            and last["tally"] == dict(jobs=10197, passing=10197, cases=7590128295, passed=7590128295)
            and retry["firstStops"] == {"the lease renewal timed out": 20}
            and sum(retry["turnTimeouts"].values()) == 19823 and sum(retry["missedReports"].values()) == 72
            and not check_peer(retry, p), "unexpected settlement diagnostic")
    require([d["proposed"] for d in retry["grants"]] == [100, 1000, 5000, 10000, 25000, 28000] and all(
        d["mission"] == retry["mission"] and d["requester"] == "isa-system" and d["responder"] == "alex"
        and d["state"] == "approved" for d in retry["grants"]), "missing settlement trial scale decision")
    print("Half-hour settlement failed after 10,197 graded jobs. No overlap credited.")


def check_capacity_stops(results):
    attempts = {
        "policy-background": ("b7d1df4b184ed69a1d35aacd16d443bd675ebc503f8135fcd8b7a49ba9c1c42b", 0, 0),
        "policy-reserve-stop": ("ad6737cc0e24fa198e08c587e1096031fc3934262e6684844b2cdf0115a3c209", 25830, 32),
        "policy-admission": ("6ffa41d8d76f320b2d3206a8d9f29b64f953e6514053efb78627f3dbc9ccee33", 227, 24),
        "policy-settlement": ("21ce21070a0e49790643c32b5f666487f36592cc743d9f1e22fd9a1ab921a2cc", 6381, 92),
    }
    linux = {
        "policy-linux-start": ("668867c667faf78003beda39d056770051ac33332722e489b597fac08c7d48c4", 1586, 49,
                                     5000, 750, 127984531, "Matrix retry allowance reached"),
        "policy-linux-queue": ("939560894926d81d9a009260a94b4f57fcf0f52561472d2ba6c9b3883d1a03b9", 543, 21,
                                     5000, 105, 17917835, "the lease renewal timed out"),
        "policy-linux-nice": ("cb73462b2ea7ee0a3ae8d9a4a20a00f796f3c658c4a5346c83bffc87e181b2b3", 190, 9,
                                     5000, 125, 21330753, "the lease renewal timed out"),
        "policy-linux-gates": ("2c9f3b04eaa9369799dd228075b402f63a5408107f7afd89c7b0b217b46fd87a", 18578, 76,
                                     25000, 187, 31910810, "the lease renewal timed out"),
        "policy-linux-sixteen": ("0bc65e090a35cf020e26e12d216c9a67fd95249535eb1d3e43d1711c5a32e539", 72, 36,
                                     25000, 486, 82933972, "the lease renewal timed out"),
        "policy-linux-renewals": ("1d99973f00c4e00d620fd95dacf4a364728092aff4fb2ac45bc14e8296354ab6", 6022, 60,
                                     26000, 448, 76449423, "the lease renewal timed out"),
        "policy-linux-returns": ("68412b68b5989f0ab1bdaaf227b34bc1e79e68e81fdbbef2ebd4776c8140d761", 200, 30,
                                     26000, 5847, 997767362, "the lease renewal timed out"),
    }
    attempts.update({key: row[:3] for key, row in linux.items()})
    distinct = set()
    for name, (digest, deadlines, reports) in attempts.items():
        path = results / (name + ".json")
        require(hashlib.sha256(path.read_bytes()).hexdigest() == digest, "changed diagnostic")
        item = load(path)
        plan, final = item["plan"], item["last"]
        distinct.add(item["mission"])
        require(item["pools"] == {"policy-reserve-stop": 10, "policy-background": 20}.get(name, 20 if name in linux else 50) and item["owner"] == final["owner"] == "alex"
                and plan["target"] == 25000 and plan["afterSeconds"] == 120
                and plan["durationSeconds"] == 60 and item["mission"] == final["id"]
                and item["corpus"]["digest"] == "b3f11afc9a15118d2d15a19435dfec6b8860fc9e2ad8c52e8a78f43c1b964624"
                and sum(item["turnTimeouts"].values()) == deadlines and sum(item["missedReports"].values()) == reports
                and final["spent"] == final["held"] == 0 and final.get("tally", {}).get("jobs", 0) < 27000,
                "unexpected scale diagnostic")
        grants = item["grants"]
        require([d["proposed"] for d in grants] == [100, 1000, 5000, 10000, 25000, 26000][:len(grants)]
                and final["slots"] == grants[-1]["proposed"] and all(
                    d["mission"] == item["mission"] and d["requester"] == "isa-system" and d["responder"] == "alex"
                    and d["state"] == "approved" for d in grants), "missing owner decision")
        if name in linux:
            band, graded, cases, reason = linux[name][3:]
            record = item["placement"]
            layout = dict(control=[0, 1], database=list(range(2, 6)), workers=list(range(6, 14)))
            if name == "policy-linux-sixteen":
                layout = dict(control=[0, 1], database=[2, 3, 4], workers=list(range(5, 16)))
                require(item["firstStops"] == {reason: 19, "the worker could not confirm lease renewal": 1}
                        and "ramp" not in item and final["counts"]["leased"] == 0,
                        "changed sixteen-CPU trial")
            require(record["succeeded"] is False and record["profile"] == "policy-reserve"
                    and record["observedLaunches"] == dict(api=1, peer=1, worker=20)
                    and record["observedPostgres"] == layout["database"] and record["requested"] == layout
                    and final["state"] == "blocked" and final["slots"] == band
                    and final.get("tally", {}).get("jobs", 0) == graded
                    and final.get("tally", {}).get("passed", 0) == cases
                    and reason in final["result"], "changed Linux failure")
            if name == "policy-linux-renewals":
                require(item["peakReservation"]["leased"] == 26000 and item["peakReservation"]["after"] < 120
                        and item["firstStops"] == {reason: 8, "one page reached its six-second checker limit": 12}
                        and not check_peer(item, plan), "changed Linux renewal trial")
            elif name == "policy-linux-returns":
                require(item["peakReservation"]["leased"] == 26000 and item["peakReservation"]["after"] > 120
                        and item["firstStops"] == {reason: 20} and not check_peer(item, plan),
                        "changed Linux completion backlog")
            else:
                require("probe" not in item, "unexpected latency probe")
        elif name == "policy-admission":
            samples = [e for page in item["executorPages"] for e in page]
            require(len({e["poolTag"] for e in samples}) == 50 and sum(e["expired"] for e in samples) == 227
                    and final["state"] == "running" and final["slots"] == 10000
                    and final["tally"]["jobs"] == 2007 and "ramp" not in item,
                    "changed admission failure")
        elif name == "policy-background":
            require(final["slots"] == 10000 and final["state"] == "blocked" and "tally" not in final
                    and final["counts"]["accepted"] == final["counts"]["leased"] == 0
                    and "one page reached its six-second checker limit" in final["result"]
                    and item["firstStops"] == {"authorization was withdrawn": 3,
                                               "one page reached its six-second checker limit": 17}
                    and "probe" not in item and "ramp" not in item, "unexpected scheduling failure")
        elif name == "policy-reserve-stop":
            require(item["peakReservation"]["leased"] == 25832 and final["state"] == "running"
                    and final["slots"] == 26000 and item["ramp"]["leased"] == final["counts"]["leased"] == 8694
                    and final["tally"]["jobs"] == 30 and final["tally"]["passed"] == 5119382
                    and "probe" not in item, "changed interrupted allocation")
        else:
            require(item["ramp"]["leased"] == 25000 and final["state"] == "blocked"
                    and final["tally"]["jobs"] == 17997 and "renewal timed out" in final["result"]
                    and not check_peer(item, plan), "expected incomplete settlement and peer latency miss")
            for series in item["laterLatencies"].values():
                require(len(series) == 160 and all(sum(v[1:5]) == v[5] and min(v) >= 0 for v in series),
                        "changed diagnostic timings")
    require(len(distinct) == len(attempts), "repeated mission")
    print(f"{len(attempts)} scale failures retained. No overlap credited.")


def linux_receipt(directory):
    from policy_cases import PolicyQuick, PolicyTrial, PolicySpread, PolicyCapacity, PolicyReserve, PolicyWindow
    profiles = {"policy-trial": PolicyQuick, "policy-scale": PolicyTrial, "policy-spread": PolicySpread,
                "policy-capacity": PolicyCapacity, "policy-reserve": PolicyReserve, "policy-window": PolicyWindow}
    meta = load(directory / "placement.json")
    require(meta.get("profile") in profiles and meta.get("succeeded") is True,
            "no successful placement to recount")
    profiles[meta["profile"]].review(directory, False)


if __name__ == "__main__":
    import argparse
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--linux", type=Path, help="check a completed linux-capacity evidence directory")
    args = parser.parse_args()
    if args.linux:
        linux_receipt(args.linux)
        raise SystemExit(0)
    check_window_start(Path(__file__).resolve().parents[1] / "docs" / "results")
    check_uniform_gap(Path(__file__).resolve().parents[1] / "docs" / "results")
    check_loss_stops(Path(__file__).resolve().parents[1] / "docs" / "results")
    check_incomplete_returns(Path(__file__).resolve().parents[1] / "docs" / "results")
    check_capacity_stops(Path(__file__).resolve().parents[1] / "docs" / "results")
    check_starts(Path(__file__).resolve().parents[1] / "docs" / "results" / "private-read-attempts.json")
    require(ARCHIVES, "no reference trial")
    for folder, checksum in ARCHIVES.items():
        read_archive(Path(__file__).resolve().parents[1] / "docs" / "results" / folder, checksum)
