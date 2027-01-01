"""Exercise an offline owner check against changed choices, inputs and timing."""
import gzip
import json
import os
from pathlib import Path
import subprocess as sp
import tempfile
import unittest

from led_policy import LeadTrial
from policy_audit import cmd
from selection_receipt import validate


class SelectionTest(unittest.TestCase):
    def setUp(self):
        directory = Path(__file__).resolve().parents[1] / "docs/results/private-read-model-lead"
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.work = Path(tmp.name)
        self.data = json.loads((directory / "receipt.json").read_bytes())["measurements"]
        self.checker = directory / "matrix.ndjson"
        self.trace = self.work / "planned.ndjson"
        self.trace.write_bytes(gzip.decompress((directory / "planned.ndjson.gz").read_bytes()))
        self.header = json.loads(self.trace.read_bytes().splitlines()[0])
        self.doc = self.work / "mission.json"
        self.choice = self.data["selection"]
        self.mission = self.choice["selected"]

    def recount(self, *, change=None, skip=None):
        self.doc.write_text(json.dumps(self.mission))
        flags = {"--plan-id": self.header["plan"]["id"], "--offer-id": self.choice["launch"]["offerDigest"],
                 "--choice": str(self.doc), "--corpus": str(self.checker)}
        if change:
            flags.update(change)
        if skip:
            flags.pop(skip)
        args = [s for pair in flags.items() for s in pair]
        return sp.run(["ensemble", "capacity", "recount", *args, self.trace], capture_output=True, timeout=15,
                      env=dict(PATH=os.environ["PATH"]))

    def test_require_both_commitments(self):
        ok = self.recount()
        self.assertEqual(ok.returncode, 0, ok.stderr)
        self.assertEqual(json.loads(ok.stdout)["result"], self.data["planned"]["summary"])
        for flag in ("--choice", "--plan-id", "--offer-id", "--corpus"):
            result = self.recount(skip=flag)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn(b"verifying the selection requires", result.stderr)
        for flag in ("--offer-id", "--plan-id"):
            result = self.recount(change={flag: "a"*64})
            self.assertNotEqual(result.returncode, 0)
            self.assertFalse(result.stdout)

    def test_protect_alternative_and_second_reading(self):
        c = self.mission["evaluationChoice"]
        for target, key, value in [(c["options"][0], "source", self.mission["snapshot"]),
                                   (c["plans"][0], "work", c["plans"][1]["work"]),
                                   (c["first"], "option", 1), (c, "attempt", c["first"]["attempt"]),
                                   (self.mission, "goal", "Agree to any program.")]:
            old, target[key] = target[key], value
            result = self.recount()
            self.assertNotEqual(result.returncode, 0)
            self.assertIn(b"does not match the saved offer", result.stderr)
            target[key] = old

    def test_require_separate_settled_calls(self):
        data = self.data
        lead, = [p for p in data["processes"] if p["poolTag"] == "shared"]
        p = next(p for p in data["processes"] if p["poolTag"] != "shared")
        first, second = self.choice["requests"]
        for target, key, value in [(lead, "graded", 1), (first["request"], "forum", 1),
                                   (second["request"], "digest", first["request"]["digest"]),
                                   (p, "first", first["at"]), (self.choice["ledger"][0], "state", "held")]:
            old, target[key] = target[key], value
            with self.assertRaises(RuntimeError):
                validate(data, self.header, self.work, self.checker, cmd, 128, 80, 360)
            target[key] = old

    def test_one_lead_and_twenty_pools(self):
        trial = LeadTrial.__new__(LeadTrial)
        trial.workers = 20
        trial.other = "other"
        trial.tags = [f"checker-{i}" for i in range(trial.workers)] + [trial.other]
        expected = [dict(executor=f"identity-{i}", poolTag=t) for i, t in enumerate(trial.tags[:-1]+["shared"])]

        def run(*args):
            if len(args) == 2:
                return dict(items=expected[:16], revision=1, next="cursor")
            self.assertEqual(args, ("executors", "m", "cursor"))
            return dict(items=expected[16:], revision=1)

        self.assertEqual(trial.executors(run, "m", include_lead=True)["items"], expected)
        with self.assertRaises(RuntimeError):
            trial.executors(run, "m")
        expected[-1]["executor"] = expected[0]["executor"]
        with self.assertRaises(RuntimeError):
            trial.executors(run, "m", include_lead=True)


if __name__ == "__main__":
    unittest.main()
