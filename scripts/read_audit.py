"""Reproduce the read-trial decision without a live service or model accounts."""
from calendar import timegm
from datetime import datetime
import gzip
from hashlib import sha256
import json
import os
from pathlib import Path
import re
import subprocess as sp
import tempfile

from fleet import require
from policy_audit import analyze

SECOND = 10**9
ARCHIVES = {
    # SHA-256, minimum active, quiet and busy p95 in nanoseconds.
    "loaded": ("502fba38851674f5628ea47d501fd3111abb4578bd3ae5eb751020c2d77f0711", 320, 35100542, 51348041),
}
NAMES = {"planned.json", "planned.ndjson", "replayed.json", "quiet.json", "busy.json",
         "comparison.json", "matrix.ndjson"}


def ns(raw):
    parts = re.fullmatch(r"(.{19})(?:\.([0-9]{1,9}))?Z", raw)
    require(parts, "expect UTC timestamps")
    when = datetime.strptime(parts[1], "%Y-%m-%dT%H:%M:%S")
    return timegm(when.timetuple()) * SECOND + int((parts[2] or "").ljust(9, "0"))


def percentile(sample):
    values = sample["samplesNs"]
    require(sample["protocol"] == "isa.responsiveness.v1" and len(values) == 1000 and
            all(type(n) is int and 0 < n <= 5*SECOND for n in values) and
            re.fullmatch(r"[a-f0-9]{64}", sample["subjectSHA256"]), "different read protocol")
    require(sum(values) + 999*50_000_000 <= sample["elapsedNs"] <= 180*SECOND and
            abs(ns(sample["ended"]) - ns(sample["started"]) - sample["elapsedNs"]) <= SECOND//4,
            "inconsistent read duration")
    require(sample["p95Ns"] == sorted(values)[949], "different p95")
    return sample["p95Ns"]


def audit(name, folder):
    digest, minimum, before, during = ARCHIVES[name]
    data = Path(f"docs/results/read-trial-{name}.json.gz").read_bytes()
    require(sha256(data).hexdigest() == digest, "different trial")
    files = json.loads(gzip.decompress(data))
    require(files.keys() == NAMES, "unexpected input file")
    for n in NAMES:
        with (folder / n).open("x") as f:
            f.write(files[n])
    planned = json.loads(files["planned.json"])
    summary = planned["summary"]
    rows = [json.loads(row) for row in files["planned.ndjson"].splitlines()]
    header = rows.pop(0)
    plan = header["plan"]
    require((plan["afterSeconds"], plan["durationSeconds"], plan["target"], header["maxGapNs"]) ==
            (15, 120, 240, 500_000_000) and header["corpus"]["jobs"] == 400 and
            header["final"] == dict(jobs=400, passing=400, cases=719323136, passed=719323136),
            "different worker plan")
    analyze(header, rows, planned, folder, folder / "matrix.ndjson", "planned")
    previous = json.loads(files["replayed.json"])
    require(previous["source"] == "replayed_grades_unverified_timing" and previous["result"] == summary
            and summary["minimumActive"] == minimum, "different historical replay or overlap")

    quiet, busy = [json.loads(files[n + ".json"]) for n in ("quiet", "busy")]
    require(quiet["subjectSHA256"] == busy["subjectSHA256"] and
            (percentile(quiet), percentile(busy)) == (before, during), "different subject or samples")
    created = ns(plan["created"])
    start = created + 15*SECOND
    left, right = ns(busy["started"]) - 6*SECOND, ns(busy["ended"]) + 6*SECOND
    require(ns(quiet["ended"]) <= created - 6*SECOND and start <= left < right <= start + 120*SECOND,
            "samples outside target window")
    lower = (left - start) // SECOND
    upper = (right - start + SECOND - 1) // SECOND
    absolute, relative = during <= SECOND//10, during*5 <= before*6
    latency = dict(subjectSHA256=quiet["subjectSHA256"], quietP95Ns=before,
                   busyP95Ns=during, p95Ratio=during/before, within100ms=absolute,
                   within20Percent=relative, meetsLatencyTargets=absolute and relative)
    # Recount intervals and grades with the production CLI. The archive
    # carries the original full replay result. This audit does not rerun
    # the 719 million policy checks.
    args = ["ensemble", "capacity", "recount", "--plan-id", plan["id"], "--corpus", "matrix.ndjson"]
    env = dict(PATH=os.environ["PATH"])
    trace = sp.run([*args, "--trace", "planned.ndjson"], env=env, cwd=folder,
                   capture_output=True, timeout=120)
    require(trace.returncode == int(minimum < plan["target"]), "trace result differs")
    seconds = json.loads(trace.stdout)["result"]["perSecondMinima"]
    inside = min(seconds[lower:upper])
    workers = minimum >= plan["target"]
    passes = workers and absolute and relative
    expected = dict(latency=latency, paddingSeconds=6, fromSecond=lower, untilSecondExclusive=upper,
                    minimumOverPaddedSeconds=inside, wholeWindowMeetsTarget=workers,
                    meetsWindowAndLatencyTargets=passes)
    check = sp.run([*args, "--quiet-reads", "quiet.json", "--busy-reads", "busy.json", "planned.ndjson"],
                   env=env, cwd=folder, capture_output=True, timeout=120)
    actual = json.loads(check.stdout)
    require(check.returncode == int(not passes) and expected == actual["observer"] and
            actual == json.loads(files["comparison.json"]) and actual["result"] == summary,
            "different worker or latency decision")
    print(f"{name} · {minimum} active · p95 {before/1e6:.3f} to {during/1e6:.3f} ms · "
          f"ratio {during/before:.3f} · meets all limits {passes}")


if __name__ == "__main__":
    for key in ARCHIVES:
        with tempfile.TemporaryDirectory() as tmp:
            audit(key, Path(tmp).resolve())
