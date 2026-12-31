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


if __name__ == "__main__":
    require(RUNS, "no reference pairs")
    for folder, args in RUNS.items():
        report(folder, *args)
