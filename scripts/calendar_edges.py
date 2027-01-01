"""Check new calendar boundaries after the original comparison has been scored."""

from hashlib import sha256
from itertools import product
import json
import os
from pathlib import Path
import subprocess as sp
import tempfile

from calendar_journeys import CALENDAR
from community_audit import ARCHIVES, archive_checker
from product_journeys import require, schedule


def boundaries(feature):
    # Four permission states, two final states, four values near the main
    # decision, and three states at a second boundary. All arguments are
    # concrete. The calculation does not call the supplied JS helpers.
    for a, b, last, slot, side in product((False, True), (False, True), (False, True), range(4), (-1, 0, 1)):
        if feature == "publish":
            minutes, pause = ((5, 12), (44, 15), (37, 7), (31, 0))[slot]
            args = [a, b, 905, 905 + minutes, pause, side, last]
            want = ("settings" if not (a and b) else "extend" if slot < 2 else "expired"
                    if side < 0 else "preview" if last else "live")
        elif feature == "share":
            sent, pending = ((0, 0), (12, 0), (10, 2), (12, 1))[slot]
            args = [a, b, sent, pending, 12, 15 + side, last]
            want = ("signin" if a and not b else "upgrade" if slot == 3 else "refresh"
                    if side > 0 else "copy" if last else "send")
        else:
            require(feature == "book", "unknown feature")
            args = [a, b, 4, (0, 3, 4, 8)[slot], 1070 + side, 1070, last]
            want = ("account" if not (a or b) else "busy" if side < 0 else "wait"
                    if slot < 2 else "confirmed" if last else "checkout")
        yield dict(args=args, expect=want)


def requests(root):
    tasks = {n: (CALENDAR.areas[i], defects) for n, i, defects, _ in schedule(CALENDAR)}
    for arm in ("calendar", "calendar-once", "calendar-flags", "calendar-twice"):
        folder = Path("docs/results/community") / arm
        raw = (folder / "report.json").read_bytes()
        require(sha256(raw).hexdigest() == ARCHIVES[arm][1], "different calendar report")
        for index, result in enumerate(json.loads(raw)["cases"], 1):
            if result["status"] != "accepted":
                continue
            key, _ = result["id"].rsplit("_", 1)
            area, defects = tasks[key]
            plan = area.plan(root, defects)
            cases = list(boundaries(area.route))
            seen = {tuple(c["args"]) for c in plan["checks"]["cases"] + area.owner()["groups"][0]["cases"]}
            fresh = {tuple(c["args"]) for c in cases}
            require(len(fresh) == len(cases) == 96 and not seen & fresh, "cases must be new and distinct")
            source = dict(name=CALENDAR.name, base=key, brief=area.brief,
                          files={p: text for p, _, text in area.files(defects)},
                          checks=dict(plan["checks"], cases=cases))
            patch = (folder / f"case-{index:02}.patch").read_bytes()
            require(sha256(patch).hexdigest() == result["patchSHA256"], "changed patch")
            yield dict(source=source, patch=patch.decode())


def main():
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp).resolve()
        archive_checker(root)
        rows = list(requests(root))
        batch = root / "later.ndjson"
        data = b"".join(json.dumps(obj).encode() + b"\n" for obj in rows)
        batch.write_bytes(data)
        proc = sp.run([Path(".local/bin/ensemble").resolve(), "evaluate", "--batch", batch], cwd=root,
                      capture_output=True, timeout=600, env={"PATH": os.environ["PATH"]})
        report = json.loads(proc.stdout)
        require(len(rows) == 36 and sha256(data).hexdigest() == report["inputSHA256"], "wrong input")
        for row, receipt in zip(rows, report["grades"], strict=True):
            scores = receipt["scores"]
            require(scores["total"] == 96 and receipt["patch"] == sha256(row["patch"].encode()).hexdigest(),
                    "wrong grade")
            print(row["source"]["base"], scores["baseline"], scores["candidate"])
        require(proc.returncode == 0 and report["verified"] == len(rows) and
                all(x["verified"] and x["scores"]["baseline"] < 96 and x["scores"]["candidate"] == 96 for x in report["grades"]),
                "additional calendar examples failed")
        print("36 saved changes passed 96 additional examples each.")


if __name__ == "__main__":
    main()
