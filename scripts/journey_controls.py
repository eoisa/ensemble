"""Independent positive and incomplete repairs. Never put these in a model context."""

from difflib import unified_diff
import hashlib
import json
import os
from pathlib import Path
import subprocess as sp
import tempfile

from product_journeys import AREAS, require, schedule


def samples(folder):
    for name, i, defects, _ in schedule():
        if not defects:
            continue
        area = AREAS[i]
        plan = area.plan(folder, defects)
        original = {p: text for p, _, text in area.files(defects)}
        reference = {p: text for p, _, text in area.files(())}
        parts = {p: "".join(unified_diff(original[p].splitlines(True), reference[p].splitlines(True),
                                         "a/" + p, "b/" + p)) for p in sorted(original)
                 if original[p] != reference[p]}
        require(len(parts) == len(defects), "the number of defective files changed")
        visible = plan["checks"]["cases"]
        reserve = area.owner()["groups"][0]["cases"]
        require(len(visible) == len(reserve) == 72 and
                len({tuple(c["args"]) for c in visible + reserve}) == 144,
                "missing or overlapping cases")
        for table in (visible, reserve):
            item = dict(name="Learning community", base=name, brief=area.brief,
                        files=original, checks=dict(plan["checks"], cases=table))
            for skip in [None, *(parts if len(defects) > 1 else [])]:
                patch = "".join(s for p, s in parts.items() if p != skip)
                yield dict(source=item, patch=patch), skip is None


def main():
    with tempfile.TemporaryDirectory() as tmp:
        folder = Path(tmp)
        rows = list(samples(folder))
        body = "".join(json.dumps(obj)+"\n" for obj, _ in rows).encode()
        batch = folder / "test.ndjson"
        batch.write_bytes(body)
        run = sp.run(["isa", "evaluate", "--batch", batch], stdout=sp.PIPE, stderr=sp.PIPE,
                     env={"PATH": os.environ["PATH"]}, timeout=600)
        # Expected nonzero exit because there are deliberate incomplete repairs.
        if not run.stdout or run.returncode <= 0:
            raise RuntimeError("expected complete positive and negative grades: "+run.stderr.decode()[:250])
        report = json.loads(run.stdout)
        require(len(rows) == 54 and report["verified"] == 18 and
                report["inputSHA256"] == hashlib.sha256(body).hexdigest(),
                "unexpected evaluation count or input")
        for (request, positive), receipt in zip(rows, report["grades"], strict=True):
            scores = receipt["scores"]
            require(receipt["verified"] is positive and scores["total"] == 72 and
                    scores["baseline"] < 72 and (scores["candidate"] == 72) is positive and
                    receipt["patch"] == hashlib.sha256(request["patch"].encode()).hexdigest(),
                    "a reference change or a deliberate omission graded incorrectly")
    print("Both suites accepted all 9 reference changes and detected all 18 incomplete changes.")


if __name__ == "__main__":
    main()
