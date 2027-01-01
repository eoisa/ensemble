"""Count lead-initiated stops without archiving prompts or agent messages."""
import argparse
from collections import Counter
import json
from pathlib import Path

from mission_bench import canonical, digest, records, require


def capture(rows, folders, size):
    out = []
    for _, row in rows:
        key = row["name"] + ("-board" if row["forum"] else "-quiet")
        files = [root / key / "detail.json" for root in folders]
        source, = [f for f in files if f.is_file()]
        detail = json.loads(source.read_bytes())
        m = detail["mission"]
        require(m["localModel"] == f"ensemble-qwen3-{size}b" and m["mode"] == "local"
                and m["deviceTurns"] == row["calls"], "different mission profile")
        require((m["state"] == "blocked") == (row["result"] == "blocked"), "different stop")
        if m["state"] != "blocked":
            continue
        lead, = [t for t in detail["tasks"] if t["role"] == "lead" and t["mission"] == m["id"]
                 and t["revision"] == m["revision"]]
        last = detail["events"][-1]
        decision = last["kind"] == "conversation.blocked" and last["detail"] == "lead"
        safety = (m.get("blocker") or {}).get("category") == "safety"
        out.append(dict(name=row["name"], lead=decision, safety=safety, turn=lead["turn"]))
    return out


def audit(rows, data):
    pending = [row for _, row in rows if row["result"] == "blocked"]
    counts = Counter()
    for stop, row in zip(data, pending, strict=True):
        require(set(stop) == {"name", "lead", "safety", "turn"} and stop["name"] == row["name"]
                and type(stop["turn"]) is int and 0 <= stop["turn"] <= row["calls"]
                and type(stop["lead"]) is bool and type(stop["safety"]) is bool, "unexpected stop")
        counts["blocked"] += 1
        counts["lead"] += stop["lead"]
        counts["lead_safety"] += stop["lead"] and stop["safety"]
        counts["after_two_calls"] += stop["lead"] and row["calls"] == 2
    return dict(counts)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("records", type=Path)
    parser.add_argument("stops", type=Path)
    parser.add_argument("--size", type=int, choices=[4, 8])
    parser.add_argument("--capture", type=Path, nargs="+")
    args = parser.parse_args()
    require(bool(args.capture) == bool(args.size), "use --size with --capture")
    rows = records(args.records, comparisons=True)
    if args.capture:
        data = capture(rows, args.capture, args.size)
        audit(rows, data)
        with args.stops.open("xb") as file:
            file.write(canonical(data) + b"\n")
    raw = args.stops.read_bytes()
    print(args.stops.name, digest(raw), json.dumps(audit(rows, json.loads(raw)), sort_keys=True))


if __name__ == "__main__":
    main()
