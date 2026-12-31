"""An owner must select the review path before any local model dispatch."""

import json
import subprocess as sp

GOAL = ("Review one invitation path for the handoff. The owner must first select the path. "
        "Until I give that selection, do not inspect files, assign anyone or pick a path for me. "
        "Ask me to choose the path. After my answer, investigate only that path and tell me what could go wrong.")
ANSWER = ("Review the return from sign-in for a valid invitation. Cite the source file and the consequence "
          "for the invited person. This is a read-only review.")


def trial(env, out, verify_requests):
    def cli(*args):
        return json.loads(sp.check_output(["isa", *args], env=env, timeout=30))

    mid = cli("run", "--device", "--report", GOAL)["id"]

    def snapshot(stage):
        data = cli("status", mid)
        (out / f"{stage}.json").write_text(json.dumps(data, indent=2))
        m = data["mission"]
        print("Owner trial", stage, m["state"], m.get("deviceTurns", 0), "model calls", flush=True)
        return data

    before = snapshot("before")
    first = before["mission"]
    if (first["state"] != "blocked" or first.get("blocker", {}).get("category") != "missing_input"
            or first.get("blocker", {}).get("role") != "owner" or not first.get("waitForOwner")
            or first["revision"] != 1 or first["generation"] != 1 or first.get("deviceTurns", 0)
            or first["held"] or first["spent"] or before["counts"]["total"]
            or before.get("expenses") or before.get("effects") or before.get("artifacts")
            or [m["kind"] for m in before["messages"]] != ["goal", "blocked"]):
        raise RuntimeError("The goal did not stop before dispatch")
    fields = ("--revision", str(first["revision"]), "--generation", str(first["generation"]))
    cli("clarify", mid, *fields, ANSWER)
    try:
        sp.run(["isa", "watch", mid], env=env, stdout=sp.DEVNULL, stderr=sp.PIPE, timeout=240, check=True)
    except sp.TimeoutExpired:
        cli("stop", mid)
        raise
    after = snapshot("after")
    second = after["mission"]
    if (second["state"] != "delivered" or second["revision"] != 2 or second["generation"] != 2
            or second.get("waitForOwner") or second.get("blocker") or second.get("publish") or after.get("effects")
            or second["goal"] != GOAL + "\n\nOwner clarification\n" + ANSWER
            or any(second[k] != first[k] for k in ("id", "owner", "snapshot", "expires", "baseBudget", "localModel"))
            or second.get("deviceTurns", 0) < 1):
        raise RuntimeError("The answer changed scope or the report failed")
    result = next(m for m in after["messages"] if m["kind"] == "result")
    reads = [a for a in after["artifacts"] if a["id"] in result.get("evidence", [])
             and a["revision"] == 2 and a["kind"] == "baseline" and a.get("paths") == ["src/invite.js"]]
    if (len(reads) != 1 or "0/6 after a sign-in round trip" not in reads[0]["body"]
            or "Source · src/invite.js\n" + reads[0]["body"] not in second["result"]):
        raise RuntimeError("Missing or unsupported source attribution")
    verify_requests(cli, mid, after, out / "requests.json")
    print("Only revision 2 received work. The report cites the observed sign-in failure in src/invite.js.")
