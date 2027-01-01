"""Two real browser launches in an isolated on-device demo."""
import json
import subprocess as sp

from selection_trial import verify_choice


def run(env, root, out):
    def raw(*args):
        return sp.check_output(["ensemble", *args], env=env, timeout=90)

    for name in ("seats", "waitlist"):
        flags = ["--waitlist", "--jobs", "48"] if name == "waitlist" else ["--jobs", "4"]
        (out / f"{name}.ndjson").write_bytes(raw("corpus", "example", *flags, "--cases", "8"))
    public = {key: env[key] for key in ("PATH", "HOME")}
    sp.run(["node", "web/scripts/selection-pilot.mjs", env["ENSEMBLE_ORIGIN"], out], env=public,
           cwd=root, check=True, timeout=600)
    launch, refusal = json.loads((out / "browser.json").read_text())
    for mid in (launch, refusal):
        d = json.loads(raw("status", mid))
        m = d["mission"]
        c = m["evaluationChoice"]

        def save(key, value):
            (out / f"{key}.json").write_text(json.dumps(value, indent=2)+"\n")

        verify_choice(d, lambda *args: json.loads(raw(*args)), save, mid)
        plans = c.get("plans", [])
        if (len(plans) != 2 or plans[0]["id"] == plans[1]["id"] or plans[0]["work"] == plans[1]["work"]
                or plans[0]["created"] != plans[1]["created"]
                or any((q["target"], q["afterSeconds"], q["durationSeconds"]) != (1, 0, 60) for q in plans)):
            raise RuntimeError("Missing or inconsistent initial commitments")
        save(mid + "-plans", plans)
        roles = [x["role"] for x in d["tasks"]]
        if mid == refusal:
            if roles != ["lead"] or c.get("selected") or m.get("corpus") or m.get("tally") or m.get("measurement"):
                raise RuntimeError("Decline authorized jobs")
            continue
        if (c["selected"] != 2 or roles.count("analyst") != 48 or roles.count("coordinator") != 2
                or roles.count("lead") != 1 or len(roles) != 51 or m["tally"]["passed"] != 384):
            raise RuntimeError("Unexpected launch or tally")
        trace = out / "trace.ndjson"
        if m["measurement"] != plans[1]:
            raise RuntimeError("Activated a different plan")
        trace.write_bytes(raw("intervals", "--planned", mid))
        live = json.loads(raw("activity", "--planned", mid))
        result = json.loads(raw("corpus", "replay", "--plan-id", plans[1]["id"], out / "waitlist.ndjson", trace))
        if (result["result"]["coverage"]["finished"] != m["tally"] or result["result"] != live["summary"]
                or result["source"] != "replayed_grades_unverified_timing"):
            raise RuntimeError("Independent grades do not agree")
        (out / "replay.json").write_text(json.dumps(result, indent=2)+"\n")
    print("Two real browser decisions · 2 coordinators · 48 analysts · 384 examples verified twice · both launch-time plans checked · no jobs on refusal")
