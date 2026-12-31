"""Report retry policies against the same missions, charged separately by set."""
from pathlib import Path
import sys

from mission_bench import digest, records, replay, require


ROOT = Path("docs/results")
HASHES = {
    "missions-late.ndjson": "5627df0dd8a5560ce4a4f85a67b476fec88e90cd666d9aa58b967b9d26a63837",
    "missions-retry.ndjson": "9db4c4ce29c6e7a94206a131e9b7d929b5535e7c42d01407fefe92072b382bbe",
    "products-after.ndjson": "c6357cff6c9d6032a22f30b534735072fb082d49f449f250d31e838c3b7fa711",
    "missions-early.ndjson": "46c66bd561fe7b2109f8b3a4d43b2ac1b1669f5de7bb74c0a5ccf926635afe51",
    "products-early.ndjson": "82cb98091e26eecf0e93714e443386c60de1c1157d06a284e1496cbae52540da",
    "products-late.ndjson": "ceab36b9a8772fd05d8f6de570e2dd006ac0fa3d8e285488a5c08a35151164ec",
    "retry-early.patch": "e9c5c022ec94d71a9ea730562e628a0ac9bd1a614800b8e674767c0dd3ce7dab",
    "retry-late.patch": "4d6362e8b066f77ce46dd1848c084bb4d1e9150d8a3ffad712fe1958c7a411ff",
}


def compare(base, candidate):
    won, lost, rows = [], [], []
    for (job, a), (other, b) in zip(base, candidate, strict=True):
        require((job, a["name"], a["forum"]) == (other, b["name"], b["forum"]), "different jobs")
        if "no_change" in (a["result"], b["result"]):
            require(a["result"] == b["result"], "lost a negative control")
            continue
        label = b["name"] + ("+board" if b["forum"] else "-board")
        old, new = a["result"] == "pass", b["result"] == "pass"
        if old != new:
            (won if new else lost).append(label)
        rows.append(b)
    passes = sum(r["result"] == "pass" for r in rows)
    calls = sum(r["calls"] for r in rows)
    tokens = sum(r["inputs"] + r["outputs"] for r in rows)
    return passes, len(rows), calls, tokens, won, lost


def report(recheck):
    for name, sha in HASHES.items():
        require(digest((ROOT / name).read_bytes()) == sha, "unexpected artifact " + name)
    for group, original in [("missions", "retry"), ("products", "after")]:
        print(group, "with no-change controls checked separately")
        for version in (original, "early", "late"):
            name = f"{group}-{version}.ndjson"
            rows = records(ROOT / name, new=group == "products")
            if version == original:
                base = rows
            passed, total, calls, tokens, won, lost = compare(base, rows)
            print(f"  {version:<7} {passed}/{total}  {calls} calls  {tokens} tokens  "
                  f"{round(tokens / passed) if passed else '-'} tokens per success")
            if won or lost:
                print("    gained", won, "lost", lost)
            if recheck and version != original:
                replay(rows)


if __name__ == "__main__":
    if sys.argv[1:] not in ([], ["--replay"]):
        raise SystemExit("use retry_study.py [--replay]")
    report(bool(sys.argv[1:]))
