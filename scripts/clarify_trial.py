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
        return json.loads(sp.check_output(["ensemble", *args], env=env, timeout=30))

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
        sp.run(["ensemble", "watch", mid], env=env, stdout=sp.DEVNULL, stderr=sp.PIPE, timeout=240, check=True)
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
    return after

def investigate(env, out, verify_requests, prior):
    parent = prior["mission"]
    mid = parent["id"]
    question = ("How many invited and direct signups opened a first project within 24 hours? "
                "Check the events data, cite the source and explain what remains uncertain.")

    def cli(*args):
        return json.loads(sp.check_output(["ensemble", *args], env=env, timeout=30))

    # Repeat the same HTTP operation after discarding its first answer.
    cmd = ["ensemble", "investigate", mid, "--device", "-"]
    retry = dict(env, ENSEMBLE_REQUEST_ID="investigate_" + mid[-16:])

    def send():
        return json.loads(sp.check_output(cmd, env=retry, input=question.encode(), timeout=30))

    subject = send()["id"]
    if send()["id"] != subject or subject == mid:
        raise RuntimeError("The investigation did not have one distinct ID")
    try:
        sp.run(["ensemble", "watch", subject], env=env, stdout=sp.DEVNULL, timeout=240, check=True)
    except sp.TimeoutExpired:
        cli("stop", subject)
        raise
    before, after = cli("status", mid), cli("status", subject)
    (out / "parent.json").write_text(json.dumps(before, indent=2))
    (out / "investigation.json").write_text(json.dumps(after, indent=2))
    child = after["mission"]
    links = [m for m in before["messages"] if m.get("investigation") == subject]
    if (before["mission"] != parent or len(links) != 1
            or child["investigationOf"] != {k: parent[k] for k in ("id", "revision", "generation")}
            or any(parent[k] != child[k] for k in ("owner", "snapshot", "baseBudget", "localModel"))
            or child["revision"] != 1 or child["generation"] != 1 or child["goal"] != question
            or child["deliverable"] != "report" or child["state"] != "delivered"
            or any(child.get(k) for k in ("tools", "topic", "publish", "forum", "context", "candidate", "spent", "held"))
            or after["effects"] or not child.get("deviceTurns")):
        raise RuntimeError("Broken linkage, changed authorization or incomplete report")
    previous = {item["id"] for item in prior["artifacts"]}
    for bill in after["expenses"]:
        inputs = cli("inputs", bill["attempt"])
        if inputs.get("sources") or inputs.get("direct") or previous.intersection(inputs.get("artifacts") or []):
            raise RuntimeError("Prior evidence or board context was exposed")
    message = next(m for m in after["messages"] if m["kind"] == "result")
    reads = [a for a in after["artifacts"] if a["id"] in message.get("evidence", [])
             and a["kind"] == "baseline" and a.get("paths") == ["events.csv"]]
    if (len(reads) != 1 or "390/600" not in reads[0]["body"] or "140/400" not in reads[0]["body"]
            or "Source · events.csv\n" + reads[0]["body"] not in child["result"]):
        raise RuntimeError("The new report did not cite the observed cohorts")
    turns = verify_requests(cli, subject, after, out / "investigation-requests.json")
    print("New report", turns["approved"], "model calls. One link after two submissions.")
    print("The original stayed unchanged. New observations confirmed 140/400 and 390/600.")
