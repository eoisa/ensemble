"""Peer probes preserve overlap requirements and evidence after early delivery."""

import contextlib
import io
import unittest

from fleet import Fleet
from matrix import save_failed_run
from resilience import Extended, Paired, audit_phase, verify_followups


class Followups(unittest.TestCase):
    def setUp(self):
        self.fleet = Fleet.__new__(Fleet)
        self.fleet.other = "customer"
        self.first = dict(id="primary", measurement=dict(id="window"))
        self.peers = []
        self.window = "window"
        self.denied = []

    def run_cli(self, verb, *args, profile="northstar/alex", failure=None, **kwargs):
        if failure is not None:
            self.denied.append((verb, args[0], profile, failure))
            return
        if verb == "run":
            return dict(id="peer")
        if verb == "watch":
            return
        if verb == "executors":
            return dict(items=[dict(poolTag=self.fleet.other)])
        self.assertEqual(verb, "status")
        if args[0] == "primary":
            return dict(mission=dict(id="primary", measurement=dict(id=self.window), state=self.primary.pop(0)))
        self.assertEqual(profile, "juniper/alex")
        return dict(mission=dict(state="delivered"), effects=[dict(state="confirmed")] * 4)

    def test_interruption_needs_running_primary(self):
        self.primary = ["delivered"]
        with self.assertRaises(RuntimeError):
            self.fleet.probe(self.run_cli, self.first)
        self.primary = ["running"]
        self.fleet.probe(self.run_cli, self.first)

    def test_followup_reports_delivery(self):
        self.primary = ["running", "delivered"]
        self.fleet.probe(self.run_cli, self.first, followups=self.peers)
        self.assertEqual(self.peers, [["running", "delivered"]])
        self.assertEqual(self.denied, [("executors","primary","juniper/alex","404"),
                                       ("status","peer","northstar/alex","404")])
        self.primary = ["delivered", "delivered"]
        self.window = "changed"
        with self.assertRaises(RuntimeError):
            self.fleet.probe(self.run_cli, self.first, followups=self.peers)
        self.assertEqual(len(self.peers), 1)

    def test_transitions(self):
        followups = [["running"]*2]*14 + [["running","delivered"]] + [["delivered"]*2]*13
        with contextlib.redirect_stdout(io.StringIO()):
            verify_followups(dict(followups=followups), True)
        for bad in (followups[1:], followups[::-1], followups[:-1]+[["delivered","paused"]]):
            with self.assertRaises(RuntimeError):
                verify_followups(dict(followups=bad), True)

    def test_phase_agrees_with_elapsed(self):
        record = dict(planned=dict(phase="early_finish", summary=dict(
            meetsOverlap=False, minimumActive=0, belowTargetNs=5*10**9)),
            elapsed=dict(summary=dict(window=dict(durationNs=20*10**9))))
        with contextlib.redirect_stdout(io.StringIO()):
            audit_phase(record, 5, 20)
        for invalid in [dict(meetsOverlap=True), dict(minimumActive=1), dict(belowTargetNs=4999999999)]:
            planned = dict(record["planned"], summary=dict(record["planned"]["summary"], **invalid))
            with self.assertRaises(RuntimeError):
                audit_phase(dict(record, planned=planned), 5, 20)
        record["planned"]["phase"] = "complete"
        with self.assertRaises(RuntimeError):
            audit_phase(record, 5, 20)
        record["elapsed"]["summary"]["window"]["durationNs"] = 25*10**9
        audit_phase(record, 5, 20)

    def test_partial_diagnostics(self):
        saved, calls = {}, []

        def failed(cmd, *args, seconds, output=None):
            calls.append((cmd, args, seconds, output))
            if cmd == "intervals":
                saved[output] = True
            if cmd == "executors":
                raise RuntimeError("no response")
            return True

        with contextlib.redirect_stdout(io.StringIO()):
            save_failed_run(failed, saved.__setitem__, "primary")
        # A failed first page must stay distinguishable from a complete,
        # empty ledger. Check the calls outside the best-effort handler.
        self.assertEqual(len(calls), 4)
        limit = calls[1][2]
        self.assertGreater(limit, 0)
        self.assertLessEqual(limit, 15)
        self.assertEqual(calls, [
            ("status", ("primary",), 15, None),
            ("executors", ("primary",), limit, None),
            ("activity", ("--planned", "primary"), 15, None),
            ("intervals", ("--planned", "primary"), 15, "failure-intervals.ndjson"),
        ])
        self.assertEqual(saved, {
            "failure-status.json": True,
            "failure-executors.json": {"items": [], "incomplete": True},
            "failure-activity.json": True,
            "failure-intervals.ndjson": True,
        })

    def test_extension_is_separate(self):
        self.assertEqual((Paired.queue(True)["cases"], Extended.queue(True)["cases"]), (16384000,32000000))
        self.assertEqual(Paired.window(True), Extended.window(True))
        self.assertEqual(Paired.limit, Extended.limit)


if __name__ == "__main__":
    unittest.main()
