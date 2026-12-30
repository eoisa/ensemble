"""Check the combined forum, lease and emergency control experiment."""
import argparse
from datetime import datetime, timezone
from heapq import heappop, heappush
import json
from pathlib import Path
import sys
sys.dont_write_bytecode = True

import stagger

ARCHIVES = {
    "forum-serial.json": "synthetic-renewals-with-forum",
    "forum-load.json": "synthetic-renewals-with-scheduled-forum",
    "forum-isolated.json": "synthetic-renewals-with-scheduled-forum-isolated",
    "forum-isolated-2.json": "synthetic-renewals-with-scheduled-forum-isolated",
    "forum-load-2.json": "synthetic-renewals-with-scheduled-forum",
}


def match_receipts(start, rows, timestamps):
    """Match the sorted DB times to accepted requests, even when bursts overlap."""
    epoch = datetime(1970, 1, 1, tzinfo=timezone.utc)
    elapsed = datetime.fromisoformat(start) - epoch
    origin = (elapsed.days * 86400 + elapsed.seconds) * 1_000_000 + elapsed.microseconds
    windows = [(i * 250_000, i * 250_000 + row["fromDueNs"] // 1000 + 1)
               for i, row in enumerate(rows) for _ in range(row["accepted"])]
    deadlines, at = [], 0
    for received in timestamps:
        # Same host, one microsecond of rounding for the timestamp fields.
        offset = received - origin
        while at < len(windows) and windows[at][0] <= offset:
            heappush(deadlines, windows[at][1])
            at += 1
        stagger.require(deadlines and heappop(deadlines) >= offset, "receipt outside HTTP burst")
    stagger.require(not deadlines and at == len(windows), "unmatched acceptance")


def check(data, full):
    need = stagger.require
    need(data["kind"] in ARCHIVES.values(), "wrong trial")
    scheduled = "scheduled" in data["kind"]
    plain = dict(data)
    plain["kind"] = "synthetic-staggered-renewals"
    forum = plain.pop("forum")
    ramp = plain.pop("ramp")
    need(set(ramp) == {"calls", "slowestNs", "drainNs"} and
         all(type(x) is int and x >= 0 for x in ramp.values()), "invalid admission record")
    period = data["periodNs"]
    need(ramp["slowestNs"] < period and ramp["drainNs"] < period
         and (ramp["calls"] > 0) == (ramp["slowestNs"] > 0)
         and (data["fillNs"] < data["leaseNs"] or ramp["calls"] > 0)
         and ramp["calls"] <= 35000 * ((data["fillNs"] + ramp["drainNs"]) // period),
         "missing or late renewal during admission")
    stagger.check(plain, full, admission_pulses=True)
    keys = {"bursts", "visible", "submitPauseNs"}
    if scheduled:
        keys.add("acceptedAtUs")
    need(set(forum) == keys, "unexpected forum results")
    need(len(forum["submitPauseNs"]) == 2 and
         all(type(x) is int and x > 0 for x in forum["submitPauseNs"]), "missing peer missions")
    rows = forum["bursts"]
    need(len(rows) == data["rounds"] * 40, "missing burst")
    counts = {"accepted", "busy", "limited", "fromDueNs"}
    if scheduled:
        counts.add("lastStartNs")
        timestamps = forum["acceptedAtUs"]
        need(len(timestamps) == forum["visible"] and timestamps == sorted(timestamps)
             and all(type(x) is int and x > 0 for x in timestamps)
             and all(b-a >= 60_000_000 for a, b in zip(timestamps, timestamps[30:])),
             "invalid rolling posting allowance")
    for row in rows:
        if scheduled:
            need(0 <= row["lastStartNs"] <= row["fromDueNs"], "impossible response time")
        need(set(row) == counts and
             all(type(n) is int and n >= 0 for n in row.values()) and
             row["accepted"] + row["busy"] + row["limited"] == 16 and row["fromDueNs"] > 0,
             "missing or duplicated response")
    accepted, busy, limited = (sum(x[key] for x in rows) for key in ("accepted", "busy", "limited"))
    need(type(forum["visible"]) is int and forum["visible"] == accepted and min(accepted, busy, limited) > 0,
         "missing durable receipt, backpressure or post limit")
    duration = max(i * 250_000_000 + row["fromDueNs"] for i, row in enumerate(rows))
    need(accepted <= 30 * (duration // 60_000_000_000 + 1), "author's posting limit exceeded")
    if scheduled:
        match_receipts(data["start"], rows, timestamps)
    return accepted, busy, limited


def challenge(data):
    """Preserve the counts but move or duplicate an observation."""
    forum = data["forum"]
    times = forum["acceptedAtUs"]
    for change in ({"acceptedAtUs": times[:-1] + [times[-1] + 240_000_000]},
                   {"acceptedAtUs": [times[0]] * len(times)},
                   {"bursts": forum["bursts"][1:] + [forum["bursts"][0]]}):
        try:
            check(dict(data, forum=dict(forum, **change)), full=True)
        except ValueError:
            continue
        raise AssertionError("altered forum ledger was accepted")


def report(data, totals):
    accepted, busy, limited = totals
    ramp = data["ramp"]
    print(f"{ramp['calls']:,} additional heartbeats during admission · slowest {ramp['slowestNs']/1e9:.3f}s "
          f"· drained in {ramp['drainNs']/1e9:.3f}s")
    rows = data["forum"]["bursts"]
    lag = [r["fromDueNs"] for r in rows]
    print(f"{len(rows)} bursts of 16 HTTP calls · {accepted} accepted, {busy:,} busy and {limited:,} rate limited")
    if "lastStartNs" in rows[0]:
        starts = [r["lastStartNs"] for r in rows]
        print(f"Last caller start after burst due · p95 {stagger.percentile(starts, 95)/1e6:.3f}ms "
              f"· maximum {max(starts)/1e6:.3f}ms · {sum(x>=250_000_000 for x in starts)} over 250ms")
    print(f"From burst due to last response · p95 {stagger.percentile(lag, 95)/1e6:.3f}ms "
          f"· maximum {max(lag)/1e6:.3f}ms · {sum(x>=250_000_000 for x in lag)} over 250ms")
    print("New mission and immediate pause in ms ·", " ".join(
          f"{x/1e6:.3f}" for x in data["forum"]["submitPauseNs"]))
    stagger.summarize(data)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--log", type=Path, help="read a completed make forum-load, forum-window or forum-isolated log")
    parser.add_argument("--json", action="store_true", help="print the checked data as JSON")
    args = parser.parse_args()
    if args.json and not args.log:
        parser.error("--json requires --log")
    base = Path(__file__).resolve().parents[1] / "docs/results"
    previous_end = None
    for filename in ([None] if args.log else ARCHIVES):
        data = stagger.parse_log(args.log) if args.log else json.loads((base / filename).read_text())
        totals = check(data, full=not args.log)
        if args.json:
            print(json.dumps(data, separators=(",", ":")))
        else:
            if filename:
                stagger.require(data["kind"] == ARCHIVES[filename], "swapped runs")
                start = datetime.fromisoformat(data["start"]).timestamp()
                duration = data["rounds"] * data["periodNs"] + data["freezeNs"] + data["rejectedNs"]
                end = start + duration / 1e9
                stagger.require(previous_end is None or start > previous_end, "repeated or overlapping trials")
                previous_end = end
                if "scheduled" in data["kind"]:
                    challenge(data)
                print(filename)
            report(data, totals)
