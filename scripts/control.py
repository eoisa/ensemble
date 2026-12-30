"""Check and summarize the synthetic reservation drill, with no external calls."""

import argparse
from datetime import datetime
import json
from pathlib import Path


def require(ok, message):
    if not ok:
        raise ValueError(message)


def parse_log(path):
    lines = path.read_text().splitlines()
    require(any(line.startswith("--- PASS: TestResidentControl ") for line in lines)
            and "PASS" in lines and not any("FAIL" in line for line in lines),
            "the control test did not pass")

    def records(tag):
        marker = " control-" + tag + " "
        return [json.loads(line.split(marker)[1]) for line in lines if marker in line]

    summary, = records("summary")
    return {"summary": summary, "samples": records("round")}


def p95(values):
    return sorted(values)[(len(values) * 95 - 1) // 100]


def positive(n):
    return type(n) is int and n > 0


def check(report, archive):
    s = report["summary"]
    rows = report["samples"]
    fixed = dict(kind="synthetic-reservations", clients=70, perClient=500,
                 maxBatch=32, leaseNS=30_000_000_000, periodNS=10_000_000_000)
    require(all(s[k] == v for k, v in fixed.items()), "unexpected fixture")
    require(set(s) == set(fixed) | {
        "elapsedNS", "filledNS", "windowUTC", "beforeWindowMarginNS", "afterWindowMarginNS",
        "freezeNS", "unknownAfterFreeze", "renewals", "quietPeerNS", "rounds"
    }, "unexpected summary field")
    require(datetime.fromisoformat(s["windowUTC"]).utcoffset().total_seconds() == 0,
            "need UTC start")
    n = len(rows)
    require(s["rounds"] == n and n in ([180] if archive else [3, 180]), "missing rounds")
    count = s["clients"] * s["perClient"]
    require(s["renewals"] == count * n and s["unknownAfterFreeze"] == count,
            "renewals or unknown reservations missing")
    period = s["periodNS"]
    require(s["elapsedNS"] >= n * period and 0 < s["filledNS"] < s["leaseNS"]
            and positive(s["freezeNS"]), "invalid window or admission")
    for key in ["beforeWindowMarginNS", "afterWindowMarginNS"]:
        require(0 < s[key] <= s["leaseNS"], "missing live leases at " + key)
    expected = {"round", "renewed", "durationNS", "batchP95NS", "batchMaxNS",
                "peerPauseCycleNS", "fourPostsNS", "shortestLeaseRemainingNS"}
    for i, row in enumerate(rows, start=1):
        require(set(row) == expected and all(positive(x) for x in row.values()),
                f"invalid round {i}")
        duration = row["durationNS"]
        require(row["round"] == i and row["renewed"] == count
                and row["batchP95NS"] <= row["batchMaxNS"] <= duration < period
                and row["peerPauseCycleNS"] + row["fourPostsNS"] <= duration
                and row["shortestLeaseRemainingNS"] <= s["leaseNS"],
                f"round {i} missed a deadline or inconsistent timings")
    quiet = s["quietPeerNS"]
    require(len(quiet) == 30 and all(positive(x) for x in quiet), "invalid quiet sample")
    return {key: [row[key] for row in rows] for key in expected}


def summarize(report, archive):
    rows = check(report, archive)
    s = report["summary"]
    duration = rows["durationNS"]
    peer = rows["peerPauseCycleNS"]
    quiet = s["quietPeerNS"]
    print(f"{s['renewals']:,} synthetic renewals over {s['elapsedNS']/1e9:.3f}s · "
          f"{s['unknownAfterFreeze']:,} unknown after freeze · no active work")
    print(f"Admission {s['filledNS']/1e9:.3f}s · freeze {s['freezeNS']/1e9:.3f}s")
    print(f"Cycle p95 {p95(duration)/1e9:.3f}s · longest {max(duration)/1e9:.3f}s · "
          f"least remaining after any round {min(rows['shortestLeaseRemainingNS'])/1e9:.3f}s")
    print(f"Four same-workspace posts p95 {p95(rows['fourPostsNS'])/1e6:.2f}ms")
    print(f"Second workspace cycle p95 · quiet ({len(quiet)}) {p95(quiet)/1e6:.2f}ms · "
          f"busy ({len(peer)}) {p95(peer)/1e6:.2f}ms · ratio {p95(peer)/p95(quiet):.2f}")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--log", type=Path, help="read a completed make residents[-window] log")
    parser.add_argument("--json", action="store_true", help="print validated records as JSON")
    args = parser.parse_args()
    archive = Path(__file__).resolve().parents[1] / "docs/results/residents.json"
    data = parse_log(args.log) if args.log else json.loads(archive.read_text())
    if args.json:
        check(data, not args.log)
        print(json.dumps(data, indent=2))
    else:
        summarize(data, not args.log)
