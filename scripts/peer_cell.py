"""Time a separate Juniper API and database against a synthetic policy trial."""

import argparse
import gzip
import hashlib
import json
import os
from pathlib import Path
import platform
import re
import shutil
import stat
import subprocess as sp
import sys
import tempfile
import time

sys.dont_write_bytecode = True

from fleet import require
from policy_audit import check_peer
from policy_cases import PolicyCapacity
from recall import stamp


# Wall times cross this boundary, so the two systems must have synchronized clocks.
# No address, executable, path, user name or workload passes through the signal.
FIELDS = ("id", "created", "generation", "revision", "target", "afterSeconds", "durationSeconds")
WINDOWS = {(2100, 30, 45), (25000, 120, 60), (25000, 150, 1800)}
SCRIPTS = ("db", "scale", "corpus", "matrix.py", "resilience.py", "recall.py",
           "policy_cases.py", "policy_audit.py", "fleet.py", "peer_cell.py")


def select(first):
    return dict(id=first["id"], measurement={k: first["measurement"][k] for k in FIELDS})


def validate(first):
    require(set(first) == {"id", "measurement"} and re.fullmatch(r"mission_[a-z0-9]{26}", first["id"]),
            "expected one synthetic mission")
    plan = first["measurement"]
    require(set(plan) == set(FIELDS) and re.fullmatch("[0-9a-f]{64}", plan["id"])
            and re.fullmatch(r"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d{1,9})?Z", plan["created"])
            and all(type(plan[k]) is int for k in FIELDS[2:])
            and plan["revision"] == plan["generation"] == 1
            and (plan["target"], plan["afterSeconds"], plan["durationSeconds"]) in WINDOWS,
            "unexpected policy measurement")
    created = stamp(plan["created"]).timestamp()
    return created, created + plan["afterSeconds"]


def read_plan(raw):
    def unique(pairs):
        values = dict(pairs)
        require(len(values) == len(pairs), "duplicate schedule key")
        return values

    first = json.loads(raw, object_pairs_hook=unique)
    validate(first)
    return first


# Two independently deployed cells can share a planned UTC second
# without opening a network path between their APIs, workers or databases.
# The planned second cannot substitute for an issued mission or its trace.
PAIR_DELAY = 15
PAIR_SPECS = {
    # seconds from issue, window, slots busy, total assignments, input grid
    "reserve": (120, 60, 25000, 27000, 416),
    "window": (150, 1800, 25000, 30000, 912),
    "choice": (150, 1800, 25000, 30000, 912),
    "choice1024": (150, 1800, 25000, 30000, 1024),
    "choice33600": (150, 1800, 25000, 33600, 912),
    "loss35000": (150, 1800, 25000, 35000, 912),
    "loss992": (150, 1800, 25000, 35000, 992),
    "loss30k": (150, 1800, 25000, 35000, 992),
}
LOSS_PROFILES = ("loss35000", "loss992", "loss30k")
LED_PROFILES = ("choice", "choice1024", "choice33600", *LOSS_PROFILES)


def first_probe(profile):
    # The recovery trial interrupts two workers at +300s. Try a stop
    # at +312s, with separate margins on both sides. Later observations
    # stay on the original schedule to remain inside the half hour.
    return 162 if profile in LOSS_PROFILES else PAIR_DELAY


def pair_slot(raw):
    profile, _, when = raw.partition("/")
    require(profile in PAIR_SPECS and re.fullmatch(r"[1-9][0-9]{9}", when), "invalid split-host schedule")
    return profile, int(when)


def align_primary(raw, manifest, target, offset, duration, *, led=False, seats=None):
    profile, when = pair_slot(raw)
    if seats is not None or profile == "loss30k":
        expected = 30000 if profile == "loss30k" else 26000 if profile == "reserve" else 28000
        require(seats == expected, "different primary slot count")
    require(led == (profile in LED_PROFILES), "different route to the evaluation")
    after, seconds, count, jobs, ticks = PAIR_SPECS[profile]
    require((offset, duration, target) == (after, seconds, count) and
            manifest["engine"] == "cel-v1" and manifest["cases"] == 64*ticks**3 and
            manifest["jobs"] == jobs, "different primary profile")
    delay = when - time.time()
    require(0 < delay <= 900, "missed primary start or start too far away")
    print(f"Primary baseline complete · issue in {delay:.1f} s", flush=True)
    time.sleep(delay)
    require(0 <= time.time()-when <= 2, "missed primary start")


def observe(log, baseline_ns):
    deadline = time.monotonic() + 900
    while time.monotonic() < deadline:
        try:
            fd = os.open(log, os.O_RDONLY | os.O_NONBLOCK | os.O_NOFOLLOW)
        except FileNotFoundError:
            time.sleep(.25)
            continue
        with os.fdopen(fd, "rb") as stream:
            require(stat.S_ISREG(os.fstat(fd).st_mode), "expected a regular trial log")
            raw = stream.read((1 << 20) + 1)
        require(len(raw) <= 1 << 20, "expected a fresh trial log")
        lines = [s for s in raw.split(b"\n")[:-1] if s.startswith(b"ENSEMBLE_WINDOW ")]
        if not lines:
            time.sleep(.25)
            continue
        require(len(lines) == 1 and len(lines[0]) < 1024, "ambiguous measurement")
        first = read_plan(lines[0][len(b"ENSEMBLE_WINDOW "):])
        created, start = validate(first)
        now = time.time_ns()
        require(baseline_ns < created * 1e9 <= now < start * 1e9, "old or late signal, check clocks")
        return {"primary": first, "observedNs": now}
    raise RuntimeError("no synthetic policy plan arrived in 15 minutes")


def cpu_list(spec):
    if not re.fullmatch(r"[0-9]{1,5}(?:,[0-9]{1,5}){0,255}", spec):
        raise ValueError("use comma-separated CPU numbers such as 14,15")
    cpus = list(map(int, spec.split(",")))
    if len(cpus) != len(set(cpus)):
        raise ValueError("repeated CPU")
    return sorted(cpus)


def affinities(directory, api_pid, worker_pid):
    pg = int((directory / "postgres/postmaster.pid").read_text().splitlines()[0])
    pids = dict(postmaster=pg, api=api_pid, worker=worker_pid, observer=os.getpid())
    return {role: sorted(os.sched_getaffinity(pid)) for role, pid in pids.items()}


def verify_pin(pin, primary=None):
    cpus = pin["requested"]
    require(isinstance(cpus, list) and 1 <= len(cpus) <= 256
            and all(type(n) is int and 0 <= n < 100000 for n in cpus)
            and cpus == sorted(set(cpus)), "invalid processor list")
    expected = dict.fromkeys(("observer", "postmaster", "api", "worker"), cpus)
    require(pin["before"] == pin["after"] == expected, "peer processor assignment changed")
    if primary is not None:
        groups = primary["requested"]
        require(set(groups) == {"control", "database", "workers"}
                and all(set(cpus).isdisjoint(mask) for mask in groups.values()),
                "primary and separate peer CPUs overlap")
    print(f"Peer · postmaster, API, worker and observer on Linux CPUs {cpus}")


class Peer(PolicyCapacity):
    # Fleet starts Juniper first. Zero additional launch requests means the
    # primary workload has no credentials, worker or storage in this cluster.
    workers = 0

    def observe_peer(self, run, save, server_pid):
        requested = os.environ.get("ENSEMBLE_PEER_PIN")
        if requested:
            worker_pid = self.processes[self.other].pid
            pin = dict(requested=cpu_list(requested),
                       before=affinities(self.out.parent, server_pid, worker_pid))
        self.baseline(run, save)
        if raw := os.environ.get("ENSEMBLE_COMPARISON_SLOT"):
            profile, when = pair_slot(raw)
            after, duration, *_ = PAIR_SPECS[profile]
            require(10 <= when-time.time() <= 900, "missed independent baseline")
            save("signal.json", {"slot": raw})
            start = when + after + PAIR_DELAY
            initial = when + after + first_probe(profile)
            print(f"Peer baseline complete · observing {profile} at {initial}", flush=True)
            self.interrupt_peer(run, save, initial)
        else:
            print("Peer ready · start the policy trial now", flush=True)
            signal = observe(os.environ["ENSEMBLE_PEER_SCHEDULE"], self.before["endedNs"])
            first = signal["primary"]
            save("signal.json", signal)
            plan = first["measurement"]
            duration = plan["durationSeconds"]
            _, start = validate(first)
            print(f"Separate peer · received {plan['id']} before the window", flush=True)
            self.recover(run, first, save, False, time.monotonic())
        if duration == 1800:
            probe = json.loads((self.out / "peer.json").read_bytes())
            probe["later"] = []
            for offset in (600, 1200, 1740):
                time.sleep(max(0, start+offset-time.time()))
                probe["later"].append(self.read_probes(self.before["mission"]))
                save("peer.json", probe)
        if requested:
            pin["after"] = affinities(self.out.parent, server_pid, worker_pid)
            verify_pin(pin)
            save("affinity.json", pin)
        return lambda: print("Peer credentials removed before collection", flush=True)


def audit(data, issued=None):
    first = data["primary"]
    created, at = validate(first)
    require(data["baseline"]["endedNs"] < created * 1e9 <= data["observedNs"] < at * 1e9
            and data["probe"]["stop"]["receipt"]["mission"] != first["id"]
            and data["baseline"]["mission"] != first["id"]
            and re.fullmatch("[a-f0-9]{64}", data["binarySHA256"])
            and data["layout"] == "separate-service-and-database", "wrong peer or schedule")
    if issued:
        require(first == select(issued), "primary did not run this plan")
    if "affinity" in data:
        require(data["system"] == "Linux", "unexpected peer platform")
        verify_pin(data["affinity"])
    return check_peer(data, first["measurement"])


def exercise(args, *, slot=None):
    os.umask(0o077)
    source = Path(__file__).resolve().parent
    if slot is None:
        log = args.watch.absolute()
        require(not log.exists() and not log.is_symlink(), "choose the path of a fresh trial log")
    else:
        pair_slot(slot)
        log = "fixed"
    out = args.out.absolute()
    out.mkdir(mode=0o700)
    with tempfile.TemporaryDirectory(prefix="ensemble-peer-", dir="/tmp") as tmp:
        work = Path(tmp).resolve()
        (work / "scripts").mkdir()
        (work / "bin").mkdir()
        (work / "home").mkdir()
        for file in SCRIPTS:
            shutil.copy2(source / file, work / "scripts" / file)
        binary = work / "bin" / "ensemble"
        shutil.copyfile(args.binary, binary)
        binary.chmod(0o700)
        digest = hashlib.sha256(binary.read_bytes()).hexdigest()
        env = dict(PATH=str(work / "bin")+":"+os.environ["PATH"], HOME=str(work / "home"),
                   ENSEMBLE_PEER_SCHEDULE=str(log), LC_ALL="C")
        if slot is not None:
            env["ENSEMBLE_COMPARISON_SLOT"] = slot
        prefix = []
        if args.cpus:
            require(sys.platform == "linux" and set(args.cpus) <= os.sched_getaffinity(0),
                    "choose available Linux CPUs")
            env["ENSEMBLE_PEER_PIN"] = ",".join(map(str, args.cpus))
            prefix = ["taskset", "-c", env["ENSEMBLE_PEER_PIN"]]
        try:
            sp.run(prefix + ["scripts/scale", "corpus", "--policy-peer"], cwd=work, env=env, check=True)
        finally:
            sp.run(["scripts/db", "stop"], cwd=work, env=env, check=True)
        directory, = (work / ".local").glob("corpus-*")
        def load(file):
            return json.loads((directory / (file+".json")).read_bytes())
        data = dict(load("signal"), baseline=load("baseline"), probe=load("peer"),
                    layout="separate-service-and-database", machine=platform.machine(),
                    system=platform.system(), binarySHA256=digest)
        if args.cpus:
            data["affinity"] = load("affinity")
            require(data["affinity"]["requested"] == args.cpus, "wrong peer CPU request")
        if slot is not None:
            require(data["slot"] == slot, "different observation slot")
            return data
        audit(data)
        dest = out / "peer.json"
        dest.write_text(json.dumps(data, sort_keys=True, separators=(",", ":"))+"\n")
        print(f"Retained the peer timing evidence at {dest}")
        print("Require matching primary evidence before interpreting the comparison.")


def compare_stop(pair):
    from policy_stop import OriginalStop, PolicyStop, audit as audit_stop, check_one_prior_grade
    shared = pair["shared"]
    if pair.get("counterexample"):
        require(pair["counterexample"] == "one-prior-grade", "unknown negative control")
        check_one_prior_grade(shared)
    else:
        audit_stop(shared, OriginalStop if shared["corpus"]["cases"] == 64*288**3 else PolicyStop)
    issued = dict(id=shared["mission"], measurement=shared["plan"])
    audit(pair["separate"], issued)
    if "affinity" in pair["separate"]:
        require("placement" in shared and "candidate" not in pair, "expected one pinned peer")
        verify_pin(pair["separate"]["affinity"], shared["placement"])
    if "candidate" in pair:
        old, new = pair["separate"], pair["candidate"]
        require("affinity" not in new, "use matched peer settings")
        audit(new, issued)
        a, b = old["probe"]["active"], new["probe"]["active"]
        require(old["binarySHA256"] != new["binarySHA256"] and a["mission"] != b["mission"]
                and max(a["startedNs"], b["startedNs"]) < min(a["endedNs"], b["endedNs"]),
                "missing independent overlapping comparison")


def save_pair(args):
    from policy_stop import read_session
    pair = dict(shared=read_session(args.primary), separate=json.loads(args.peer.read_bytes()))
    if args.one_prior_grade:
        pair["counterexample"] = "one-prior-grade"
    if args.candidate:
        pair["candidate"] = json.loads(args.candidate.read_bytes())
    compare_stop(pair)
    body = (json.dumps(pair, separators=(",", ":"), sort_keys=True) + "\n").encode()
    with args.output.open("xb") as f:
        f.write(gzip.compress(body, mtime=0))
    print("Pair SHA256", hashlib.sha256(body).hexdigest())


PAIRS = {
    "policy-peer-pinned.json.gz": "43aed848698a3df2e942b15db4f72484067214710a78fedb4f86016cf9ba73d8",
    "policy-peer-view-5.json.gz": "69eb1d415aaf6f5f417d0388f654a663a3276d09e5925662a2a33070b2defce0",
    "policy-peer-view-4.json.gz": "7bb3144380463b4c519e2a0db4225177fa29e2215a1bc85fe219791b46f19f11",
    "policy-peer-view-3.json.gz": "a5967712a51fdd5222e92690fce917103e94742fa640888391e42e4dd352f142",
    "policy-peer-view-2.json.gz": "fa1c970e167ed335ce7ccb070e4bb9a193267e4a3a36a562dbc9eb1da7e47205",
    "policy-peer-view-1.json.gz": "29ada22c326d0ffdf468b9eea9c4101d908f5cdbf1d2edf77bf42d06d50bc5cf",
    "policy-peer-guest.json.gz": "27bea9ebd40bc9104567b4b5c34f58161336cf18e29c8b2836f4808b641b9578",
    "policy-peer-native.json.gz": "db772749dd2e5ace3d9402fb9dc79cfe1469f6e968b7ba4f413d20e993180ac6",
}


def check_pairs():
    require(PAIRS, "no reference comparisons")
    for filename, checksum in PAIRS.items():
        path = Path(__file__).resolve().parents[1] / "docs" / "results" / filename
        with gzip.open(path, "rb") as f:
            body = f.read(4 << 20)
            require(not f.read(1) and hashlib.sha256(body).hexdigest() == checksum,
                    "changed peer comparison")
        compare_stop(json.loads(body))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    modes = parser.add_subparsers(dest="action", required=True)
    run = modes.add_parser("run")
    run.add_argument("--binary", type=Path, default=Path(".local/bin/ensemble"))
    run.add_argument("--watch", type=Path, required=True)
    run.add_argument("--cpus", type=cpu_list, help="pin the observer and its services on Linux, e.g. 14,15")
    run.add_argument("--out", type=Path, required=True)
    check = modes.add_parser("check")
    check.add_argument("receipt", type=Path)
    check.add_argument("issued", type=Path)
    pack = modes.add_parser("record-stop")
    pack.add_argument("primary", type=Path)
    pack.add_argument("peer", type=Path)
    pack.add_argument("output", type=Path)
    pack.add_argument("--candidate", type=Path)
    pack.add_argument("--one-prior-grade", action="store_true")
    modes.add_parser("reference")
    args = parser.parse_args()
    if args.action == "run":
        exercise(args)
    elif args.action == "record-stop":
        save_pair(args)
    elif args.action == "reference":
        check_pairs()
    else:
        audit(json.loads(args.receipt.read_bytes()), json.loads(args.issued.read_bytes()))


if __name__ == "__main__":
    main()
