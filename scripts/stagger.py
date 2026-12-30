"""Check the staggered renewal experiment and compare the other customer's pause latency."""

import argparse
from datetime import datetime
import json
from pathlib import Path


def require(condition, message):
    if not condition:
        raise ValueError(message)


def parse_log(path):
    lines = path.read_text().splitlines()
    require(any(line.startswith("--- PASS: TestStaggeredControl ") for line in lines)
            and "PASS" in lines and not any("FAIL" in line for line in lines),
            "the staggered renewal test did not pass")
    marker = " stagger-summary "
    result, = [json.loads(line.split(marker)[1]) for line in lines if marker in line]
    return result


def percentile(values, p):
    return sorted(values)[(len(values) * p - 1) // 100]


def check_storage(samples):
    phases = ["quiet", "admission", "renewals", "freeze", "refusals", "end"]
    require([s.get("phase") for s in samples] == phases, "unexpected storage boundaries")
    counters = {"position", "taskBytes", "leaseBytes", "requested", "timed"}
    for i, sample in enumerate(samples):
        require(set(sample) == counters | {"phase"}
                and all(type(sample[k]) is int and sample[k] >= 0 for k in counters)
                and sample["taskBytes"] and sample["position"]
                and bool(sample["leaseBytes"]) == bool(samples[0]["leaseBytes"]),
                "unexpected storage sample")
        if i:
            prev = samples[i - 1]
            require(sample["position"] > prev["position"]
                    and sample["requested"] >= prev["requested"] and sample["timed"] >= prev["timed"],
                    "storage samples out of order")


def check(data, full, *, admission_pulses=False):
    fixed = dict(clients=70, perClient=500, maxBatch=32, periodNs=10**10,
                 probePeriodNs=10**8, leaseNs=3 * 10**10, refused=35000)
    measurements = {"rounds", "renewals", "grouped", "rejectedNs", "freezeNs", "fillNs"}
    keys = set(fixed) | measurements | {"kind", "start", "maxNs", "baseline", "withRenewals"}
    # The initial archived run predates storage sampling.
    if "storage" in data:
        keys.add("storage")
        check_storage(data["storage"])
    require(set(data) == keys and data["kind"] == "synthetic-staggered-renewals",
            "unexpected experiment")
    require(all(type(data[k]) is int and data[k] == v for k, v in fixed.items())
            and all(type(data[k]) is int and data[k] > 0 for k in measurements),
            "invalid geometry or timing")
    require(datetime.fromisoformat(data["start"]).utcoffset().total_seconds() == 0,
            "expected UTC start")
    n = data["rounds"]
    require(n in ([12] if full else [2, 12]) and data["renewals"] == n * 35000
            and 35000 - data["clients"] <= data["grouped"] <= data["refused"]
            and (admission_pulses or data["fillNs"] < data["leaseNs"]), "missing admissions, pulses or rejections")
    require(len(data["maxNs"]) == n and all(type(x) is int and 0 < x < data["periodNs"]
            for x in data["maxNs"]), "late or missing renewal")
    for run in ("baseline", "withRenewals"):
        series = data[run]
        require(len(series) * data["probePeriodNs"] == n * data["periodNs"],
                "incomplete probe series")
        for i, row in enumerate(series):
            require(set(row) == {"cycleNs", "pauseNs", "lagNs"}
                    and all(type(x) is int for x in row.values())
                    and 0 < row["pauseNs"] <= row["cycleNs"] and row["lagNs"] >= 0,
                    f"invalid {run} sample {i}")


def summarize(data):
    print(f"{data['renewals']:,} synthetic renewals over {data['rounds']*10}s of scheduled starts · "
          f"slowest completion {max(data['maxNs'])/1e9:.3f}s from due time · zero active credit")
    print(f"Admission {data['fillNs']/1e9:.3f}s · freeze {data['freezeNs']/1e9:.3f}s · "
          f"{data['refused']:,} subsequent rejections in {data['rejectedNs']/1e9:.3f}s "
          f"({data['grouped']:,} in groups)")
    print(len(data["baseline"]), "control cycles per condition on the second customer")
    for name in ("pauseNs", "cycleNs", "lagNs"):
        series = [[row[name] for row in data[run]] for run in ("baseline", "withRenewals")]
        a, b = [percentile(values, 95) for values in series]
        print(name[:-2], "· quiet then with renewals · p95 "
              f"{a/1e6:.3f} and {b/1e6:.3f}ms · p99 "
              f"{percentile(series[0],99)/1e6:.3f} and {percentile(series[1],99)/1e6:.3f}ms · "
              f"max {max(series[0])/1e6:.3f} and {max(series[1])/1e6:.3f}ms")
        if name == "pauseNs":
            print(f"Pause p95 ratio {b/a:.3f} · "
                  f"{'within' if 5*b <= 6*a else 'outside'} the proposed 20% relative margin")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--log", type=Path, help="read a completed make stagger or make steady log")
    parser.add_argument("--json", action="store_true", help="print the checked data as JSON")
    args = parser.parse_args()
    archive = Path(__file__).resolve().parents[1] / "docs/results/staggered.json"
    data = parse_log(args.log) if args.log else json.loads(archive.read_text())
    check(data, full=not args.log)
    if args.json:
        print(json.dumps(data, separators=(",", ":")))
    else:
        summarize(data)
