"""Recount synthetic forum excerpts without messages, external identities or model calls."""
from collections import Counter, defaultdict
from hashlib import sha256
import json
from pathlib import Path

from selection_audit import require

ROOT = Path(__file__).resolve().parents[1] / "docs" / "results"


def recount(raw, source):
    """Count selections and distinct recipients from the compact synthetic capture."""
    require(len(raw) < 500_000, "oversized forum capture")
    board = [r for r in source if r["forum"]]
    require(len(board) == 16, "missing reference missions")
    by_role = defaultdict(Counter)
    total = Counter()
    for line, mission in zip(raw.splitlines(), board, strict=True):
        row = json.loads(line)
        roles, requests, posts = row["roles"], row["requests"], row["posts"]
        require(set(row) == {"name", "roles", "requests", "posts"} and row["name"] == mission["name"]
                and len(requests) == mission["calls"] and len(posts) == mission["posts"], "different mission")
        require(set(roles) <= {"analyst", "builder", "researcher", "lead", "reviewer", "coordinator"},
                "unexpected role")
        seen = set()
        count = 0
        for author, full in posts:
            require(type(author) is int and 0 <= author < len(roles)
                    and type(full) is int and 0 < full <= 3000, "invalid post")
        for task, entries in requests:
            require(type(task) is int and 0 <= task < len(roles), "unidentified task")
            data = by_role[roles[task]]
            data["requests"] += 1
            if entries:
                data["withForum"] += 1
            require(len({i for i, size in entries}) == len(entries) <= 5, "invalid excerpt list")
            require(sum(size for i, size in entries) <= 1200, "request over byte limit")
            for i, size in entries:
                require(type(i) is int and 0 <= i < len(posts), "unknown post")
                author, full = posts[i]
                require(type(size) is int and 0 < size <= min(full, 400), "invalid excerpt")
                data["selections"] += 1
                count += 1
                data["bytes"] += size
                data["clipped"] += size < full
                data["own"] += author == task
                data["repeated"] += (task, i) in seen
                seen.add((task, i))
        require(count == mission["postReads"], "published total changed")
    for counts in by_role.values():
        total.update(counts)
    require(by_role["reviewer"]["selections"] == 0, "reviewer received forum material")
    return total, by_role


def summarize():
    raw = (ROOT / "forum-one.ndjson").read_bytes()
    require(sha256(raw).hexdigest() == "c31ddbaeb71cf7b3a15b714b5cc239688890ca2e7bfd244eeb231ab03ae02d57",
            "changed forum record")
    source = [json.loads(row) for row in (ROOT / "comparison-one.ndjson").read_bytes().splitlines()]
    total, by_role = recount(raw, source)
    for role, counts in sorted(by_role.items()):
        print(role, json.dumps(counts, sort_keys=True))
    require(total["selections"] == 402 and total["clipped"] == 320 and total["own"] == 29
            and total["withForum"] == 220 and total["repeated"] == 252 and total["bytes"] == 93799 and total["requests"] == 330
            and by_role["reviewer"]["selections"] == 0, "unexpected forum summary")
    print("All", json.dumps(total, sort_keys=True))


if __name__ == "__main__":
    summarize()
