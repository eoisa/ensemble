"""Local Qwen experiment for a deliberately narrow analytical tool."""
import hashlib
import json
from pathlib import Path
import subprocess as sp


CASES = (
    ("change", True, "Make onboarding better."),
    ("change", True, "Use the activation tool to compare the onboarding cohorts before delegating. Improve the invitation flow and confirm behavior."),
)


def configure(env, root):
    name = Path(env["ENSEMBLE_CONFIG"])
    data = json.loads(name.read_text())
    if not data["demo"] or not env["ENSEMBLE_TEST_NAMESPACE"] or len(data["workspaces"]) != 2:
        raise RuntimeError("expected only the disposable local pilot workspaces")
    module = root / ".local/inference/activation.wasm"
    entry = json.loads(sp.check_output(["ensemble", "tools", "example", module], env=env))
    if entry["spec"]["sha256"] != hashlib.sha256(module.read_bytes()).hexdigest():
        raise RuntimeError("local module changed")
    data["workspaces"][0]["tools"] = [entry]
    name.write_text(json.dumps(data))
    sp.run(["ensemble", "sync"], env=env, check=True)
    return entry["spec"]


def catalog(env, policy):
    current, = json.loads(sp.check_output(["ensemble", "tools"], env=env))
    peer = dict(env, ENSEMBLE_PROFILE="juniper/alex")
    if json.loads(sp.check_output(["ensemble", "tools"], env=peer)):
        raise RuntimeError("tool visible outside workspace")
    if current != dict(policy, id=current["id"]):
        raise RuntimeError("unexpected tool projection")
    for identity, key in [(env, "0" * 64), (peer, current["id"])]:
        call = sp.run(["ensemble", "run", "--device", "--tool", key, "Do not grant."],
                      env=identity, capture_output=True, timeout=15)
        if not call.returncode or b"403" not in call.stderr:
            raise RuntimeError("wrong digest or audience did not fail closed")
    return current


def account(cli, detail, tool, out, number, focused=False):
    mission = detail["mission"]
    grant, = mission["tools"]
    rows = [a for a in detail["artifacts"] if a["kind"] == "tool"]
    if grant["id"] != tool["id"]:
        raise RuntimeError("tool selection changed")
    if not rows and not grant.get("attempts"):
        return dict(invoked=False)
    item, = rows
    claim = item["tool"]
    if (item["id"] != grant["result"] or item["task"] != grant["task"]
            or claim["input"] != grant["input"] or claim["id"] != tool["id"]
            or any(claim[k] != v for k, v in tool.items()) or claim["attempt"] != 1
            or claim["requestedBy"] != grant["requestedBy"] or item["author"] == grant["requestedBy"]
            or claim["requesterRole"] not in tool["roles"] or claim["parent"] != grant["parent"]
            or claim["values"] != [600, 210, 6500, 400, 260, 3500]):
        raise RuntimeError("incorrect tool receipt")
    issued = cli("inputs", item["author"])
    if (issued["snapshot"] != claim["input"] or issued["mission"] != mission["id"]
            or issued["provider"] != "local/wasi-tool-activation"
            or any(issued.get(k) for k in ("request", "direct", "artifacts", "messages", "children"))):
        raise RuntimeError("excess tool authority")
    body = item["body"].encode()
    records = json.loads((out / f"{number}-requests.json").read_text())
    origin, = [r for r in records if r["attempt"] == grant["requestedBy"]]
    reads = [r for r in records if r["request"].get("tools")]
    expected = dict(artifact=item["id"], bytes=len(body), sha256=hashlib.sha256(body).hexdigest())
    if (origin["task"] != grant["parent"] or origin["request"].get("tools") or
            (focused and reads) or
            (not focused and not any(r["task"] == origin["task"] for r in reads)) or
            any(r["request"]["tools"] != [expected] or r["firstObservation"] for r in reads)):
        raise RuntimeError("returned counts did not reach authorized model requests")
    return dict(invoked=True, requester=claim["requesterRole"], requests=len(reads),
                input=claim["input"], module=claim["sha256"], values=claim["values"])


def assess(rows):
    for row in rows:
        print("Analysis", row["case"], row["analysis"], flush=True)
    if any(row["outcome"] != "verified change" for row in rows) or not rows[1]["analysis"]["invoked"]:
        raise RuntimeError("did not verify both changes and the requested analysis")

# This trial runs only in the freshly initialized, synthetic demo above.
# Promotion and separate consent are scripted operator decisions. The two
# model decisions (request and acceptance) are real, and both are required.
REPEAT_GOAL = ("Use the activation tool to compare missed first projects for direct and invited users. "
               "Ask another team to independently repeat the activation counts. "
               "Then deliver a short report without waiting for their reply.")


def repeat(env, out, tool, verify_requests, required=False):
    if not env["ENSEMBLE_TEST_NAMESPACE"] or not json.loads(Path(env["ENSEMBLE_CONFIG"]).read_text())["demo"]:
        raise RuntimeError("expected an isolated demonstration")

    def cli(*args):
        return json.loads(sp.check_output(["ensemble", *args], env=env, timeout=30))

    def run(number, *args):
        mission = cli("run", "--device", "--tool", tool["id"], *args)["id"]
        try:
            sp.run(["ensemble", "watch", mission], env=env, stdout=sp.DEVNULL,
                   stderr=sp.PIPE, timeout=240, check=False)
        except sp.TimeoutExpired:
            cli("stop", mission)
        d = cli("status", mission)
        (out / f"{number}.json").write_text(json.dumps(d, indent=2))
        m = d["mission"]
        if (m["state"] != "delivered" or m["deliverable"] != "report" or m.get("publish")
                or m.get("spent") or m.get("held") or d.get("effects") or m["revision"] != 1):
            raise RuntimeError("mission did not deliver a read-only report")
        calls = verify_requests(cli, mission, d, out / f"{number}-requests.json")
        measured = account(cli, d, tool, out, number, focused=number == 2)
        value, = cli("analysis", mission)["items"]
        if (not measured["invoked"] or value["requests"] != measured["requests"] or
                m.get("crossCheck") != value.get("crossCheck") or not value.get("crossCheck")):
            raise RuntimeError("lead did not record an independent check")
        print(f"Mission {number} · {calls['approved']} Qwen turns · {measured['requests']} "
              "approved requests containing the full result", flush=True)
        return d, value, measured

    existing = {m["id"] for m in cli("status")["missions"] or []}
    flags = ["--require-check"] if required else ["--team-only", "--report"]
    print("Required request" if required else "Plain-language request", flush=True)
    first, a, original = run(1, *flags, REPEAT_GOAL)
    source = first["mission"]
    if source.get("requireCheck", False) != required or (required and a["counts"]["body"] not in source["result"]):
        raise RuntimeError("required evidence was not attached to the report")
    c = a["crossCheck"]
    post = c["post"]
    thread = source["topic"]
    proposal, = [p for p in cli("forum", "--thread", thread)["discussion"]["posts"] if p["id"] == post]
    if (proposal["route"] != "local" or proposal["allowAgents"] or proposal["held"]
            or proposal["checkRequest"]["artifact"] != a["counts"]["artifact"]
            or proposal["checkRequest"]["tool"] != tool["id"] or proposal["agentSnapshot"] != tool["snapshot"]
            or any(str(n) in proposal["text"] for n in original["values"])
            or c["state"] != "proposed" or c["origin"] != source["id"] or c["thread"] != thread):
        raise RuntimeError("invalid proposal or unexpected data")
    # The second mission cannot preempt the human review.
    denied = sp.run(["ensemble", "run", "--device", "--tool", tool["id"], "--repeat", post],
                    env=env, capture_output=True, timeout=15)
    if not denied.returncode or b"404" not in denied.stderr:
        raise RuntimeError("adoption before approval did not fail closed")
    approval = cli("share-request", source["id"], post, "Repeat the synthetic cohort counts.")
    if (approval != dict(id=post, state="released") or {m["id"] for m in cli("status")["missions"]} != existing | {source["id"]}
            or cli("analysis", source["id"])["items"][0]["crossCheck"]["state"] != "shared"):
        raise RuntimeError("promotion launched work or approval not recorded")
    second, b, copy = run(2, "--repeat", post)
    dest = second["mission"]
    result = b["crossCheck"]
    if (dest["id"] == source["id"] or dest["repeatPost"] != post or dest["slots"] != 1
            or second["counts"]["accepted"] != 2 or len(second["tasks"]) != 2 or dest["deviceTurns"] != 1
            or result["state"] != "agreed" or result["post"] != post or result["origin"] != source["id"]
            or result["original"] != a["counts"]["artifact"] or result["result"] != b["counts"]["artifact"]
            or result["original"] == result["result"] or copy["requests"] != 0
            or any(copy[k] != original[k] for k in ("input", "module", "values"))
            or "identical counts" not in dest["result"] or b["counts"]["body"] not in dest["result"]):
        raise RuntimeError("comparison not supported by both receipts")
    request, = json.loads((out / "2-requests.json").read_text())
    size = len(proposal["text"].encode())
    if (request["issued"] != [post] or request["request"]["forum"] != [dict(id=post, bytes=size, total=size)]
            or any(request["request"].get(k) for k in ("files", "tools", "measurements"))):
        raise RuntimeError("comparison received extra context")
    answer = sp.check_output(["ensemble", "ask", dest["id"], "Did the repeated counts agree?"], env=env, timeout=30).decode()
    if "identical counts" not in answer or result["result"] not in answer:
        raise RuntimeError("missing comparison in the human response")
    replies = cli("analysis", source["id"])["items"][0].get("replies")
    if replies != [dict(mission=dest["id"], revision=1, state="delivered", outcome="agreed")]:
        raise RuntimeError("operator could not trace the comparison from the source")
    record = dict(required=required, leadTurns=[source["deviceTurns"], dest["deviceTurns"]],
                  analysisRequests=[a["requests"], b["requests"]], approvedPosts=1,
                  program=copy["module"], inputs=copy["input"], counts=copy["values"], result=result["state"])
    (out / "summary.json").write_text(json.dumps(record, indent=2))
    print("Both independent tool executions agreed. No external traffic.", flush=True)
