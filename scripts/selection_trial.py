"""Measure a real local routing decision and independently replay its delegated work."""
import json
import subprocess as sp
import time


def run(env, root, out, shop=False):
    def raw(*args, timeout=60):
        return sp.check_output(["isa", *args], env=env, timeout=timeout)

    def cli(*args):
        return json.loads(raw(*args))

    def save(name, value):
        (out / f"{name}.json").write_text(json.dumps(value, indent=2)+"\n")

    paths = [out / "queue.ndjson", out / "seats.ndjson", root / "web/public/invitation-matrix.ndjson"]
    paths[0].write_bytes(raw("corpus", "example", "--waitlist", "--jobs", "48", "--cases", "8"))
    paths[1].write_bytes(raw("corpus", "example", "--jobs", "4", "--cases", "8"))
    if shop:
        import selection_shop
        paths = selection_shop.packages(out)
    imports = []
    for path in paths:
        checked = cli("corpus", "check", path)
        receipt = cli("corpus", "import", path)
        if checked["digest"] != receipt["manifest"]["digest"]:
            raise RuntimeError("Import changed the package identity")
        imports.append(receipt)
    save("imports", imports)
    # These three synthetic product briefs are reviewed, public labels.
    # No brief from an arbitrary import is ever added automatically.
    labels = [json.loads(path.read_bytes().splitlines()[0])["brief"] for path in paths]
    goals = [
        ("Check whether pending invitations use up remaining seats.", 1),
        ("Check who should get the next invitation when two people have the same waitlist priority.", 0),
        ("Test whether expired invitations still allow someone to join.", 2),
        ("Forecast our electricity costs for next month.", None),
    ]
    orders = [[0, 1, 2], [1, 2, 0]]
    if shop:
        goals, orders = selection_shop.GOALS, selection_shop.ORDERS
    rows = []
    for i, (goal, want) in enumerate(goals * len(orders)):
        order = orders[i // len(goals)]
        flags = []
        for j in order:
            ref = imports[j]
            flags.extend(("--offer-check", ref["id"]+"@"+ref["manifest"]["digest"]+"="+labels[j]))
        mid = cli("run", *flags, goal)["id"]
        deadline = time.monotonic() + 180
        while True:
            d = cli("status", mid)
            m = d["mission"]
            if m["state"] not in ("running", "queued", "planning") or time.monotonic() >= deadline:
                break
            time.sleep(.35)
        save(str(i), d)
        c = m["evaluationChoice"]
        selected = c.get("selected", 0)
        if (not c.get("attempt") or not c.get("reason") or len(c["options"]) != len(order)
                or m.get("deviceTurns") != 1 or m["held"] or m["spent"] or m.get("publish")
                or d.get("effects") or any(e["charged"] or e["reserved"] for e in d["expenses"] or [])):
            raise RuntimeError(f"Trial {i} did not end with a single bounded local selection")
        supplied = cli("inputs", c["attempt"])
        save(f"{i}-inputs", supplied)
        model = "local/isa-qwen3-4b"
        calls = [e for e in d["expenses"] if e["provider"] == model]
        request = supplied["request"]
        if (len(calls) != 1 or calls[0]["attempt"] != c["attempt"] or not calls[0]["input"]
                or not calls[0]["output"] or supplied["attempt"] != c["attempt"]
                or supplied["provider"] != model or supplied.get("sources") or not request["bytes"]
                or request["files"] or request["forum"] or request.get("measurements")
                or len(request["digest"]) != 64):
            raise RuntimeError("Selector lacks an isolated local request and expense")
        for entry, ordinal in zip(c["options"], order, strict=True):
            if (entry["source"] != imports[ordinal]["id"] or entry["description"] != labels[ordinal]
                    or entry["profile"]["digest"] != imports[ordinal]["manifest"]["digest"]):
                raise RuntimeError("The menu changed")
        roles = [task["role"] for task in d["tasks"]]
        actual = order[selected - 1] if selected else None
        row = dict(number=i, goal=goal, options=order, expected=want, chosen=actual,
                   right=actual == want, reason=c["reason"], mission=mid, attempt=c["attempt"])
        row.update(coordinators=roles.count("coordinator"), workers=roles.count("analyst"),
                   input=calls[0]["input"], output=calls[0]["output"])
        if selected:
            receipt = imports[actual]
            package = receipt["manifest"]
            if (m["state"] != "delivered" or m["snapshot"] != receipt["id"] or
                    m["corpus"]["digest"] != package["digest"] or m["tally"]["jobs"] != package["jobs"]
                    or m["tally"]["cases"] != package["cases"]):
                raise RuntimeError(f"Trial {i} failed to settle the exact approved work")
            trace = out / f"{i}.ndjson"
            trace.write_bytes(raw("intervals", mid))
            consent = ("--matrix-id", package["digest"]) if package.get("matrix") else ()
            replay = raw("corpus", "replay", *consent, paths[actual], trace)
            (out / f"{i}-replay.log").write_bytes(replay)
            coverage = json.loads(replay)["result"]["coverage"]
            if (not coverage["complete"] or coverage["finished"] != m["tally"]
                    or row["workers"] != package["jobs"]
                    or (package["jobs"] == 48 and row["coordinators"] != 2)
                    or (shop and m["tally"]["passed"] != 20)):
                raise RuntimeError("Independent grades or delegation counts differ")
            row["tally"] = m["tally"]
        elif roles != ["lead"] or m["state"] != "blocked" or m.get("snapshot") or m.get("corpus") or m.get("tally"):
            raise RuntimeError("A refusal authorized work")
        rows.append(row)
        save("selection", rows)
        print(f"Trial {i+1} · wanted {want}, selected {actual} · {c['reason']}", flush=True)
    successes = sum(r["right"] for r in rows)
    print(f"{successes} of {len(rows)} routing expectations met", flush=True)
    if shop:
        # Keep routing quality distinct from boundary failures. Publish every row,
        # including mistaken decisions. No private request contents in the table.
        columns = ["number", "options", "expected", "chosen", "workers", "coordinators", "input", "output"]
        save("shop", [{key: r[key] for key in columns} for r in rows])
    if not shop and successes != len(rows):
        raise RuntimeError("Inspect selection.json for misrouted goals")
