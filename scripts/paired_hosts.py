"""Compare synthetic workspaces on two hosts, with no route between their services."""

import argparse
import email.utils
import gzip
import hashlib
import http.client
import json
import os
from pathlib import Path
import platform
import re
import subprocess as sp
import sys
import time
from types import SimpleNamespace

sys.dont_write_bytecode = True

from fleet import require
import peer_cell
from policy_audit import archive, read_archive, check_peer
from recall import stamp


NS = 10**9
# The two clocks are screened independently against HTTP dates, not
# synchronized by this script. Reserve three seconds of margin per host.
MARGIN = 3*NS
ACTIONS = {"reserve": "policy-reserve", "window": "policy-window-large", "choice": "policy-led-window",
           "choice1024": "policy-led-1024", "choice33600": "policy-led-ranges",
           "loss35000": "policy-loss-reserve-window", "loss992": "policy-loss-992",
           "loss30k": "policy-loss-30k-window"}
HEX = r"[0-9a-f]{64}"
LOG_PREFIX = "ENSEMBLE_PEER_SAMPLE "
LIMIT = 128 << 10


def digest(b):
    return hashlib.sha256(b).hexdigest()


def sources():
    files = [Path(p) for p in ("go.mod", "go.sum", "Makefile")]
    files += [Path("scripts") / p for p in (*peer_cell.SCRIPTS, "paired_hosts.py", "led_policy.py", "loss_trial.py",
                                               "selection_trial.py", "selection_receipt.py", "with-device")]
    for root in ("cmd/ensemble", "internal"):
        files.extend(p for p in Path(root).rglob("*") if p.suffix in (".go", ".sql"))
    h = hashlib.sha256()
    for path in sorted(files):
        h.update(f"{path} {digest(path.read_bytes())}\n".encode())
    return h.hexdigest()


def compact(data):
    return json.dumps(data, sort_keys=True, separators=(",", ":"), allow_nan=False)


class ClockUnavailable(RuntimeError):
    """No response or an explicit temporary outage. No clock reading to choose from."""


def utc_check(token=None):
    # Allow one recovery from a connection failure or a gateway outage.
    # Never re-sample a clock that failed the uncertainty or freshness rules.
    try:
        return clock_request(token)
    except ClockUnavailable as exc:
        print(f"Clock sample unavailable ({exc}). One new attempt in 10 s.", file=sys.stderr, flush=True)
        time.sleep(10)
    return clock_request(token)


def clock_request(token=None):
    # No cookies, netrc, redirects or configurable destination.
    headers = {"Cache-Control": "no-cache", "User-Agent": "ensemble-isolation-test"}
    if token is not None:
        headers["Authorization"] = "Bearer " + token
    conn = http.client.HTTPSConnection("api.github.com", timeout=5)
    try:
        conn.connect()
        begin, mono = time.time_ns(), time.monotonic_ns()
        conn.request("HEAD", f"/repos/eoisa/ensemble?check={begin}", headers=headers)
        reply = conn.getresponse()
        end = time.time_ns()
        if reply.status != 200:
            reason = f"HTTP {reply.status}"
            if (reply.status in (403, 429) or reply.getheader("Retry-After") is not None
                    or reply.getheader("X-RateLimit-Remaining", "").strip() == "0"):
                for name in ("X-RateLimit-Remaining", "X-RateLimit-Reset", "Retry-After"):
                    value = reply.getheader(name, "").strip()
                    if re.fullmatch(r"[0-9]{1,12}", value):
                        reason += f" {name}={value}"
                raise RuntimeError(f"No clock sample ({reason}). Check access and GitHub rate limits before rerunning.")
            if reply.status in (502, 503, 504):
                raise ClockUnavailable(reason)
            raise RuntimeError(f"No clock sample ({reason}).")
        require(reply.getheader("Age", "0") == "0", "cached clock response")
        raw = reply.getheader("Date")
        require(raw, "no HTTP Date")
        try:
            sampled = email.utils.parsedate_to_datetime(raw)
        except (ValueError, TypeError, OverflowError) as exc:
            raise RuntimeError("invalid HTTP Date") from exc
        require(sampled.utcoffset() is not None and sampled.utcoffset().total_seconds() == 0, "expected UTC")
        result = dict(begin=begin, mono=mono, end=end, utc=int(sampled.timestamp()))
        screen(result)
        return result
    except (TimeoutError, ConnectionError, http.client.IncompleteRead) as exc:
        raise ClockUnavailable(type(exc).__name__) from exc
    finally:
        conn.close()


def screen(row):
    require(set(row) == {"begin", "mono", "end", "utc"} and all(type(v) is int for v in row.values()),
            "invalid clock sample")
    # HTTP Date has one-second precision. Check the extremes of the
    # possible offset interval, including the full network round trip.
    require(0 < row["mono"] and 0 < row["end"]-row["begin"] <= 2*NS
            and row["utc"]*NS - row["end"] >= -MARGIN
            and (row["utc"]+1)*NS - row["begin"] <= MARGIN, "clock uncertainty or network delay too high")


def clocks(samples, begin, end):
    before, after = samples
    screen(before)
    screen(after)
    require(before["end"] < begin < end < after["begin"] and
            abs(after["mono"] - before["mono"] - (after["begin"] - before["begin"])) <= NS//2,
            "missing clock bracket or inconsistent elapsed time")


def start_slot(slot):
    profile, epoch = peer_cell.pair_slot(slot)
    offset, duration, target, jobs, ticks = peer_cell.PAIR_SPECS[profile]
    return SimpleNamespace(profile=profile, epoch=epoch, offset=offset, duration=duration, target=target,
                           jobs=jobs, ticks=ticks, start=epoch+offset, end=epoch+offset+duration)


def loss_type(profile):
    from loss_trial import ExtendedReserveLoss, ReserveLoss, ThirtyLoss
    return {"loss35000": ReserveLoss, "loss992": ExtendedReserveLoss, "loss30k": ThirtyLoss}[profile]


def primary_parameters(spec):
    if spec.profile in peer_cell.LOSS_PROFILES:
        recovery = loss_type(spec.profile)
        params = recovery.parameters()
        require((spec.target, spec.offset, spec.duration, spec.jobs, spec.ticks) ==
                (*recovery.plan, params["jobs"], params["ticks"]), "different interruption settings")
        return params
    return dict(ticks=spec.ticks, jobs=spec.jobs, pools=20, limit=3600,
                target=spec.target, offset=spec.offset, duration=spec.duration,
                seats=26000 if spec.profile == "reserve" else 28000, led=spec.profile in peer_cell.LED_PROFILES)


def primary(slot, dest):
    spec = start_slot(slot)
    # No HTTP clock calls in the API, worker processes or measured clients.
    # This operator process never reads their keys or handles customer data.
    raw = corpus = None
    clock = utc_check()
    with (dest / "primary.log").open("x") as log:
        with sp.Popen(["make", ACTIONS[spec.profile]], env=dict(os.environ, ENSEMBLE_TRIAL_EPOCH=slot),
                      stdout=sp.PIPE, stderr=sp.STDOUT, text=True) as child:
            for line in child.stdout:
                log.write(line)
                log.flush()
                if result := re.fullmatch(r"Results under (\.local/corpus-[a-zA-Z0-9_-]+)\s*", line):
                    require(corpus is None, "more than one corpus")
                    corpus = Path(result[1])
                if line.startswith("ENSEMBLE_WINDOW "):
                    require(raw is None, "more than one launch")
                    raw = peer_cell.read_plan(line[len("ENSEMBLE_WINDOW "):])
                print(line.rstrip(), flush=True)
        require(not child.returncode and raw and corpus, "primary did not finish and replay")
    # Keep successful primary evidence even if the second host missed or
    # a post-run clock check cannot be obtained.
    os.environ["PATH"] = str(Path(".local/bin").resolve()) + ":" + os.environ["PATH"]
    archive(corpus, dest / "trial", primary_parameters(spec))
    return dict(slot=slot, issued=raw, system=platform.system(), machine=platform.machine(),
                binarySHA256=digest(Path(".local/bin/ensemble").read_bytes()), clocks=[clock, utc_check()])


def peer_work(slot, dest):
    args = SimpleNamespace(out=dest / "cell", binary=Path(".local/bin/ensemble"), cpus=None)
    return peer_cell.exercise(args, slot=slot)


def observe(slot, dest):
    clock = utc_check()
    data = peer_work(slot, dest)
    data["clocks"] = [clock, utc_check()]
    return data


def job_observation(stage, slot, dest):
    """Run the two clock steps apart from the synthetic service and log exporter."""
    spec = start_slot(slot)
    if stage in ("before", "measure"):
        require(10 < spec.epoch-time.time() <= 900, "choose a start within 15 minutes")
    require(os.environ.get("GITHUB_ACTIONS") == "true"
            and os.environ.get("GITHUB_REPOSITORY") == "eoisa/ensemble"
            and os.environ.get("GITHUB_REF") == "refs/heads/main"
            and os.environ.get("GITHUB_EVENT_NAME") == "workflow_dispatch", "expected the manual main workflow")
    token = os.environ.pop("ENSEMBLE_CLOCK_TOKEN", None)
    if stage == "before":
        dest.mkdir(mode=0o700, parents=True)
    source = sources()

    def save(name, value):
        with (dest / (name + ".json")).open("x") as f:
            print(compact(dict(slot=slot, source=source, value=value)), file=f)

    def read(name):
        record = json.loads((dest / (name + ".json")).read_bytes())
        keys(record, "slot source value")
        require(record["slot"] == slot and record["source"] == source, "observation slot or source changed")
        return record["value"]

    if stage in ("before", "after"):
        # The token is only available to these two steps, each making
        # a fixed HTTPS request. Never pass it to the measured process.
        require(isinstance(token, str) and re.fullmatch(r"[!-~]{1,4096}", token), "missing job token")
        save(stage, utc_check(token))
        return
    require(token is None and "GITHUB_TOKEN" not in os.environ and "GH_TOKEN" not in os.environ,
            "keep job tokens out of the measured service and log exporter")
    first = read("before")
    screen(first)
    if stage == "measure":
        raw = peer_work(slot, dest)
        require(source == sources(), "source changed during measurement")
        save(stage, raw)
        return
    require(stage == "export", "unknown job stage")
    data = read("measure")
    require(data.get("slot") == slot and "clocks" not in data and "sourceSHA256" not in data,
            "unexpected observation")
    data.update(clocks=[first, read("after")], sourceSHA256=source)
    checked_peer(data)
    log_evidence(data)


def keys(obj, names):
    require(type(obj) is dict and set(obj) == set(names.split()), "unexpected observation fields")


def checked_peer(peer):
    # This allowlist is also the boundary for the optional test log export.
    keys(peer, "slot system machine layout binarySHA256 sourceSHA256 clocks baseline probe")
    spec = start_slot(peer["slot"])
    require(peer["layout"] == "separate-service-and-database" and
            peer["system"] in ("Darwin", "Linux") and peer["machine"] in ("arm64", "aarch64", "x86_64") and
            all(re.fullmatch(HEX, peer[k]) for k in ("binarySHA256", "sourceSHA256")), "wrong observer")
    probe = peer["probe"]
    offsets = (600, 1200, 1740) if spec.duration == 1800 else ()
    keys(probe, "active stop later" if offsets else "active stop")
    require(len(probe.get("later", [])) == len(offsets), "incomplete observations")
    base = peer["baseline"]
    rows = (base, probe["active"], *probe.get("later", []))
    for row in rows:
        keys(row, "mission startedNs endedNs samplesNs p95Ns")
        values = row["samplesNs"]
        require(re.fullmatch(r"mission_[a-z0-9]{26}", row["mission"]) and row["mission"] == base["mission"]
                and type(values) is list and len(values) == 1000 and
                all(type(ns) is int and ns > 0 for ns in values + [row["startedNs"], row["endedNs"], row["p95Ns"]])
                and sorted(values)[949] == row["p95Ns"] and sum(values) <= row["endedNs"]-row["startedNs"],
                "invalid latency series")
    keys(probe["stop"], "requestNs firstSeen receipt")
    require(type(probe["stop"]["requestNs"]) is int and probe["stop"]["requestNs"] > 0
            and probe["stop"]["firstSeen"] == 0, "invalid stop sample")
    receipt = probe["stop"]["receipt"]
    keys(receipt, "actor assigned atRisk earlierMissing fencedAt generation lastReturn lockedAt maximum "
         "mission returned revision startedAt state unknownBills unknownEffects work")
    keys(receipt["work"], "items revision")
    item, = receipt["work"]["items"]
    keys(item, "attempt bill returnedAt task")
    require(re.fullmatch(r"mission_[a-z0-9]{26}", receipt["mission"]) and
            re.fullmatch(r"attempt_[a-z0-9]{26}", item["attempt"]) and
            re.fullmatch(r"task_[a-z0-9]{26}", item["task"]) and
            receipt["actor"] == "alex" and receipt["mission"] != base["mission"]
            and receipt["generation"] == 2 and receipt["revision"] == receipt["work"]["revision"] == 1
            and receipt["assigned"] == receipt["returned"] == 1
            and receipt["state"] == "paused" and item["bill"] == "settled"
            and all(receipt[k] == 0 for k in ("atRisk", "earlierMissing", "unknownBills", "unknownEffects", "maximum")),
            "unexpected stop scope or unresolved activity")
    timestamps = [receipt[k] for k in ("startedAt", "lockedAt", "fencedAt", "lastReturn")]
    require(item["returnedAt"] == timestamps[-1] and
            all(re.fullmatch(r"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d{1,9})?(?:Z|[-+]\d\d:\d\d)", s)
                for s in timestamps), "unexpected timestamps")
    began, locked, fenced, returned = (round(stamp(t).timestamp()*NS) for t in timestamps)
    planned = (spec.start + peer_cell.first_probe(spec.profile))*NS
    require(base["endedNs"] <= (spec.epoch-10)*NS and
            planned <= began <= planned + 5*NS and began <= locked <= fenced <= returned <= rows[1]["startedNs"],
            "pause or baseline outside the declared timing")
    for row, offset in zip(rows[2:], offsets):
        scheduled = (spec.start + peer_cell.PAIR_DELAY + offset)*NS
        require(scheduled <= row["startedNs"] <= scheduled + 5*NS, "mistimed measurement")
    clocks(peer["clocks"], base["startedNs"], rows[-1]["endedNs"])
    return began, rows[-1]["endedNs"]


def overlap_loss(recovery, peer, created, profile):
    """Bound the remote interval by the actual two exits and earliest lost lease."""
    protocol = loss_type(profile)
    timing, leases = recovery["timing"], recovery["leases"]
    require(len(leases) == protocol.lost_slots*2 and
            created + protocol.cut <= timing["before"]/NS <= timing["after"]/NS <
            timing["before"]/NS + 2, "wrong interrupted grants or time")
    first = min(stamp(job["until"]).timestamp() for job in leases)
    require(timing["after"]/NS < first, "first lease did not survive the interruption")
    stop = peer["probe"]["stop"]["receipt"]
    began, returned = (stamp(stop[field]).timestamp() for field in ("startedAt", "lastReturn"))
    return (began > (timing["after"] + 2*MARGIN)/NS and
            returned + 2*MARGIN/NS < first)


def compare(main, peer, archive):
    keys(main, "slot issued sourceSHA256 system machine binarySHA256 clocks")
    spec = start_slot(main["slot"])
    require(peer["slot"] == main["slot"] and main["sourceSHA256"] == peer["sourceSHA256"]
            and re.fullmatch(HEX, main["binarySHA256"]), "different build sources or planned start")
    pause, last = checked_peer(peer)
    created, opening = peer_cell.validate(main["issued"])
    plan = main["issued"]["measurement"]
    require(spec.epoch <= created <= spec.epoch+4 and
            (plan["target"], plan["durationSeconds"], plan["afterSeconds"]) ==
            (spec.target, spec.duration, spec.offset), "primary missed its launch slot")
    clocks(main["clocks"], round(created*NS), round((opening+spec.duration)*NS))
    require(peer["baseline"]["endedNs"] + 2*MARGIN < created*NS and
            pause - 2*MARGIN > opening*NS and last + 2*MARGIN < (opening+spec.duration)*NS,
            "clock margins leave an unproven overlap")
    led = spec.profile in peer_cell.LED_PROFILES
    require(led == ("selection" in archive["measurements"]) == archive.get("parameters", {}).get("led", False),
            "different primary selection profile")
    summary = archive["measurements"]["planned"]["summary"]
    window = summary["window"]
    actual = peer_cell.select(dict(id=window["mission"], measurement=window["plan"]))
    terminal = archive["measurements"]["terminal"]
    require(actual == main["issued"] and window["maxGapNs"] == 500_000_000 and
            window["principal"] == "alex" and window["tenant"] == "evaluation-northstar" and
            window["workspace"] == "product" and window["durationNs"] == spec.duration*NS and
            window["target"] == spec.target and
            window["final"] == dict(jobs=spec.jobs, passing=spec.jobs, cases=64*spec.ticks**3, passed=64*spec.ticks**3) and
            terminal["phase"] == "compared" and terminal["unfinished"] == {} and
            terminal["jobs"] == terminal["comparedJobs"] == spec.jobs and
            terminal["cases"] == terminal["comparedCases"] == 64*spec.ticks**3, "different primary or incomplete replay")
    shared = check_peer(archive["measurements"], window["plan"])
    separate = check_peer(peer, window["plan"])
    load_ok = summary["minimumActive"] >= spec.target and summary["belowTargetNs"] == 0
    outcome = dict(active=load_ok, shared=shared, separate=separate)
    recovery = archive["measurements"].get("recovery")
    require((spec.profile in peer_cell.LOSS_PROFILES) == (recovery is not None), "different recovery profile")
    if recovery is not None:
        require(archive["parameters"] == primary_parameters(spec), "different worker loss limits")
        # Score the remote stop separately. An otherwise fast reply might
        # have missed the short interval before the first interrupted expiry.
        outcome["duringLoss"] = overlap_loss(recovery, peer, created, spec.profile)
    return outcome

def log_evidence(peer):
    # Plain, human-readable JSON with no general directory or log upload.
    checked_peer(peer)
    data = compact(peer)
    require(len(data) <= LIMIT, "oversize observation")
    prefix = LOG_PREFIX + digest(data.encode()) + " "
    for i in range(0, len(data), 1024):
        print(prefix + str(i) + " " + data[i:i+1024])


def read_evidence(lines):
    chunks = []
    checksum = None
    size = 0
    for line in lines:
        if LOG_PREFIX not in line:
            continue
        tag, offset, part = line.partition(LOG_PREFIX)[2].rstrip("\r\n").split(" ", 2)
        require(re.fullmatch(HEX, tag) and tag == (checksum or tag)
                and offset == str(size) and 0 < len(part) <= 1024 and size + len(part) <= LIMIT,
                "invalid, missing or duplicate chunk")
        checksum = tag
        chunks.append(part)
        size += len(part)
    data = "".join(chunks)
    require(checksum and digest(data.encode()) == checksum, "changed or incomplete observation")
    peer = json.loads(data)
    require(compact(peer) == data, "expected canonical receipt")
    checked_peer(peer)
    return peer


def combine(path, main, peer, trial):
    require(not path.exists(), "choose a new path")
    data = trial.read_bytes()
    outcome = compare(main, peer, json.loads(data))
    bundle = dict(primary=main, peer=peer, results=outcome, primaryReceiptSHA256=digest(data))
    binary = gzip.compress((compact(bundle)+"\n").encode(), mtime=0)
    with path.open("xb") as file:
        file.write(binary)
    print(f"Primary coverage {outcome['active']} · shared API {outcome['shared']} · separate API {outcome['separate']}")
    if "duringLoss" in outcome:
        print(f"Remote stop entirely between process loss and first expiry · {outcome['duringLoss']}")
    print(f"SHA256 {digest(binary)}")
    print("Check the full primary trace separately with make policy-audit.")


def verify(packed, receipt):
    with gzip.open(packed, "rb") as file:
        data = file.read(2*LIMIT)
        require(not file.read(1), "oversize record")
    record = json.loads(data)
    trial = receipt.read_bytes()
    require(digest(trial) == record["primaryReceiptSHA256"] and
            compare(record["primary"], record["peer"], json.loads(trial)) == record["results"],
            "primary archive mismatch or different result")
    return record["results"]


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    modes = parser.add_subparsers(dest="action", required=True)
    for action in ("primary", "observe"):
        mode = modes.add_parser(action)
        mode.add_argument("slot", help="PROFILE/UTC_SECONDS with profile reserve, window, choice, choice1024, choice33600, loss35000, loss992 or loss30k")
        mode.add_argument("out", type=Path)
        mode.add_argument("--github-clock", required=True, action="store_true",
                          help="compare host time against two public api.github.com HTTP Date headers")
        if action == "observe":
            mode.add_argument("--export-log", action="store_true", help="print the synthetic timing series")
    job = modes.add_parser("job-observe", help="split a manual GitHub Actions observation across four steps")
    job.add_argument("stage", choices=("before", "measure", "after", "export"))
    job.add_argument("slot")
    job.add_argument("out", type=Path)
    unpack = modes.add_parser("extract")
    unpack.add_argument("out", type=Path)
    pack = modes.add_parser("combine")
    for arg in ("main", "peer", "trial", "out"):
        pack.add_argument(arg, type=Path)
    check = modes.add_parser("verify")
    check.add_argument("bundle", type=Path)
    check.add_argument("trial", type=Path)

    args = parser.parse_args()
    if args.action == "job-observe":
        return job_observation(args.stage, args.slot, args.out)
    if args.action == "combine":
        combine(args.out, json.loads(args.main.read_bytes()), json.loads(args.peer.read_bytes()), args.trial)
        return
    if args.action == "verify":
        outcome = verify(args.bundle, args.trial)
        read_archive(args.trial.parent, digest(args.trial.read_bytes()))
        print(compact(outcome))
        return
    if args.action == "extract":
        raw = read_evidence(sys.stdin)
        with args.out.open("x") as f:
            print(compact(raw), file=f)
        return

    spec = start_slot(args.slot)
    require(10 < spec.epoch-time.time() <= 900, "choose a start within 15 minutes")
    source = sources()
    args.out.mkdir(mode=0o700, parents=True)
    peer = args.action == "observe"
    result = (observe if peer else primary)(args.slot, args.out)
    require(source == sources(), "source changed during measurement")
    result["sourceSHA256"] = source
    output = args.out / ("peer.json" if peer else "primary.json")
    with output.open("x") as file:
        print(compact(result), file=file)
    if peer:
        checked_peer(result)
        if args.export_log:
            log_evidence(result)
    print(f"{args.action} observation complete. Match both records and the primary trial before drawing conclusions.")


if __name__ == "__main__":
    main()
