"""Audit the two proposals and their combination on a fixed question set."""
import argparse
import json
from pathlib import Path

import field_study as study
from mission_bench import digest, plan, replay, require

ROOT = study.brief.ROOT
QUESTIONS = "9f9c593356806623270a149ee0a619490d48690706b73537117fd7383b578623"
ARCHIVE = {
    "control": (
        "ccb82bbc05b095987ccc1e65d67070df721cc24b0c1093128f81bb7e0026a75f",
        "afceb04b034a7a4f1b8ccb947cb2b394c6e73d2e9d48caf994a5ff2203cd04b7",
    ),
    "forum": (
        "cc70fdcffb949316815cab9497d53e271d5273fde9a3a172abee395f5ac8d971",
        "a466d9b6956e080a2c7679f1dc8d07c97f09dcf8ff7968c9a62c586be84f7405",
    ),
    "brief": (
        "b97bc1a16c3667191ef458bf7ac7089fe9318384f4ed6e066fdf1de55310b313",
        "800654ea6e97f85df36303e3960d8e381123c2ee1eccab077fe44b41f77316df",
    ),
    "joint": (
        "9a867ea4036bb79e7b6e669c2979efd5ad2e8fabe1f5fcd651c5ceb3451f3d91",
        "9e7f95335a36645e68bb2202b4526b1f6d94e3117319d4a58c8575f8800b56c1",
    ),
}


def check(name, pin):
    path = ROOT / name
    raw = path.read_bytes()
    require(digest(raw) == pin, "unexpected file digest for " + name)
    return path, raw


def archive(recompute):
    check("forum-local.patch", study.forum.PATCH)
    check("brief-options.patch", study.brief.PATCH)
    settings, identity = plan(fieldwork=True)
    require(identity == QUESTIONS and len(settings) == 32, "unexpected question schedule")
    trials = {}
    for key, (outcomes, posts) in ARCHIVE.items():
        name = "field-" + key
        path, _ = check(name + ".ndjson", outcomes)
        _, traffic = check(name + "-posts.ndjson", posts)
        rows = study.read(path)
        require(len(rows) == len(settings), "incomplete trial")
        trials[key] = (rows, study.forum.summary(rows, traffic))
        if recompute:
            print(key)
            replay(rows)
    return trials


def joint_decision(trials, joint):
    repair = study.decision("brief", trials["control"], joint)
    discussion = study.decision("forum", trials["brief"], joint)
    old = study.brief.summarize(trials["brief"][0])
    new = repair["candidate"]
    keep = (new["passed"] >= old["passed"] and not new["reserve_failures"]
            and new["tokens"] * old["passed"] * 20 <= old["tokens"] * new["passed"] * 21)
    return dict(repair=repair, discussion=discussion, overall=keep,
                use_both=keep and repair["passes_reserved_trial"] and discussion["passes_reserved_trial"])


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--replay", action="store_true")
    parser.add_argument("--joint", type=Path, nargs=2, metavar=("ROWS", "TRAFFIC"))
    args = parser.parse_args()
    trials = archive(args.replay)
    for proposal in ("brief", "forum"):
        score = study.decision(proposal, trials["control"], trials[proposal])
        print(proposal, json.dumps(score, sort_keys=True))
        require(score["passes_reserved_trial"] is True,
                "different decision for the " + proposal + " trial")
    combined = joint_decision(trials, trials["joint"])
    print("joint", json.dumps(combined, sort_keys=True))
    require(combined["repair"]["candidate"]["passed"] == 28 and
            combined["discussion"]["passes_reserved_trial"] is True and
            combined["overall"] is False and combined["use_both"] is False,
            "different decision for the combined trial")
    if args.joint:
        outcomes, traffic = args.joint
        rows = study.read(outcomes)
        joint = rows, study.forum.summary(rows, traffic.read_bytes())
        if args.replay:
            replay(rows)
        print("additional", json.dumps(joint_decision(trials, joint), sort_keys=True))


if __name__ == "__main__":
    main()
