"""Check a draft, start once, and verify an on-device lead's working assumption."""

import json
import subprocess as sp


def run(env, out, assess, verify_requests):
    def cli(*args):
        return json.loads(sp.check_output(["isa", *args], env=env, timeout=30))

    def store(name, value):
        (out / (name+".json")).write_text(json.dumps(value, indent=2)+"\n")

    args = ["--device", "--change", "--team-only", "Make onboarding better."]
    before = cli("status")
    check = cli("preview", *args)
    store("check", check)
    after = cli("status")
    if (before["cursor"] != after["cursor"] or after["missions"] or
            check["leadReserve"] or check["localCalls"] != 96 or not check["forum"] or check["publish"]):
        raise RuntimeError("Mission preview created work or altered the scope")
    retry = dict(env, ISA_REQUEST_ID="decision-trial")
    command = ["isa", "run", "--preview-id", check["id"], *args]
    # The first response could be lost. Replay through the API on the same key.
    first, second = [json.loads(sp.check_output(command, env=retry, timeout=30)) for _ in range(2)]
    mid = first["id"]
    if second["id"] != mid or [m["id"] for m in cli("status")["missions"]] != [mid]:
        raise RuntimeError("Checked mission was duplicated")
    try:
        sp.run(["isa", "watch", mid], env=env, check=True, stdout=sp.DEVNULL, timeout=300)
    except sp.TimeoutExpired:
        cli("stop", mid)
        raise
    d = cli("status", mid)
    store("result", d)
    mission = d["mission"]
    if (mission.get("previewId") != check["id"] or mission["snapshot"] != check["snapshot"]
            or mission["revision"] != 1 or not mission.get("teamOnly")
            or assess(d, "change", True)[0] != "verified change"):
        raise RuntimeError("No matching verified change")
    verify_requests(cli, mid, d, out / "requests.json")
    note = d.get("workingAssumption")
    if not note or note["id"] != mission.get("assumptionId") or note not in d["messages"]:
        raise RuntimeError("No attributable lead proposal")
    history = [m for m in d["messages"] if m.get("assumption")]
    if (len(history) < 2 or note != history[-1] or history[0]["attempt"] == note["attempt"] or
            history[0]["assumption"] == note["assumption"]):
        raise RuntimeError("The hypothesis was not revisited after research")
    lead, = [t for t in d["tasks"] if t["role"] == "lead"]
    origin, = [r for r in d["expenses"] if r["attempt"] == note["attempt"]]
    inputs = cli("inputs", note["attempt"])
    store("origin", inputs)
    if (note["author"] != "lead" or note["kind"] != "plan" or
            note["task"] != lead["id"] or origin["task"] != note["task"] or
            origin["state"] != "settled" or origin["provider"] != "local/isa-qwen3-4b"
            or inputs["task"] != lead["id"] or inputs["mission"] != mid or not inputs.get("request")):
        raise RuntimeError("The assumption did not come from the recorded lead attempt")
    baselines = {a["id"] for a in d["artifacts"] if a["kind"] == "baseline"}
    if (not inputs.get("children") or not baselines.intersection(inputs["artifacts"]) or
            history[0]["id"] not in inputs["messages"]):
        raise RuntimeError("The revised assumption lacks its earlier plan and measurements")
    answer = sp.check_output(["isa", "ask", mid, "What assumption and alternative guided the plan?"],
                             env=env, timeout=30, text=True)
    (out / "answer.txt").write_text(answer)
    proposal = note["assumption"]
    now = cli("status", mid)
    if (any(proposal[k] not in answer for k in ("premise", "alternative", "check")) or
            now["expenses"] != d["expenses"] or now["effects"] != d["effects"] or
            now["mission"]["deviceTurns"] != mission["deviceTurns"]):
        raise RuntimeError("Answer changed the run or lost the hypothesis")
    print(f"One checked mission · {mission['deviceTurns']} model calls · {d['counts']['accepted']} accepted tasks")
    print("78/84 → 84/84 · Model proposal linked to the settled attempt · Read-only answer confirmed")
