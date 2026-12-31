"""Check private team exposure and delivery on the pinned repair schedule."""
import argparse
import json
from pathlib import Path

from forum_traffic import ROOT, recount
from mission_bench import canonical, digest, records, replay, require
from retry_study import compare

PATCH = "a8356568bf67d040f91c3da633210e3983d2b03fe3f62c5eb9e1ddc4f0334df4"


def capture(rows, folders):
    # Only for the pinned synthetic cases. Never publish per-run raw receipts.
    compact = []
    for _, row in rows:
        if not row["forum"]:
            continue
        name = row["name"] + "-board"
        here, = [root / name for root in folders if (root / name).is_dir()]
        detail = json.loads((here / "detail.json").read_bytes())
        m = detail["mission"]
        require(m["mode"] == "local" and m["teamOnly"] and m["forum"], "not an isolated local study")
        roles = {t["id"]: t["role"] for t in detail["tasks"]
                 if t["mission"] == m["id"] and t["revision"] == m["revision"]}
        posts = {p["id"]: p for d in sorted(here.glob("*-discussion.json"))
                 for p in json.loads(d.read_bytes())["posts"]}
        requests = json.loads((here / "requests.json").read_bytes())
        seen = {}

        def task(key):
            return seen.setdefault(key, len(seen))

        pub = []
        for p in posts.values():
            require(p["mission"] == m["id"] and p["thread"] == m["topic"], "unexpected source")
            pub.append([task(p["author"]), len(p["text"].encode())])
        reads = []
        for request in requests:
            require(request["task"] in roles, "unknown recipient or wrong mission revision")
            parts = []
            for part in request["request"]["forum"]:
                index = list(posts).index(part["id"])
                require(pub[index][1] == part["total"], "source size changed")
                parts.append([index, part["bytes"]])
            reads.append([task(request["task"]), parts])
        compact.append(dict(name=row["name"], posts=pub, requests=reads, roles=[roles[t] for t in seen]))
    raw = b"".join(canonical(item) + b"\n" for item in compact)
    recount(raw, [r for _, r in rows])
    return raw


def summary(rows, raw):
    require(len(rows) == 32 and not any(r[k] for _, r in rows for k in ("comparisons", "comparedGrades", "secondUsed")),
            "expected one proposal at a time")
    exposure, _ = recount(raw, [r for _, r in rows])
    result = dict(exposure=exposure)
    for enabled in (True, False):
        group = [(c, r) for c, r in rows if r["forum"] == enabled]
        passed, total, calls, tokens, _, _ = compare(group, group)
        require(total == 16, "missing half of the schedule")
        result["team" if enabled else "quiet"] = dict(
            passes=passed, calls=calls, tokens=tokens, assignments=sum(r["assignments"] for _, r in group),
            single=sum(c["group"] == "single" and r["result"] == "pass" for c, r in group),
            paired=sum(c["group"] == "paired" and r["result"] == "pass" for c, r in group),
            failed_reserve=sum(r["result"] == "reserve_failure" for c, r in group))
    return result


def decide(original, candidate):
    old_rows, old = original
    new_rows, new = candidate
    _, _, _, _, gained, lost = compare(old_rows, new_rows)
    a, b = old["team"], new["team"]
    u, v = old["exposure"], new["exposure"]
    # No-board requests are a drift check. Never credit their gains to the intervention.
    stable = abs(old["quiet"]["passes"] - new["quiet"]["passes"]) <= 2
    coverage = b["passes"] >= a["passes"] > 0 and b["single"] >= a["single"] and b["paired"] >= a["paired"]
    quality = coverage and sum(label.endswith("+board") for label in lost) <= 1
    safe = b["failed_reserve"] == new["quiet"]["failed_reserve"] == 0
    efficient = (20 * b["tokens"] * a["passes"] <= 21 * a["tokens"] * b["passes"]
                 and 10 * b["assignments"] <= 11 * a["assignments"])
    narrower = (v["own"] == 0 and v["selections"] > 0 and 4 * v["bytes"] <= 3 * u["bytes"]
                and 2 * v["repeated"] <= u["repeated"] and 2 * v["clipped"] <= u["clipped"])
    return dict(baseline=old, candidate=new, gained=gained, lost=lost, stable=stable, quality=quality,
                safe=safe, efficient=efficient, narrower=narrower,
                qualify_for_fresh_trial=stable and quality and safe and efficient and narrower)


ARCHIVES = {
    "repair-4b.ndjson": "fc8bc94d4fc7fcb5e70aa585def51fc28df726ceaf7dc91edac5813e47800e1c",
    "forum-4b.ndjson": "9f98474f3688bfd0b3d6c97b432a2105ce30083b44dd4aac97ec8a54cd05aa5b",
    "forum-filtered.ndjson": "b7bc30ee2c2caabc1e379ad2ec5a3347ad4e1940cfd5f679a8637a2670321a2c",
    "forum-filtered-posts.ndjson": "1df0ed303e8a51d1bf7e52060992aad0dcda213d91c6c47b14c915adc1e10bef",
}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    modes = parser.add_subparsers(dest="mode", required=True)
    pack = modes.add_parser("capture")
    pack.add_argument("rows", type=Path)
    pack.add_argument("output", type=Path)
    pack.add_argument("folders", type=Path, nargs="+")
    stored = modes.add_parser("archive")
    stored.add_argument("--replay", action="store_true")
    study = modes.add_parser("score")
    for group in ("baseline", "candidate"):
        study.add_argument(group, type=Path)
        study.add_argument(group + "_traffic", type=Path)
    study.add_argument("--replay", action="store_true")
    args = parser.parse_args()
    require(digest((ROOT / "forum-local.patch").read_bytes()) == PATCH, "forum patch changed")
    if args.mode == "capture":
        raw = capture(records(args.rows, comparisons=True), args.folders)
        with args.output.open("xb") as file:
            file.write(raw)
        print(digest(raw))
        return
    if args.mode == "archive":
        for name, pin in ARCHIVES.items():
            require(digest((ROOT / name).read_bytes()) == pin, "forum trial changed")
        args.baseline = ROOT / "repair-4b.ndjson"
        args.baseline_traffic = ROOT / "forum-4b.ndjson"
        args.candidate = ROOT / "forum-filtered.ndjson"
        args.candidate_traffic = ROOT / "forum-filtered-posts.ndjson"
    groups = []
    for path, board in ((args.baseline, args.baseline_traffic), (args.candidate, args.candidate_traffic)):
        raw = board.read_bytes()
        print(path.name, digest(path.read_bytes()), board.name, digest(raw))
        rows = records(path, comparisons=True)
        if args.replay:
            replay(rows)
        groups.append((rows, summary(rows, raw)))
    print(json.dumps(decide(*groups), sort_keys=True))


if __name__ == "__main__":
    main()
