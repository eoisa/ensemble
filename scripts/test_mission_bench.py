"""Public benchmark controls. Run via make mission-report."""
from copy import deepcopy
from pathlib import Path
import tempfile
import unittest

import mission_bench as bench


class MissionReports(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.source = Path("docs/results/missions-first.ndjson")
        cls.rows = bench.records(cls.source)

    def test_questions_and_holdouts(self):
        self.assertEqual(bench.digest(self.source.read_bytes()),
                         "00a8e5bebce95c44b04dc0cad69257e6927f7cdc84f40f1ea17375f10ca8f824")
        jobs = bench.sources()
        self.assertEqual(bench.digest(bench.canonical(jobs)),
                         "d57628e37dc5072fee6bb4fc32e144530f505e00e2f329939a83a914526ab994")
        self.assertEqual(sum(len(c.get("reserve", ())) for c in jobs), 624)
        self.assertEqual(len(self.rows), 46)
        self.assertEqual(sum(r["result"] == "no_change" for _, r in self.rows), 2)
        for enabled, count in ((False, 18), (True, 15)):
            self.assertEqual(sum(r["result"] == "pass" and r["forum"] == enabled for _, r in self.rows), count)

    def test_cannot_drop_or_inflate_a_run(self):
        rows = [r for _, r in self.rows]

        def reject(changed):
            with tempfile.TemporaryDirectory() as d:
                file = Path(d, "rows.ndjson")
                file.write_bytes(b"".join(bench.canonical(r) + b"\n" for r in changed))
                with self.assertRaises((ValueError, KeyError, RuntimeError)):
                    bench.records(file)

        reject(rows[1:])
        reject(rows[:-1])
        reject([*rows, rows[-1]])
        reject([rows[1], rows[0], *rows[2:]])
        for mutation in (dict(calls=0), dict(forum=True), dict(credential="extra"),
                         dict(postReads=1), dict(result="no_change"), dict(suite="different"),
                         dict(calls=True), dict(menus=1, menuPatches=2)):
            reject([dict(rows[0], **mutation), *rows[1:]])
        reject([*rows[:-1], dict(rows[-1], calls=0)])
        reject([dict(r, result="pass") if r["result"] == "blocked" else r for r in rows])
        reject([dict(r, choice="invalid") if "choice" in r else r for r in rows])
        changed = deepcopy(rows)
        changed[0]["reserve"]["candidate"] -= 1
        reject(changed)

    def test_exact_composition(self):
        pairs = [(job, r) for job, r in self.rows if r.get("parts")]
        self.assertEqual(len(pairs), 8)
        for job, row in pairs:
            bench.check_components(job["source"], row)
            with self.assertRaises(RuntimeError):
                bench.check_components(job["source"], dict(row, parts=[row["parts"][0]] * 2))
            with self.assertRaises(RuntimeError):
                bench.check_components(job["source"], dict(row, patch=row["parts"][0]["patch"]))


if __name__ == "__main__":
    unittest.main()
