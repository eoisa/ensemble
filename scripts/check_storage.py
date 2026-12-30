"""Compare old and new storage using four complete staggered renewal runs."""

import argparse
from datetime import datetime
import json
import re
from pathlib import Path
import sys

sys.dont_write_bytecode = True
from stagger import check, parse_log, percentile, require


ORDER = ("a1", "b1", "b2", "a2")
ARCHIVE = Path(__file__).resolve().parents[1] / "docs/results/renewal-io"


def read(paths):
    rows = []
    last = None
    for name, path in zip(ORDER, paths, strict=True):
        data = json.loads(path.read_text()) if path.suffix == ".json" else parse_log(path)
        check(data, full=True)
        start = datetime.fromisoformat(data["start"])
        require(last is None or (start - last).total_seconds() >= 120,
                "measurements reused or overlap")
        last = start
        require("storage" in data and bool(data["storage"][0]["leaseBytes"]) == name.startswith("b"),
                f"expected {'separate' if name[0]=='b' else 'inline'} leases on {name}")
        rows.append((name, data))
    return rows


def metrics(data):
    samples = data["storage"]

    def log(i):
        return samples[i + 1]["position"] - samples[i]["position"]

    def allocated(i):
        return samples[i]["taskBytes"] + samples[i]["leaseBytes"]

    quiet, busy = [percentile([s["pauseNs"] for s in data[k]], 95)
                   for k in ("baseline", "withRenewals")]
    return dict(quiet=log(0), admission=log(1), renewals=log(2), freeze=log(3),
                refusals=log(4), total=samples[-1]["position"] - samples[0]["position"],
                growth=allocated(3) - allocated(2), busy=busy, baseline=quiet,
                before=allocated(2), after=allocated(3), ratio=busy / quiet,
                fill=data["fillNs"], stop=data["freezeNs"], delay=max(data["maxNs"]))


def report(rows):
    results = {name: metrics(data) for name, data in rows}
    for name, data in rows:
        x = results[name]
        print(name, data["start"], "· cluster WAL in decimal MB ·",
              " ".join(f"{k} {x[k]/1e6:.3f}" for k in
                       ("quiet", "admission", "renewals", "freeze", "refusals", "total")))
        print(f"  task + clock MB {x['before']/1e6:.3f} → {x['after']/1e6:.3f} · "
              f"admission {x['fill']/1e9:.3f}s · longest renewal {x['delay']/1e9:.3f}s · "
              f"freeze {x['stop']/1e9:.3f}s · second customer's pause p95 "
              f"{x['baseline']/1e6:.3f} → {x['busy']/1e6:.3f} ms ×{x['ratio']:.3f} "
              f"({'within' if 5*x['busy'] <= 6*x['baseline'] else 'outside'} 20%)")
    for key in ("total", "renewals", "growth", "fill", "stop"):
        a, b = [sum(results[letter + i][key] for i in ("1", "2")) / 2 for letter in ("a", "b")]
        print(f"Mean {key} {a:.1f} → {b:.1f}" + (f" ({(b-a)*100/a:+.2f}%)" if a else ""))
    count = sum(d["renewals"] for _, d in rows)
    checks = sum(len(d["baseline"]) + len(d["withRenewals"]) for _, d in rows)
    print(f"{count:,} renewals · {checks:,} control cycles · zero credited worker intervals")


def interrupted():
    log = (ARCHIVE / "interrupted.txt").read_text()
    matches = re.findall(r"client (\d+) lease (\d+): no ready work", log)
    partial = {int(client): int(held) for client, held in matches}
    require(len(matches) == len(partial) == 26 and all(0 <= k < 70 and 0 <= v < 500
                                                      for k, v in partial.items()),
            "unexpected partial admission")
    held = (70 - len(partial)) * 500 + sum(partial.values())
    require(held == 27344 and sum(n == 0 for n in partial.values()) == 5
            and f"38.636782666s, paused with {held} assignments held, A worker lease expired." in log
            and "--- FAIL: TestStaggeredControl" in log and " stagger-summary " not in log,
            "incomplete trial needs a recorded failure and no successful summary")
    print(f"Interrupted · {held:,} admitted in 38.637s before a lease expired · no renewal result")


def followup(path):
    data = json.loads(path.read_text()) if path.suffix == ".json" else parse_log(path)
    check(data, full=True)
    require("storage" in data and data["storage"][0]["leaseBytes"] > 0,
            "follow-up needs the separate lease table")
    x = metrics(data)
    print(f"{path.name} · renewal WAL {x['renewals']/1e6:.3f} MB · total {x['total']/1e6:.3f} MB · "
          f"freeze {x['stop']/1e9:.3f}s · other customer's p95 pause "
          f"{x['baseline']/1e6:.3f} → {x['busy']/1e6:.3f} ms ×{x['ratio']:.3f} "
          f"({'within' if 5*x['busy'] <= 6*x['baseline'] else 'outside'} 20%)")
    from stagger import summarize
    summarize(data)


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("--logs", nargs=4, type=Path, metavar=("A1", "B1", "B2", "A2"),
                     help="substitute four new logs or JSON records, in execution order")
    cli.add_argument("--after", nargs="+", type=Path, help="check later trials outside the paired comparison")
    args = cli.parse_args()
    report(read(args.logs or [ARCHIVE / f"{key}.json" for key in ORDER]))
    if not args.logs:
        interrupted()
    for path in args.after or ([] if args.logs else [ARCHIVE / "pause-1.json", ARCHIVE / "pause-2.json"]):
        followup(path)
