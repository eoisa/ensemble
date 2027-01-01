"""Reproduce the two-replica arithmetic. No model, cluster, terminal or database."""

import json
from pathlib import Path
import subprocess as sp
import sys
import tempfile

from fleet import require
from policy_cases import board


def run(binary):
    base = Path(__file__).resolve().parents[1] / "examples" / "staging"
    policy = json.loads((base / "workspace.json").read_bytes())
    plan = json.loads((base / "plan.json").read_bytes())
    workspace, = policy["workspaces"]
    del workspace["routes"], workspace["sandbox"]
    workspace["policy"].update(maxWorkers=26000, allowLarge=True)
    data = board(912, 33600, 3600, retries=1000)
    workspace["evaluator"] = dict(engine="cel-v1", sha256="c"*64,
                                   matrix=dict(cases=data["cases"], jobSeconds=3600, workerSeconds=124560000))
    del plan["providers"], plan["checkersClaim"]
    plan["workers"].update(slots=1300, replicas=20, matrixChildThreads=1)
    plan["database"]["connectionBudget"] = 432

    with tempfile.TemporaryDirectory() as work:
        cfg, spec, matrix = (Path(work) / name for name in ("config.json", "plan.json", "input.ndjson"))
        cfg.write_text(json.dumps(policy))
        matrix.write_text(json.dumps(data, separators=(",", ":"))+"\n")
        expected = json.loads(sp.check_output([binary, "corpus", "check", matrix], env={}))["digest"]

        def inspect(eligible, lost=2):
            spec.write_text(json.dumps(plan))
            proc = sp.run([binary, "stage-capacity", cfg, spec, matrix, "25000", str(lost)],
                          capture_output=True, timeout=30, env={})
            require((proc.returncode == 0) == eligible, "unexpected capacity exit status")
            result = json.loads(proc.stdout)
            require(result["sourceDigest"] == expected, "different source")
            return result

        candidate = inspect(False)
        other = candidate["alternative"]
        require(candidate["findings"] == ["worker_loss", "retry_allowance"] and
                candidate["current"]["allRoles"]["connections"] == 176 and
                (other["workerReplicas"], other["slotsPerWorker"]) == (52, 500), "worker loss went undetected")
        plan["database"]["connectionBudget"] = 431
        require("alternative" not in inspect(False), "ignored connection cap")
        plan["database"]["connectionBudget"] = 432
        plan["workers"].update(slots=other["slotsPerWorker"], replicas=other["workerReplicas"])
        accepted = inspect(True)
        require(not accepted["findings"] and accepted["current"] == other and
                other["allRoles"]["connections"] == 432, "layout changed on the second reading")
        rendered = json.loads(sp.check_output([binary, "stage", spec], env={"ENSEMBLE_CONFIG": str(cfg)}))
        workers, = (r["spec"] for r in rendered["items"]
                    if r["kind"] == "Deployment" and r["metadata"]["name"] == "ensemble-worker")
        container, = workers["template"]["spec"]["containers"]
        require(workers["replicas"] == 52 and any(e["name"] == "ENSEMBLE_WORKERS" and e["value"] == "500"
                for e in container["env"]), "renderer disagrees with proposed worker layout")
        print(json.dumps(candidate, indent=2))
        print("52 × 500 rendered. 25,000 slots remain after losing two replicas. No activity measured.")

        # Rehearse the full uniform interruption profile with two and
        # three failures. The third exceeds the approved retry margin.
        data = board(912, 35000, 3600, retries=1000)
        matrix.write_text(json.dumps(data, separators=(",", ":"))+"\n")
        expected = json.loads(sp.check_output([binary, "corpus", "check", matrix], env={}))["digest"]
        workspace["policy"]["maxWorkers"] = 27000
        workspace["evaluator"]["matrix"]["workerSeconds"] = 129600000
        cfg.write_text(json.dumps(policy))
        plan["workers"]["replicas"] = 54
        plan["database"]["connectionBudget"] = 448
        full = inspect(True)
        remaining = full["current"]
        require(full["workerSeconds"] == 129600000 and full["jobs"] == 35000
                and remaining["atRisk"] == 1000 and remaining["uninterrupted"] == 26000
                and remaining["allRoles"]["connections"] == 448, "full interruption profile changed")
        three = inspect(False, 3)
        require(three["current"]["uninterrupted"] == 25500 and three["findings"] == ["retry_allowance"]
                and "alternative" not in three, "unfunded third interruption")
        plan["workers"]["connections"] = 2
        plan["database"]["connectionBudget"] = 124
        small = inspect(True)
        require(small["current"]["allRoles"]["connections"] == 124, "wrong two-connection deployment")
        print("54 × 500 checked with 35,000 jobs. Losing a third replica exceeds the 1,000 retries.")

        # Model the 56-pool reserve run using pods generated directly from
        # the worker template. No credentials, real node names or cluster.
        workspace["policy"]["maxWorkers"] = 28000
        cfg.write_text(json.dumps(policy))
        plan["workers"].update(slots=500, replicas=56, connections=2)
        plan["database"]["connectionBudget"] = 128
        plan["workerMinDomains"] = 28
        reserve = inspect(True)
        require(reserve["current"]["allRoles"]["connections"] == 128 and
                reserve["current"]["uninterrupted"] == 27000, "wrong reserve arithmetic")
        rendered = json.loads(sp.check_output([binary, "stage", spec], env={"ENSEMBLE_CONFIG": str(cfg)}))
        workload, = (r for r in rendered["items"] if r["kind"] == "Deployment"
                     and r["metadata"]["name"] == "ensemble-worker")
        template = workload["spec"]["template"]
        spread, = template["spec"]["topologySpreadConstraints"]
        require(spread["minDomains"] == 28 and spread["maxSkew"] == 1
                and spread["whenUnsatisfiable"] == "DoNotSchedule", "worker spread missing")

        def observation(counts, loss, findings):
            pods = []
            for node, replicas in enumerate(counts):
                for _ in range(replicas):
                    pod = json.loads(json.dumps(template))
                    pod.update(apiVersion="v1", kind="Pod", status=dict(phase="Running",
                               conditions=[dict(type="Ready", status="True")],
                               containerStatuses=[dict(name="worker", ready=True,
                               state=dict(running=dict(startedAt="2026-12-01T10:00:00Z")))]))
                    pod["metadata"].update(namespace=plan["namespace"], uid=f"opaque-{len(pods)}",
                        name=f"ensemble-worker-demo-p{len(pods)}", ownerReferences=[dict(controller=True,
                        apiVersion="apps/v1", kind="ReplicaSet", name="ensemble-worker-demo", uid="opaque-set")])
                    pod["spec"]["nodeName"] = f"synthetic-worker-{node}"
                    pods.append(pod)
            data = json.dumps(dict(kind="List", apiVersion="v1", items=pods)).encode()
            result = sp.run([binary, "stage-capacity", cfg, spec, matrix, "25000", "--nodes", str(loss), "-"],
                            input=data, capture_output=True, timeout=30, env={})
            require((result.returncode == 0) == (not findings) and
                    b"synthetic-worker" not in result.stdout+result.stderr, "unsafe node report or status")
            row = json.loads(result.stdout)
            require(row["findings"] == findings and row["sourceDigest"] == expected
                    and "alternative" not in row, "different node placement conclusion")
            return row

        balanced = observation([2]*28, 1, [])
        require(balanced["nodes"]["slotsAboveTarget"] == 2000 and
                balanced["nodes"]["retriesAboveLoss"] == 0, "missing headroom")
        crowded = observation([3, 1]+[2]*26, 1, ["retry_allowance", "worker_spread"])
        require(crowded["nodes"]["retriesAboveLoss"] == -500 and
                crowded["current"]["atRisk"] == 1500, "missed correlated risk")
        two = observation([2]*28, 2, ["retry_allowance"])
        require(two["lostWorkerReplicas"] == 4, "failed to combine two node losses")
        print("56 × 500 on 28 synthetic nodes. One balanced loss fits. A third pod exceeds retries by 500.")


if __name__ == "__main__":
    run(Path(sys.argv[1]).resolve(strict=True))
