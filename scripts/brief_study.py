"""Frozen comparison of brief-informed proposals and the same 4B control."""
import argparse
import json
from pathlib import Path

from mission_bench import digest, records, replay, require
from repair_size import ARCHIVE, summarize
from retry_study import validation

ROOT = Path(__file__).resolve().parents[1] / "docs" / "results"
PATCH = "245971a992c3948083454384f13c06c70049ab87e84abd4196fe4830cc3fb104"


def compare(before, after):
    result = validation(before, after, alternatives=True)
    a, b = summarize(before), summarize(after)
    lower_tokens = result.pop("lower_cost")
    advance = (result.pop("prefer_alternatives") and not b["reserve_failures"]
               and b["assignments"] * 4 <= a["assignments"] * 5 and b["tokens"] * 4 <= a["tokens"] * 5)
    return dict(control=a, candidate=b, lower_tokens_per_pass=lower_tokens,
                qualify_for_fresh_trial=advance, **result)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("candidate", type=Path)
    parser.add_argument("--replay", action="store_true")
    args = parser.parse_args()
    require(digest((ROOT / "brief-options.patch").read_bytes()) == PATCH, "experiment patch changed")
    path = ROOT / "repair-4b.ndjson"
    require(digest(path.read_bytes()) == ARCHIVE[4][0], "control changed")
    print("Candidate", digest(args.candidate.read_bytes()))
    groups = [records(p, comparisons=True) for p in (path, args.candidate)]
    if args.replay:
        for group in groups:
            replay(group)
    print(json.dumps(compare(*groups), sort_keys=True))


if __name__ == "__main__":
    main()
