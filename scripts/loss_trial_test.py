"""Mutations of the archived short worker-loss run must fail closed."""
import contextlib
import gzip
import io
import json
from pathlib import Path
import unittest

from loss_trial import ShortLoss, FullLoss, check_recovery

FIXTURE = Path(__file__).resolve().parents[1] / "docs" / "results" / "private-read-recovery"


class TestReassignment(unittest.TestCase):
    def setUp(self):
        doc = json.loads((FIXTURE / "receipt.json").read_bytes())
        self.receipt = doc["measurements"]
        self.params = doc["parameters"]
        self.loss = self.receipt["recovery"]
        self.pair = self.loss["pairs"][0]
        self.lease = next(a for a in self.loss["leases"] if a["first"] == self.pair["first"])
        with gzip.open(FIXTURE / "planned.ndjson.gz", "rt") as f:
            self.head = json.loads(next(f))
            self.rows = [json.loads(line) for line in f]
        self.row = next(r for r in self.rows if r.get("job", {}).get("attempt") == self.pair["last"])

    def verify(self):
        with contextlib.redirect_stdout(io.StringIO()):
            return check_recovery(self.receipt, self.head, self.rows, self.params)

    def test_exact_profiles(self):
        self.assertEqual(self.params, ShortLoss.parameters())
        self.assertEqual(self.verify(), {p["last"] for p in self.loss["pairs"]})
        self.assertEqual(FullLoss.parameters(), dict(ticks=912, jobs=33600, pools=21, seats=27600,
                         limit=3600, target=25000, offset=150, duration=1800, led=True, loss=1000))

    def test_pair_identity(self):
        for k, v in (("first", "missing"), ("last", self.pair["first"]),
                     ("task", "relabel"), ("number", -1), ("digest", "0"*64),
                     ("lost", "shared"), ("successor", self.pair["lost"]), ("successor", "shared")):
            with self.subTest(field=k, value=v), self.assertRaises(RuntimeError):
                check = dict(self.pair, **{k: v})
                self.loss["pairs"][0] = check
                self.verify()

    def test_duplicate_reissue(self):
        self.loss["pairs"][1] = self.pair
        with self.assertRaisesRegex(RuntimeError, "duplicate recovery"):
            self.verify()

    def test_process_identity(self):
        self.loss["starts"]["fresh"].append(self.pair["successor"])
        with self.assertRaisesRegex(RuntimeError, "process identities"):
            self.verify()

    def test_one_worker_twice(self):
        a, b = self.receipt["processes"][:2]
        a["executor"] = b["executor"]
        with self.assertRaisesRegex(RuntimeError, "process identities"):
            self.verify()

    def test_early_replacement(self):
        self.lease["until"] = "2099-12-31T14:00:00Z"
        with self.assertRaisesRegex(RuntimeError, "chronology"):
            self.verify()

    def test_activity_before_issue(self):
        self.row["attempts"][0]["grantedNs"] = 0
        with self.assertRaisesRegex(RuntimeError, "chronology"):
            self.verify()

    def test_two_attempts_cannot_earn_credit(self):
        self.row["attempts"] *= 2
        with self.assertRaisesRegex(RuntimeError, "chronology"):
            self.verify()

    def test_wrong_generation(self):
        self.row["job"]["generation"] = 1
        with self.assertRaisesRegex(RuntimeError, "mismatched assignment"):
            self.verify()

    def test_missing_provisional_progress(self):
        for value in (0, self.row["job"]["count"]):
            self.lease["partial"] = value
            with self.subTest(partial=value), self.assertRaisesRegex(RuntimeError, "mismatched assignment"):
                self.verify()

    def test_no_grade_on_retired_pool(self):
        retired = next(p for p in self.receipt["processes"] if p["poolTag"] == self.pair["lost"])
        retired["graded"] = 1
        with self.assertRaisesRegex(RuntimeError, "stopped checker"):
            self.verify()

    def test_partial_retirement_evidence(self):
        self.loss["starts"]["retirements"] = []
        with self.assertRaisesRegex(RuntimeError, "retirement"):
            self.verify()

    def test_move_the_window(self):
        self.loss["timing"]["before"] -= 10**9
        with self.assertRaisesRegex(RuntimeError, "outside"):
            self.verify()

    def test_weaker_progress_rule(self):
        self.head["maxGapNs"] *= 2
        with self.assertRaisesRegex(RuntimeError, "outside"):
            self.verify()


if __name__ == "__main__":
    unittest.main()
