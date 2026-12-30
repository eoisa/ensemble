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
    name = Path(env["ISA_CONFIG"])
    data = json.loads(name.read_text())
    if not data["demo"] or not env["ISA_TEST_NAMESPACE"] or len(data["workspaces"]) != 2:
        raise RuntimeError("expected only the disposable local pilot workspaces")
    module = root / ".local/inference/activation.wasm"
    entry = json.loads(sp.check_output(["isa", "tools", "example", module], env=env))
    if entry["spec"]["sha256"] != hashlib.sha256(module.read_bytes()).hexdigest():
        raise RuntimeError("local module changed")
    data["workspaces"][0]["tools"] = [entry]
    name.write_text(json.dumps(data))
    sp.run(["isa", "sync"], env=env, check=True)
    return entry["spec"]


def catalog(env, policy):
    current, = json.loads(sp.check_output(["isa", "tools"], env=env))
    peer = dict(env, ISA_PROFILE="juniper/alex")
    if json.loads(sp.check_output(["isa", "tools"], env=peer)):
        raise RuntimeError("tool visible outside workspace")
    if current != dict(policy, id=current["id"]):
        raise RuntimeError("unexpected tool projection")
    for identity, key in [(env, "0" * 64), (peer, current["id"])]:
        call = sp.run(["isa", "run", "--device", "--tool", key, "Do not grant."],
                      env=identity, capture_output=True, timeout=15)
        if not call.returncode or b"403" not in call.stderr:
            raise RuntimeError("wrong digest or audience did not fail closed")
    return current


def account(cli, detail, tool, out, number):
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
            not any(r["task"] == origin["task"] for r in reads) or
            any(r["request"]["tools"] != [expected] or r["firstObservation"] for r in reads)):
        raise RuntimeError("returned counts did not reach authorized model requests")
    return dict(invoked=True, requester=claim["requesterRole"], requests=len(reads),
                input=claim["input"], module=claim["sha256"], values=claim["values"])


def assess(rows):
    for row in rows:
        print("Analysis", row["case"], row["analysis"], flush=True)
    if any(row["outcome"] != "verified change" for row in rows) or not rows[1]["analysis"]["invoked"]:
        raise RuntimeError("did not verify both changes and the requested analysis")
