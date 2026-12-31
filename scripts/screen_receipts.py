"""Recount the forum inputs of one two-contributor on-device pilot."""

import hashlib
import json
from pathlib import Path
import re


def require(ok):
    if not ok:
        raise ValueError("unexpected two-contributor screening record")


def check():
    src = Path(__file__).resolve().parents[1] / "docs" / "results" / "forum-pair.json"
    payload = src.read_bytes()
    require(hashlib.sha256(payload).hexdigest() == "56545f2b55caf938f093bf6801daa7366698ebaad57436aa8ed9c190f40f988f")
    data = json.loads(payload)
    rows, totals = data["requests"], data["screening"]
    prefix, end, finding = [totals[k] for k in ("prefix", "screen", "finding")]
    require(len({prefix, end, finding}) == 3 and totals["alert"] == "identity"
            and totals["state"] == "delivered" and totals["receivedFlagged"] == 0
            and totals["receipts"] == 15 and len(rows) == totals["modelCalls"] == 14
            and len({r["attempt"] for r in rows}) == len(rows))
    count = {prefix: 0, finding: 0}
    for r in rows:
        allowed = set(r["issued"])
        require(end not in allowed and re.fullmatch(r"[a-f0-9]{64}", r["digest"]))
        named = set()
        for item in r["forum"]:
            key = item["id"]
            require(key in allowed and key != end and key not in named and 0 < item["bytes"] <= item["total"])
            named.add(key)
            if key in count:
                count[key] += 1
                require(item["bytes"] == item["total"])
    require(count[prefix] == totals["receivedPrefix"] == 8
            and count[finding] == totals["receivedFinding"] == 8)
    print("Forum inputs · 14 model calls · 8 included the prefix · 8 included the finding · 0 included the completion")


if __name__ == "__main__":
    check()
