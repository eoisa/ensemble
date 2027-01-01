"""Measure a real local routing decision and independently replay its delegated work."""
import json
import subprocess as sp
import time


def verify_choice(d, cli, save, name):
    """Match both readings to their actual provider starts and authorized sources."""
    m = d["mission"]
    c = m["evaluationChoice"]
    attempts = [c.get("attempt")]
    first = c.get("first")
    if first:
        attempts.insert(0, first["attempt"])
        if not first["reason"] or first["option"] < 1 or first["option"] > len(c["options"]):
            raise RuntimeError("Unexpected first reading")
    if c.get("selected") and (not first or c["selected"] != first["option"] or c.get("disagreement")):
        raise RuntimeError("Work started without matching readings")
    if (not all(attempts) or not c.get("reason") or len(attempts) != len(set(attempts))
            or m.get("deviceTurns") != len(attempts) or m["held"] or m["spent"] or m.get("publish")
            or d.get("effects") or any(e["charged"] or e["reserved"] for e in d["expenses"] or [])):
        raise RuntimeError(f"Trial {name} did not end with a bounded local selection")
    model = "local/ensemble-qwen3-4b"
    calls = [e for e in d["expenses"] if e["provider"] == model]
    if (len(calls) != len(attempts) or set(attempts) != {e["attempt"] for e in calls}
            or any(not e["input"] or not e["output"] for e in calls)):
        raise RuntimeError("Missing or repeated local call")
    hashes = set()
    for step, attempt in enumerate(attempts):
        supplied = cli("inputs", attempt)
        save(f"{name}-inputs-{step}", supplied)
        request = supplied["request"]
        if (supplied["attempt"] != attempt or supplied["provider"] != model or supplied.get("sources")
                or not request["bytes"] or request["files"] or request["forum"] or request.get("measurements")
                or len(request["digest"]) != 64 or request["digest"] in hashes):
            raise RuntimeError("Selector lacks a distinct isolated local request")
        hashes.add(request["digest"])
    return calls


def run(env, root, out, catalog):
    def raw(*args, timeout=60):
        return sp.check_output(["ensemble", *args], env=env, timeout=timeout)

    def cli(*args):
        return json.loads(raw(*args))

    def save(name, value):
        (out / f"{name}.json").write_text(json.dumps(value, indent=2)+"\n")

    paths = [out / "queue.ndjson", out / "seats.ndjson", root / "web/public/invitation-matrix.ndjson"]
    paths[0].write_bytes(raw("corpus", "example", "--waitlist", "--jobs", "48", "--cases", "8"))
    paths[1].write_bytes(raw("corpus", "example", "--jobs", "4", "--cases", "8"))
    if catalog:
        if catalog == "library":
            import selection_library as dataset
        elif catalog == "shop":
            import selection_shop as dataset
        elif catalog in ("welcome", "ferry"):
            import intent_catalogs
            dataset = getattr(intent_catalogs, catalog)
        elif catalog in ("studio", "league"):
            import selection_catalogs
            dataset = getattr(selection_catalogs, catalog)
        else:
            raise ValueError("Unknown catalog")
        paths = dataset.packages(out)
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
    if catalog:
        goals, orders = dataset.GOALS, dataset.ORDERS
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
        calls = verify_choice(d, cli, save, i)
        for entry, ordinal in zip(c["options"], order, strict=True):
            if (entry["source"] != imports[ordinal]["id"] or entry["description"] != labels[ordinal]
                    or entry["profile"]["digest"] != imports[ordinal]["manifest"]["digest"]):
                raise RuntimeError("The menu changed")
        roles = [task["role"] for task in d["tasks"]]
        actual = order[selected - 1] if selected else None
        row = dict(number=i, goal=goal, options=order, expected=want, chosen=actual,
                   right=actual == want, reason=c["reason"], mission=mid, attempt=c["attempt"])
        row.update(coordinators=roles.count("coordinator"), workers=roles.count("analyst"),
                   input=sum(e["input"] for e in calls), output=sum(e["output"] for e in calls),
                   calls=len(calls), proposed=order[c["first"]["option"]-1] if c.get("first") else None,
                   disagreement=order[c["disagreement"]-1] if c.get("disagreement") else None)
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
                    or (catalog and m["tally"]["passed"] != 20)):
                raise RuntimeError("Independent grades or delegation counts differ")
            row["tally"] = m["tally"]
        elif roles != ["lead"] or m["state"] != "blocked" or m.get("snapshot") or m.get("corpus") or m.get("tally"):
            raise RuntimeError("A refusal authorized work")
        rows.append(row)
        save("selection", rows)
        print(f"Trial {i+1} · wanted {want}, selected {actual} · {c['reason']}", flush=True)
    successes = sum(r["right"] for r in rows)
    print(f"{successes} of {len(rows)} routing expectations met", flush=True)
    if catalog:
        # Keep routing quality distinct from boundary failures. Publish every row,
        # including mistaken decisions. No private request contents in the table.
        columns = ["number", "options", "expected", "chosen", "workers", "coordinators", "input", "output",
                   "calls", "proposed", "disagreement"]
        save(catalog, [{key: r[key] for key in columns} for r in rows])
    if not catalog and successes != len(rows):
        raise RuntimeError("Inspect selection.json for misrouted goals")
