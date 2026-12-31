"""Audit both service timings against the completed policy trial."""
import gzip
import json
from pathlib import Path

from fleet import require
import paired_hosts as records
from recall import stamp


# Both files must match the initial capture. The trial receipt also
# authenticates the compressed worker trace by content.
RUNS = {
    "private-read-two-host-window": (
        "75f9f8a282257e0123e603f841354acd3a003884f6f622fc34259d3dee1a646e",
        "31cef5e8184d508ef9cbac946039db3d47908488cef90fb5759fb9c42b6392cf",
        dict(active=True, shared=False, separate=True),
    ),
    "private-read-two-host-minute": (
        "f3b52e3a21956a6c39d04c0991c1c164814441726ff978f32abfaf267b91b8b0",
        "46fdf29fc42b3f8df09a67389d6d1e6947b6300ac52bf4f6a21e95eb2594eb55",
        dict(active=False, shared=False, separate=True),
    ),
}


def lower_bound(seconds, opening, begin, end):
    # Include every full second touched by the probe, plus the same
    # conservative clock allowance used when matching the two hosts.
    # Outward rounding can only lower this bound.
    left = (begin - opening - 2*records.MARGIN) // records.NS
    right = (end - opening + 2*records.MARGIN) // records.NS + 1
    require(0 <= left < right <= len(seconds) and begin < end,
            "incomplete comparison interval")
    return left, right, min(seconds[left:right])


def report(folder, pair_sha, trial_sha, expected):
    root = Path(__file__).resolve().parents[1] / "docs" / "results" / folder
    pair = root / "pair.json.gz"
    receipt = root / "receipt.json"
    require(records.digest(pair.read_bytes()) == pair_sha, "changed observer record")
    records.read_archive(root, trial_sha)
    results = records.verify(pair, receipt)
    require(results == expected, "different primary or service result")
    comparison = json.loads(gzip.decompress(pair.read_bytes()))
    peer = comparison["peer"]
    main = json.loads(receipt.read_bytes())
    summary = main["measurements"]["planned"]["summary"]
    plan = summary["window"]["plan"]
    opening = round(stamp(plan["created"]).timestamp()*records.NS) + plan["afterSeconds"]*records.NS
    seconds = main["perSecondMinima"]
    require(len(seconds) == plan["durationSeconds"] and min(seconds) == summary["minimumActive"],
            "inconsistent per-second minima")
    print(folder, "primary", results["active"], "shared", results["shared"], "separate", results["separate"])
    pause, _ = records.checked_peer(peer)
    probe = peer["probe"]
    for i, row in enumerate([probe["active"], *probe.get("later", [])]):
        start = pause if i == 0 else row["startedNs"]
        left, right, low = lower_bound(seconds, opening, start, row["endedNs"])
        print(f"  Separate host, seconds [{left}, {right}) including clock margins · "
              f"at least {low:,} active primary workers · p95 {row['p95Ns']/1e6:.3f} ms")


def failed_returns():
    # A missing second clock reading on the primary and incomplete grades
    # rule out comparing hosts. Keep both latency series for diagnosis.
    path = Path(__file__).resolve().parents[1] / "docs" / "results" / "private-read-remote-stop.json"
    raw = path.read_bytes()
    require(records.digest(raw) == "af44b3c8f20289b724d2088646d6a44c7a3a2cdbae048984a3c053fbaad95c24",
            "changed diagnostic")
    r = json.loads(raw)
    plan, final, peer = r["plan"], r["last"], r["separate"]
    records.checked_peer(peer)
    spec = records.start_slot(peer["slot"])
    created = stamp(plan["created"]).timestamp()
    require(spec.epoch <= created <= spec.epoch+4 and spec.duration == plan["durationSeconds"] == 1800
            and r["pools"] == 20 and plan["maxGapNs"] == 500_000_000 and plan["target"] == 25000
            and r["ramp"]["leased"] == final["slots"] == 28000 and r["ramp"]["after"] < plan["afterSeconds"]
            and r["mission"] == final["id"] and final["owner"] == r["owner"] == "alex"
            and final["state"] == "blocked" and final["spent"] == final["held"] == 0
            and final["counts"] == dict(accepted=1239, ready=28769, leased=0, total=30780)
            and final["tally"] == dict(cases=2005000759, passed=2005000759, jobs=1239, passing=1239)
            and r["corpus"]["cases"] == 48547233792 and r["corpus"]["jobs"] == 30000
            and r["firstStops"] == {"the lease renewal timed out": 20}
            and sum(r["turnTimeouts"].values()) == 26050 and sum(r["canceled"].values()) == 18
            and sum(r["missedReports"].values()) == 144
            and not records.check_peer(r, plan) and records.check_peer(peer, plan),
            "different failure or timing series")
    require([d["proposed"] for d in r["grants"]] == [100, 1000, 5000, 10000, 25000, 28000]
            and all(d["mission"] == r["mission"] and d["requester"] == "isa-system" and
                    d["responder"] == "alex" and d["state"] == "approved" for d in r["grants"]),
            "missing scale decision")
    print("Two-host half hour stopped during returns. No overlap credited.")


if __name__ == "__main__":
    failed_returns()
    require(RUNS, "no reference pairs")
    for folder, args in RUNS.items():
        report(folder, *args)
