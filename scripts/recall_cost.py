"""Check the interleaved freeze comparison and report each customer p95."""
from pathlib import Path
import re
import statistics
import sys


def report(lines):
    order = "a1 b1 b2 a2 b3 a3 a4 b4".split()
    if [line.strip().split()[1] for line in lines if line.startswith("Starting ")] != order:
        raise ValueError("unexpected trial order")
    measurements = []
    for line in lines:
        if "stop-cost ns=" in line:
            m = re.fullmatch(r".*stop-cost ns=(\d+) wal=(\d+) quiet=(\d+) busy=(\d+) n=(\d+)", line.strip())
            if not m:
                raise ValueError("invalid trial output")
            values = list(map(int, m.groups()))
            if min(values) < 1 or values[-1] < 1000:
                raise ValueError("missing samples")
            measurements.append(values)
    if len(measurements) != len(order):
        raise ValueError("expected eight isolated runs")
    medians = {}
    for key in ("a", "b"):
        sample = [row for name, row in zip(order, measurements) if name.startswith(key)]
        ns, wal, *_ = medians[key] = [statistics.median(c) for c in zip(*sample)]
        ratios = [row[3] / row[2] for row in sample]
        print(f"{key} · median freeze {ns / 1e9:.3f}s · median WAL {wal:,.0f} bytes · "
              f"other customer p95 ratios {', '.join(f'{v:.3f}' for v in ratios)} · "
              f"{sum(x <= 1.2 for x in ratios)}/4 within 20%")
    print(f"Median additional WAL {medians['b'][1] - medians['a'][1]:,.0f} bytes")


if __name__ == "__main__":
    if len(sys.argv) > 1:
        path = Path(sys.argv[1])
    else:
        path = Path("docs/results/recall/freeze.txt")
    report(path.read_text().splitlines())
