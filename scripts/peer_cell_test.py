"""The isolated service accepts only a fresh synthetic measurement."""

from contextlib import redirect_stdout
import copy
import gzip
import io
import datetime as dt
import json
from pathlib import Path
import tempfile
import time
import unittest

import peer_cell


class Schedule(unittest.TestCase):
    def setUp(self):
        self.base = dict(id="mission_"+"a"*26, measurement={
            "id": "b"*64, "created": self.at(-1), "generation": 1, "revision": 1,
            "target": 25000, "afterSeconds": 120, "durationSeconds": 60,
        })

    @staticmethod
    def at(delta):
        return dt.datetime.fromtimestamp(time.time()+delta, dt.timezone.utc).isoformat().replace("+00:00", "Z")

    def test_strict_envelope(self):
        read = peer_cell.read_plan
        good = json.dumps(self.base)
        self.assertEqual(read(good), self.base)
        for marker in ('"generation": 1', '"id": "'+"b"*64+'"'):
            with self.assertRaises(RuntimeError):
                read(good.replace(marker, marker+","+marker))
        for change in (dict(origin="example"), dict(generation=True), dict(revision=0),
                       dict(created="2026-01-01"), dict(durationSeconds=0), dict(target=500),
                       dict(id="../elsewhere"), dict(afterSeconds=0)):
            bad = copy.deepcopy(self.base)
            bad["measurement"].update(change)
            with self.assertRaises(RuntimeError):
                read(json.dumps(bad))
        for bad in (dict(self.base, id="../outside"), dict(self.base, url="example")):
            with self.assertRaises(RuntimeError):
                read(json.dumps(bad))

    def test_freshness(self):
        with tempfile.TemporaryDirectory() as work:
            path = Path(work)/"primary"
            line = "ENSEMBLE_WINDOW " + json.dumps(self.base) + "\r\n"
            path.write_text("Leased\n"+line)
            earliest = time.time_ns()-3*10**9
            self.assertEqual(peer_cell.observe(path, earliest)["primary"], self.base)
            with self.assertRaises(RuntimeError):
                peer_cell.observe(path, time.time_ns())
            alias = path.with_name("link")
            alias.symlink_to(path)
            with self.assertRaises(OSError):
                peer_cell.observe(alias, earliest)
            for raw in (line+line, "ENSEMBLE_WINDOW "+"x"*2000+"\n", line.replace(
                    self.base["measurement"]["created"], self.at(-121)), line.replace(
                    self.base["measurement"]["created"], self.at(20))):
                path.write_text(raw)
                with self.assertRaises(RuntimeError):
                    peer_cell.observe(path, 0)


class Placement(unittest.TestCase):
    def test_controller_and_drill_cannot_overlap(self):
        self.assertEqual(peer_cell.cpu_list("15,14"), [14, 15])
        for bad in ("", "14,14", "-1", "3,3,4", "2,3,", "6-7", "100000"):
            with self.assertRaises(ValueError):
                peer_cell.cpu_list(bad)
        observed = {role: [14, 15] for role in ("postmaster", "api", "worker", "observer")}
        pin = dict(requested=[14, 15], before=observed, after=copy.deepcopy(observed))
        record = dict(requested=dict(control=[0], database=[1], workers=[2, 3]))
        with redirect_stdout(io.StringIO()):
            peer_cell.verify_pin(pin, record)
        for group in record["requested"]:
            overlap = copy.deepcopy(record)
            overlap["requested"][group].append(14)
            with self.subTest(group=group), self.assertRaises(RuntimeError):
                peer_cell.verify_pin(pin, overlap)
        for phase in ("before", "after"):
            for role in observed:
                changed = copy.deepcopy(pin)
                changed[phase][role] = [14]
                with self.subTest(phase=phase, role=role), self.assertRaises(RuntimeError):
                    peer_cell.verify_pin(changed)


class RetainedGrade(unittest.TestCase):
    def test_isolate_completed_from_recalled(self):
        import policy_stop

        path = Path(__file__).resolve().parents[1] / "docs/results/policy-peer-view-3.json.gz"
        with gzip.open(path) as f:
            data = json.load(f)["shared"]
        with redirect_stdout(io.StringIO()):
            with self.assertRaises(RuntimeError):
                policy_stop.audit(data, policy_stop.OriginalStop)
            policy_stop.check_one_prior_grade(data)
            for key in ("observed", "graded", "cases"):
                bad = copy.deepcopy(data)
                where = bad["paused"]["mission"]["tally"] if key == "cases" else bad["joined"]
                where[key] += 1
                with self.subTest(key=key), self.assertRaises(RuntimeError):
                    policy_stop.check_one_prior_grade(bad)


if __name__ == "__main__":
    unittest.main()
