"""Audit both service timings against the completed policy trial."""
import gzip
import json
from pathlib import Path

from fleet import require
import paired_hosts as records
import policy_audit
from selection_receipt import check_selection
from recall import stamp


# Both files must match the initial capture. The trial receipt also
# authenticates the compressed worker trace by content.
RUNS = {
    "private-read-extended-window": (
        "e9f0fb8704179ad7175c59f66fb90e351525d7a9ee48259328c8192b2e06b31c",
        "403084c7e0e9665666bf460ee294131422617f44f5eaa1d810784ac07f735056",
        dict(active=False, shared=False, separate=True, duringLoss=True),
    ),
    "private-read-choice-window": (
        "c7ff53ae0eebb993b00f8024bc1b955780d1df33a6ae49761b3038cac0b4606a",
        "232d7ddef70f24048724bc5e5914583d0dff6cfee2fd3b79e9cff4e316389475",
        dict(active=True, shared=False, separate=True),
    ),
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


def failed_returns(profile):
    # A missing second clock reading on the primary and incomplete grades
    # rule out comparing hosts. Keep both latency series for diagnosis.
    base = Path(__file__).resolve().parents[1] / "docs" / "results"
    led = profile in records.peer_cell.LED_PROFILES
    if profile == "choice1024":
        path = base / "private-read-choice1024-stop.json"
        expected = "30bd07de0e00ade894b9ed191af59eb069426384263f89b05fa40ceb79c75de7"
        accepted, ready, cases = 44, 29956, 100788564
        reasons = {"the caller's deadline elapsed": 20}
        timeouts, canceled, missed = 27693, 0, 85
        usage = [537, 104]
    elif profile == "choice":
        path = base / "private-read-choice-stop.json"
        expected = "1ec194cfdb1c6c03e15a3cf70119e378729e9414110f70c52949df688ad5c40d"
        accepted, ready, cases = 80, 29922, 129459290
        reasons = {"the caller's deadline elapsed": 20}
        usage = [537, 119]
        timeouts, canceled, missed = 9794, 0, 66
    else:
        path = base / "private-read-remote-stop.json"
        expected = "af44b3c8f20289b724d2088646d6a44c7a3a2cdbae048984a3c053fbaad95c24"
        accepted, ready, cases = 1239, 28769, 2005000759
        reasons = {"the lease renewal timed out": 20}
        timeouts, canceled, missed = 26050, 18, 144
    raw = path.read_bytes()
    require(records.digest(raw) == expected, "changed diagnostic")
    r = json.loads(raw)
    plan, final, peer = r["plan"], r["last"], r["separate"]
    records.checked_peer(peer)
    spec = records.start_slot(peer["slot"])
    created = stamp(plan["created"]).timestamp()
    require(spec.epoch <= created <= spec.epoch+4
            and spec.profile == profile
            and spec.duration == plan["durationSeconds"] == 1800
            and r["pools"] == 20 and plan["maxGapNs"] == 500_000_000 and plan["target"] == 25000
            and r["ramp"]["leased"] == final["slots"] == 28000 and r["ramp"]["after"] < plan["afterSeconds"]
            and r["mission"] == final["id"] and final["owner"] == r["owner"] == "alex"
            and final["state"] == "blocked" and final["spent"] == final["held"] == 0
            and final["counts"] == dict(accepted=accepted, ready=ready, leased=0, total=30780)
            and final["tally"] == dict(cases=cases, passed=cases, jobs=accepted, passing=accepted)
            and r["corpus"]["cases"] == 64*spec.ticks**3 and r["corpus"]["jobs"] == spec.jobs == 30000
            and r["corpus"]["jobSeconds"] == 3600 and plan["afterSeconds"] == spec.offset
            and r["firstStops"] == reasons
            and sum(r["turnTimeouts"].values()) == timeouts and sum(r["canceled"].values()) == canceled
            and sum(r["missedReports"].values()) == missed
            and not records.check_peer(r, plan) and records.check_peer(peer, plan),
            "different failure or timing series")
    policy_audit.check_grants(r, r["mission"], 28000)
    if led:
        start, agreement = check_selection(r, r)
        require(start.timestamp() == created and (agreement-start).total_seconds() < r["ramp"]["after"],
                "different decision time")
        amounts = [sum(e[k] for e in r["selection"]["ledger"]) for k in ("input", "output")]
        require(amounts == usage, "wrong model usage")
    print(spec.profile, "· two-host half hour stopped during returns. No overlap credited.")


if __name__ == "__main__":
    failed_returns("window")
    failed_returns("choice")
    failed_returns("choice1024")
    require(RUNS, "no reference pairs")
    for folder, args in RUNS.items():
        report(folder, *args)
