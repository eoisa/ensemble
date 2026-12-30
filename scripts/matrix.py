"""Measure real progress on a bounded, exhaustive three-person invitation queue."""

import hashlib
import json
from pathlib import Path
import subprocess as sp
import time


def definition(days, seconds):
    # Sort in the product. Derive the expected winner from comparisons,
    # including the losing tie for the last person to join the queue.
    axes = []
    for name in ("last", "first", "second"):
        axes.extend([dict(name=name + "Days", range=[1, days]),
                     dict(name=name + "Tier", range=[0, 1])])
    axes += [dict(name="available", range=[1, 2]), dict(name="verified", values=[True, False])]

    def ahead(name):
        return [[dict(left="lastTier", op="gt", right=name + "Tier")],
                [dict(left="lastTier", op="eq", right=name + "Tier"),
                 dict(left="lastDays", op="gt", right=name + "Days")]]

    either = ahead("first") + ahead("second")
    wins = [a + b for a in ahead("first") for b in ahead("second")]
    wins += [a + [dict(left="available", op="eq", value=2)] for a in either]
    rules = [[dict(left="verified", op="eq", value=True)] + rule for rule in wins]
    source = """function invite(days, tier, firstDays, firstTier, secondDays, secondTier, seats, verified) {
  const people = [
    {days: firstDays, tier: firstTier, order: 0},
    {days: secondDays, tier: secondTier, order: 1},
    {days, tier, order: 2}
  ];
  people.sort((a, b) => b.tier - a.tier || b.days - a.days || a.order - b.order);
  const selected = people.slice(0, seats).some(person => person.order === 2);
  return verified && selected;
}
"""
    return dict(name="Last invitation in a three-person queue", base="queue-v1",
                brief="Select by membership tier and days waiting. Earlier applicants win ties. "
                      "Check whether the last applicant is selected and verified.",
                files={"queue.js": source}, path="queue.js", function="invite", jobs=4,
                cases=32 * days**3, authorized=True,
                provenance="Synthetic queues covering every tier, waiting time, seat count and verification status",
                matrix=dict(axes=axes, anyOf=rules, allow=[2, 1, 1, 0, 1, 0, 1, True],
                            deny=[2, 1, 2, 1, 2, 1, 2, True], jobSeconds=seconds))


def prepare(env, out, sustained):
    data = definition(78 if sustained else 10, 3600 if sustained else 60)
    if sustained:
        # Only the disposable northstar workspace opts into the exact job.
        cfg = Path(env["ISA_CONFIG"])
        current = json.loads(cfg.read_text())
        module = Path(env["ISA_EVALUATOR"])
        settings = dict(cases=data["cases"], jobSeconds=3600, workerSeconds=3600 * data["jobs"])
        tenant = next(w for w in current["workspaces"] if w["tenant"] == "evaluation-northstar")
        tenant["evaluator"] = dict(module=str(module), sha256=hashlib.sha256(module.read_bytes()).hexdigest(),
                                   matrix=settings)
        cfg.write_text(json.dumps(current))
        sp.run(["isa", "sync"], env=env, check=True, timeout=30)
    path = out / "matrix.ndjson"
    path.write_text(json.dumps(data, separators=(",", ":")) + "\n")
    return path


def exercise(path, sustained, run, save, require):
    duration = 1800 if sustained else 1
    offset = 15 if sustained else 1
    target = 3
    jobs = 4
    src = save("source.json", run("corpus", "import", str(path)))
    manifest = src["manifest"]
    require(manifest == run("corpus", "check", str(path)), "registration changed")
    digest = manifest["digest"]
    limit = manifest["jobSeconds"]
    cases = manifest["cases"]
    print(f"Starting {cases:,} real input combinations on {jobs} workers. "
          f"Predeclared {target} active for {duration} s starting at +{offset} s.", flush=True)
    params = ["run", "--corpus", src["id"], "--measure", str(target),
              "--seconds", str(duration), "--after", str(offset)]
    title = "Check eligibility for an invitation"
    run(*params, title, failure="400")
    started = time.monotonic()
    mid = run(*params, "--matrix-id", digest, title)["id"]
    initial = save("issued.json", run("status", mid)["mission"])
    plan = initial["measurement"]["id"]
    require(initial["corpus"]["digest"] == digest, "matrix changed")
    run("status", mid, failure="404", profile="juniper/alex")
    other = "juniper/alex"
    for _ in range(100):
        if run("status", mid)["counts"]["leased"] == jobs:
            break
        time.sleep(0.1)
    else:
        raise RuntimeError("no concurrent reservations")
    start = time.monotonic()
    peer = run("run", "Make onboarding better.", profile=other)["id"]
    run("watch", peer, output="peer.log", seconds=120, profile=other)
    peer_time = time.monotonic() - start
    require(len(run("status", peer, profile=other)["effects"]) == 4, "peer mission incomplete")
    require(run("status", mid)["mission"]["state"] == "running",
            "the second customer did not finish during evaluation")
    print(f"Second workspace delivered in {peer_time:.3f}s including CLI polling", flush=True)
    run("watch", mid, output="run.log", seconds=limit+120)
    wall = time.monotonic() - started
    detail = run("status", mid)
    m = detail["mission"]
    want = dict(jobs=jobs, passing=jobs, cases=cases, passed=cases)
    require(m["state"] == "delivered" and m["measurement"]["id"] == plan and
            m["tally"] == want and m["spent"] == m["held"] == 0 and not m["forum"] and
            not m["publish"] and not detail["effects"] and detail["counts"]["accepted"] == jobs + 1,
            "incomplete matrix or unexpected effect")
    save("latencies.json", dict(firstMission=wall, otherMission=peer_time))
    print(f"All combinations matched in {wall:.3f}s including CLI polling", flush=True)
    for mode in ("elapsed", "planned"):
        flags = ["--planned"] if mode == "planned" else []
        key = ["--plan-id", plan] if flags else []
        result = save(mode + ".json", run("activity", *flags, mid))["summary"]
        trace = path.parent / (mode + ".ndjson")
        run("intervals", *flags, mid, output=trace.name)
        record = run("capacity", "recount", "--corpus", str(path), *key, str(trace))
        require(record["result"] == result and result["coverage"]["finished"] == want
                and result["coverage"]["complete"] and result["meanWorkersOnModels"] == 0
                and result["peakActive"] <= jobs, "inconsistent activity evidence")
        if flags:
            require(result["window"]["target"] == target and result["window"]["durationNs"] == duration * 10**9,
                    "changed target")
        print(f"{mode} · {result['window']['durationNs']/1e9:.3f}s · peak {result['peakActive']} · "
              f"mean {result['averageActive']:.3f} · minimum {result['minimumActive']} · "
              f"below target {result['belowTargetNs']/1e9:.6f}s", flush=True)
    print("Independently replaying every combination outside the service", flush=True)
    replay = ["corpus", "replay", "--workers", str(jobs), "--plan-id", plan]
    run(*replay, str(path), str(trace), failure="requires --matrix-id")
    proof = run(*replay, "--matrix-id", digest, str(path), str(trace), seconds=limit+120)
    require(proof["result"] == result and proof["source"] == "replayed_grades_unverified_timing",
            "different offline grade")
    save("replayed.json", proof)
    print(f"{cases:,} checks passed twice. Predeclared overlap met: {result['meetsOverlap']}", flush=True)
