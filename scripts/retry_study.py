"""Report retry policies against the same missions, charged separately by set."""
from pathlib import Path
import sys

from mission_bench import digest, records, replay, require


ROOT = Path("docs/results")
HASHES = {
    "alternatives-base.ndjson": "bd4302687d1a4a570f694f47525df1961edc6dcca75035cbbd59e312dcfff0d7",
    "alternatives-options.ndjson": "73c1ddaad0209913836d113db2c9c8eb13fbb074df859e48152c18090ebfde8a",
    "alternatives-development-base.ndjson": "0c0373682f46628b53d412222f548b11caa7b0e10d8d2cf1fa8a12517a7d17f5",
    "alternatives-development-options.ndjson": "c31d8c72c6763be24617c2ab0f46c15f00a777e1e1a562e28db50cd540667167",
    "final-options.patch": "16ad6247f03885997bb29a3e7b054551832f8acf6abfa8a06c25b3fee135c9c5",
    "validation-base.ndjson": "6f11d07612cf3da06c830fc42c2d60f1f72a871ce766f33a91c1fde4b39b56b4",
    "validation-late.ndjson": "7382b8d97a238b15551f0a1610436266626ad06ecb01cab0a4fb14f3ca6136be",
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


def validation(base, candidate, *, alternatives=False):
    """Describe the frozen crossover without reclassifying blocked work."""
    before, total, _, b_tokens, _, _ = compare(base, base)
    after, _, _, c_tokens, gained, lost = compare(base, candidate)
    extra_failures = [b["name"] for (_, a), (_, b) in zip(base, candidate, strict=True)
                      if b["result"] == "reserve_failure" and a["result"] != b["result"]]
    expected = 32 if alternatives else 24
    require(total == expected and len(base) == len(candidate) == expected, f"expected {expected} changes")
    by_group = {}
    for key, keep in [
        ("single", lambda c, r: c["group"] == "single"),
        ("paired", lambda c, r: c["group"] == "paired"),
        ("board", lambda c, r: r["forum"]),
        ("quiet", lambda c, r: not r["forum"]),
    ]:
        counts = []
        for rows in (base, candidate):
            subset = [r for c, r in rows if keep(c, r)]
            require(len(subset) * 2 == expected, "unbalanced product slice")
            counts.append(sum(r["result"] == "pass" for r in subset))
        by_group[key] = tuple(counts)
    # Compare exact fractions, before any rounding for display.
    cheaper = after > 0 and (before == 0 or c_tokens * before < b_tokens * after)
    preferred = (after > before and cheaper and not extra_failures
                 and all(by_group[k][1] >= by_group[k][0] for k in ("single", "paired")))
    decision = dict(lower_cost=cheaper, gained=gained, lost=lost,
                    new_reserve_failures=extra_failures, success=by_group)
    if alternatives:
        return dict(prefer_alternatives=preferred and after - before >= 3 and len(lost) <= 2, **decision)
    return dict(prefer_late=preferred, **decision)


def validate_policy(original, late, *, recheck=False, alternatives=False):
    base = records(original, validation=not alternatives, alternatives=alternatives)
    candidate = records(late, validation=not alternatives, alternatives=alternatives)
    decision = validation(base, candidate, alternatives=alternatives)
    for name, rows in [("base", base), ("options" if alternatives else "late", candidate)]:
        passed, total, calls, tokens, _, _ = compare(base, rows)
        reserve = [r["name"] for _, r in rows if r["result"] == "reserve_failure"]
        print(f"  {name:<7} {passed}/{total}  {calls} calls  {tokens} tokens  "
              f"{round(tokens / passed) if passed else '-'} tokens per success  "
              f"reserve failures {reserve}")
        if recheck:
            replay(rows)
    print("  paired results", decision)
    return decision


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


    print("24 additional requests in the predeclared crossover")
    current = validate_policy(ROOT / "validation-base.ndjson", ROOT / "validation-late.ndjson", recheck=recheck)
    require(current == dict(prefer_late=True, lower_cost=True, gained=["pictures+board"], lost=[],
                            new_reserve_failures=[], success=dict(single=(5, 6), paired=(3, 3),
                                                                  board=(5, 6), quiet=(3, 3))),
            "changed policy decision")

    print("24 reused development requests, matched baseline and final retry options")
    development = validate_policy(ROOT / "alternatives-development-base.ndjson",
                                  ROOT / "alternatives-development-options.ndjson", recheck=recheck)
    require(development == dict(prefer_late=True, lower_cost=True,
                                gained=["unpack-board", "readiness+board", "seating-board",
                                        "helpdesk+board", "moderation+board", "drawer-board",
                                        "orientation+board", "stickers-board", "permissions-board"],
                                lost=["incentive-board"], new_reserve_failures=[],
                                success=dict(single=(5, 8), paired=(3, 8),
                                             board=(5, 9), quiet=(3, 7))),
            "changed development results")

    print("32 additional requests with final retry alternatives")
    decision = validate_policy(ROOT / "alternatives-base.ndjson", ROOT / "alternatives-options.ndjson",
                               recheck=recheck, alternatives=True)
    require(decision == dict(prefer_alternatives=True, lower_cost=True,
                             gained=["release+board", "allocations+board", "invitations-board",
                                     "rollout-board", "accreditation-board", "export+board",
                                     "envelopes+board", "coaching-board", "rounds+board", "pairing-board",
                                     "seminars-board", "posters-board", "transport-board"],
                             lost=["translations-board"], new_reserve_failures=[],
                             success=dict(single=(8, 12), paired=(2, 10),
                                          board=(5, 10), quiet=(5, 12))),
            "changed final options decision")


if __name__ == "__main__":
    args = sys.argv[1:]
    if args in ([], ["--replay"]):
        report(bool(args))
    elif len(args) in (3, 4) and args[0] in ("--validation", "--alternatives") and args[3:] in ([], ["--replay"]):
        validate_policy(Path(args[1]), Path(args[2]), recheck=len(args) == 4,
                        alternatives=args[0] == "--alternatives")
    else:
        raise SystemExit("use retry_study.py [--validation BASE LATE|--alternatives BASE OPTIONS] [--replay]")
