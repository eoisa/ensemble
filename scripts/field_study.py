"""Recheck the sealed comparison on the second set of 32 programs."""
import argparse
import json
from pathlib import Path

import brief_study as brief
import forum_study as forum
import mission_bench as bench


def read(path):
    return bench.records(path, fieldwork=True)


def decision(kind, old, new):
    # Reuse the precommitted criteria on the new questions, with minimum
    # delivery counts. A passing result is specific to one isolated change.
    if kind == "forum":
        score = forum.decide(old, new)
        enough = score["candidate"]["team"]["passes"] >= 10
    else:
        score = brief.compare(old[0], new[0])
        enough = score["candidate"]["passed"] >= 20
    score["passes_reserved_trial"] = score.pop("qualify_for_fresh_trial") and enough
    return score


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    modes = parser.add_subparsers(dest="action", required=True)
    pack = modes.add_parser("capture")
    pack.add_argument("rows", type=Path)
    pack.add_argument("output", type=Path)
    pack.add_argument("folders", type=Path, nargs="+")
    study = modes.add_parser("score")
    study.add_argument("kind", choices=("forum", "brief"))
    for name in ("control", "candidate"):
        study.add_argument(name, type=Path)
        study.add_argument(name + "_traffic", type=Path)
    study.add_argument("--replay", action="store_true")
    args = parser.parse_args()
    for name, pin in (("brief-options", brief.PATCH), ("forum-local", forum.PATCH)):
        bench.require(bench.digest((brief.ROOT / f"{name}.patch").read_bytes()) == pin, "proposal changed")
    if args.action == "capture":
        raw = forum.capture(read(args.rows), args.folders)
        with args.output.open("xb") as file:
            file.write(raw)
        print(bench.digest(raw))
        return
    groups = []
    for path, board in ((args.control, args.control_traffic), (args.candidate, args.candidate_traffic)):
        raw = board.read_bytes()
        print(path.name, bench.digest(path.read_bytes()), board.name, bench.digest(raw))
        rows = read(path)
        if args.replay:
            bench.replay(rows)
        groups.append((rows, forum.summary(rows, raw)))
    print(json.dumps(decision(args.kind, *groups), sort_keys=True))


if __name__ == "__main__":
    main()
