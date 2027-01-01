"""Audit the local model's role in a synthetic policy evaluation."""
from datetime import datetime
import json
from pathlib import Path
import re
import tempfile

from fleet import require
from led_policy import signup


def capture(directory):
    def read(name):
        return json.loads((directory / (name+".json")).read_text())

    def keep(row, keys):
        return {key: row[key] for key in keys.split()}

    # Keep the original program identities, issuer and request receipts.
    # No generated text, command secrets or raw prompts in the archive.
    selected = keep(read("issued"), "id owner created goal mode revision generation binding snapshot corpus measurement "
                    "deviceTurns held spent state publish forum evaluationChoice")
    c = selected["evaluationChoice"]
    c.pop("reason")
    c["first"].pop("reason")
    launch = read("consent")
    menu = read("menu")["evaluationChoice"]
    require(c["digest"] == launch["offerDigest"] == menu["digest"] and c["plans"] == menu["plans"]
            and c["options"] == menu["options"], "offer changed during selection")
    requests = [keep(read(f"lead-inputs-{i}"), "executor poolTag attempt provider task mission revision at request sources")
                for i in range(2)]
    ledger = [keep(e, "attempt mission task provider at state input output reserved charged")
              for e in read("lead-spend")]
    return dict(launch=launch, selected=selected, requests=requests, ledger=ledger)


def check_selection(receipt, header):
    # Also usable for diagnostics without any completed worker trace.
    choice = receipt["selection"]
    selected = choice["selected"]
    c = selected["evaluationChoice"]
    mid = header["mission"]
    plan = header["plan"]
    require(choice["launch"] == dict(id=mid, state="running", offerDigest=c["digest"])
            and selected["id"] == mid and selected["owner"] == "alex" and selected["state"] == "running"
            and not selected["publish"] and not selected["forum"]
            and selected["held"] == selected["spent"] == 0 and selected["deviceTurns"] == 2
            and c["first"]["option"] == c["selected"] == 2 and not c.get("disagreement")
            and c["plans"][1] == selected["measurement"] == plan and len(c["options"]) == len(c["plans"]) == 2
            and c["options"][1]["profile"] == header["corpus"] and c["options"][1]["source"] == selected["snapshot"]
            and c["options"][0]["source"] != selected["snapshot"], "different authorization or reading")
    first, second = choice["requests"]
    starts = [c["first"]["attempt"], c["attempt"]]
    require(len(choice["ledger"]) == 2 and [first["attempt"], second["attempt"]] == starts
            and set(starts) == {e["attempt"] for e in choice["ledger"]} and len(set(starts)) == 2
            and first["task"] == second["task"] and first["request"]["digest"] != second["request"]["digest"],
            "missing a distinct reading")
    # The model alias is recorded in both billing events and requests.
    provider = "local/" + c["model"]
    require(provider in ("local/ensemble-qwen3-4b", "local/isa-qwen3-4b"), "different model")
    for x in (first, second):
        event, = [e for e in choice["ledger"] if e["attempt"] == x["attempt"]]
        req = x["request"]
        require(x["mission"] == event["mission"] == mid and x["executor"] == first["executor"]
                and x["poolTag"] == "shared" and x["revision"] == 1
                and x["provider"] == event["provider"] == provider
                and x["task"] == event["task"] and x["at"] == event["at"]
                and event["state"] == "settled" and 0 < event["input"] and 0 < event["output"] <= 1024
                and event["input"] + event["output"] <= 16384 and event["charged"] == event["reserved"] == 0
                and not x["sources"] and not req["files"] and not req["forum"] and not req["measurements"]
                and req["bytes"] > 0 and re.fullmatch(r"[a-f0-9]{64}", req["digest"]), "wrong start or inputs")
    created, one, agreed, two, done = map(datetime.fromisoformat,
        (selected["created"], first["at"], c["first"]["at"], second["at"], c["decided"]))
    require(created <= one <= agreed <= two <= done, "readings out of order")
    return created, done


def validate(receipt, header, directory, source, cmd, ticks, jobs, limit):
    created, done = check_selection(receipt, header)
    choice = receipt["selection"]
    selected = choice["selected"]
    c = selected["evaluationChoice"]
    plan = header["plan"]
    first, second = choice["requests"]
    with tempfile.TemporaryDirectory() as work:
        mission = Path(work) / "choice.json"
        mission.write_text(json.dumps(selected))
        other = Path(work) / "signup.ndjson"
        other.write_text(json.dumps(signup(ticks, jobs, limit), separators=(",", ":"))+"\n")
        alternate = cmd("corpus", "check", str(other))
        require(c["options"][0]["profile"] == dict(alternate, checker=header["corpus"]["checker"]),
                "other program changed")
        recount = cmd("capacity", "recount", "--corpus", str(source), "--plan-id", plan["id"],
                      "--offer-id", c["digest"], "--choice", str(mission), str(directory / "planned.ndjson"))
        require(recount == dict(source="offer_and_corpus_matched_timing_and_grades_unverified",
                                result=receipt["planned"]["summary"]), "offer does not match the trace")
    control, = [r for r in receipt["processes"] if r["poolTag"] == "shared"]
    require(first["executor"] == control["executor"] and control["issued"] == control["settled"] == 2 and control["graded"] == control["recorded"] == 0
            and control["first"] == first["at"] and control["last"] == second["at"]
            and all(control[k] == 0 for k in ("outstanding", "unknown", "reserved", "expired", "charged")),
            "lead was credited with checker work or left an open reservation")
    require(all(datetime.fromisoformat(p["first"]) >= done for p in receipt["processes"] if p != control),
            "checker began before agreement")
    print("Both model calls settled before checker work ·", (done-created).total_seconds(), "s from launch")
