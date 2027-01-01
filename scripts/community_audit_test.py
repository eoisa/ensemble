"""Synthetic negative controls for the learning community delivery archive."""

import contextlib
from io import StringIO
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from community_audit import decision, snapshot, verify_tree
from handoff import git
from mission_bench import local_usage
from product_journeys import check_collector, digest, measure_all


class CollectorTest(unittest.TestCase):
    def test_incompatible_exporter_before_approval(self):
        def old(a, b, c, d, e, f, g):
            pass

        check_collector(lambda a,b,c,d: None, lambda a,b,c,d,e: None)
        with patch("mission_bench.measure", old), self.assertRaisesRegex(RuntimeError, "before dispatch"):
            check_collector(lambda *v: None, lambda *v: None)
        with self.assertRaisesRegex(RuntimeError, "before dispatch"):
            check_collector(lambda a: None, lambda *v: None)

    def test_local_rows_survive_one_bad_ledger_without_claiming_a_total(self):
        plan = {"cases": [{"solve": {"teamOnly": True, "goal": "Check onboarding"}}] * 3}
        report = {"cases": [dict(id="case"+k, mission=k, modelTurns=3, missionState="blocked")
                            for k in ("a", "b", "c")]}
        with tempfile.TemporaryDirectory() as tmp:
            out = Path(tmp)
            with (patch("handoff.cli", return_value={"mission": {"state": "blocked"}}),
                  patch("mission_bench.measure", side_effect=[{"calls": 3}, {"calls": 2}, {"calls": 3}]),
                  contextlib.redirect_stdout(StringIO()), self.assertRaisesRegex(RuntimeError, "caseb")):
                measure_all({}, out, plan, report, None, None)
            self.assertFalse((out / "usage.json").exists())
            rows = [json.loads(p.read_bytes()) for p in sorted(out.glob("activity-*/verified-usage.json"))]
            self.assertEqual([(r["mission"], r["calls"]) for r in rows], [("a", 3), ("c", 3)])


class UsageTest(unittest.TestCase):
    def setUp(self):
        self.mission = dict(state="blocked", deviceTurns=2)
        self.normal = dict(attempt="one", provider="local/ensemble-qwen3-4b", reference="reply",
                           charged=0, reserved=0, state="settled", input=320, output=55)
        self.void = dict(attempt="two", provider="local/ensemble-qwen3-4b",
                         reference="unpaid local attempt invalidated", charged=0, reserved=0,
                         state="settled")
        self.requests = [dict(attempt="one"), dict(attempt="two")]

    def count(self, second, *, allow=True):
        return local_usage(self.mission, [self.normal, second], self.requests, count_invalidated=allow)

    def test_interrupted(self):
        self.assertEqual(self.count(self.void),
                         dict(inputs=320, outputs=55, calls=2, invalidated=1, metered=1))
        with self.assertRaises(RuntimeError):
            self.count(self.void, allow=False)
        self.mission["state"] = "delivered"
        with self.assertRaises(RuntimeError):
            self.count(self.void)

    def test_unmatched(self):
        for changed in (dict(attempt="three"), dict(attempt="one"), dict(reserved=1), dict(charged=1),
                        dict(state="unknown"), dict(input=3), dict(output=0), dict(reference="")):
            with self.subTest(changed=changed), self.assertRaises(RuntimeError):
                self.count(self.void | changed)
        for changed in (dict(input=0), dict(output=False), dict(input=-2)):
            with self.subTest(changed=changed), self.assertRaises(RuntimeError):
                self.count(self.normal | dict(attempt="two") | changed)

    def test_complete(self):
        self.assertEqual(self.count(self.normal | dict(attempt="two"), allow=False),
                         dict(inputs=640, outputs=110, calls=2))


class DecisionTest(unittest.TestCase):
    @staticmethod
    def trial(ids, turns, extra=0):
        return dict(cases=[dict(id=k, status="accepted") for k in ids],
                    accepted=len(ids), modelTurns=turns), dict(exact=len(ids)-extra)

    def test_require_every_rule(self):
        before = self.trial("ab", 20)
        self.assertEqual(decision(before, self.trial("abcd", 44)), [])
        self.assertEqual(decision(before, self.trial("acd", 34, 1)),
                         ["gain", "retention", "scope", "turns"])
        self.assertEqual(decision(before, self.trial("acde", 40)), ["retention"])
        self.assertEqual(decision(before, self.trial("abcde", 56)), ["turns"])
        self.assertEqual(decision(before, self.trial("", 12)), ["gain", "retention", "turns"])
        for bad in (self.trial("", 10), self.trial("aa", 30)):
            with self.assertRaises(RuntimeError):
                decision(bad, self.trial("abcd", 35))


class DiagnosticTest(unittest.TestCase):
    def setUp(self):
        import json
        from journey_diagnostics import check
        self.check = check
        self.source = Path("docs/results/community/media/report.json")
        self.notes = json.loads(Path("docs/results/community-media-diagnostics.json").read_bytes())

    def test_partial_progress_is_not_an_acceptance(self):
        self.assertEqual(self.check(self.source, self.notes),
                         dict(stopped=14, stoppedTurns=418, limit=11, atLimitTurns=286, improved=6, passed=1))

    def test_no_reordering_missing_observations_or_free_text(self):
        import copy
        for change in (lambda x: x.pop(), lambda x: x.reverse(), lambda x: x[0].update(note="text"),
                       lambda x: x[0].update(failures=[0, 0, 0, 1]),
                       lambda x: x[0].update(failures=[1, 0, True, 0]),
                       lambda x: x[0].update(scores=[[2, 73]]),
                       lambda x: x[0].update(scores=[[1, 40], [2, 72]]),
                       lambda x: x[0].update(scores=[])):
            changed = copy.deepcopy(self.notes)
            change(changed["observations"])
            with self.assertRaises(RuntimeError):
                self.check(self.source, changed)
        with self.assertRaises(RuntimeError):
            self.check(Path("docs/results/community/media-review/report.json"), self.notes)

    def test_capture_is_bound_to_trial(self):
        from journey_diagnostics import observe
        row = dict(mission="one", modelTurns=5, missionState="blocked")
        detail = dict(mission=dict(id="one", mode="local", revision=1, localModel="ensemble-qwen3-4b",
                                   deviceTurns=5, state="blocked", goal="private"),
                      tasks=[dict(role="builder", revision=1, failures=3, mission="one", output="private")],
                      artifacts=[dict(kind="verdict", mission="one", revision=1, passed=True,
                                      scores=dict(baseline=23, candidate=72, total=72), body="private")])
        self.assertEqual(observe(row, detail), dict(failures=[0, 0, 0, 1], scores=[[23, 72]]))
        with self.assertRaises(RuntimeError):
            observe(dict(row, mission="two"), detail)
        detail["artifacts"][0]["passed"] = False
        with self.assertRaises(RuntimeError):
            observe(row, detail)
        detail["tasks"][0]["revision"] = 2
        with self.assertRaisesRegex(RuntimeError, "builder"):
            observe(row, detail)


class ReassignmentTest(unittest.TestCase):
    def test_findings_without_failures(self):
        from journey_returns import count
        from ordinary_reports import starts
        events = [[1, 1, 2, 0, 2], [2, 1, 2, 0, 0], [3, 1, 2, 0, 4], [3, 2, 4, 2, 0]]
        self.assertEqual(count(events, [3, 0, 1, 0], 10, ordinary=True),
                         dict(assignments=4, reports=2, repeats=1, turns=2, reportedAgain=1, affected=1))
        with self.assertRaises(RuntimeError):
            count(events, [3, 0, 1, 0], 10)
        other = [[1, 1, 2, 0, 0], [2, 1, 2, 0, 0], [3, 1, 2, 0, 0], [3, 2, 4, 2, 4]]
        self.assertEqual(starts(events), starts(other))
        with self.assertRaises(RuntimeError):
            count(other, [3, 0, 1, 0], 10, ordinary=True)
        other[1][0] = 3
        self.assertNotEqual(starts(events), starts(other))

    def test_returned_file_attempts(self):
        import json
        from journey_returns import check
        root = Path("docs/results")
        src = root / "community/handback/report.json"
        notes = json.loads((root / "community-handback-diagnostics.json").read_bytes())
        receipt = json.loads((root / "community-handback-assignments.json").read_bytes())
        self.assertEqual(check(src, notes, receipt),
                         dict(assignments=139, reports=60, repeats=42, turns=168, reportedAgain=42, affected=8))
        receipt["rows"][0]["message"] = "private"
        with self.assertRaises(RuntimeError):
            check(src, notes, receipt)

    def test_strict_order_same_parent_and_target(self):
        from journey_returns import count
        rows = [[1, 1, 4, 2, 2], [2, 1, 2, 0, 0], [3, 2, 1, 0, 0], [4, 1, 3, 2, 5], [6, 1, 1, 0, 0]]
        self.assertEqual(count(rows, [3, 0, 2, 0], 11),
                         dict(assignments=5, reports=2, repeats=2, turns=4, reportedAgain=1, affected=1))
        for bad in ([2, 1, 3, 2, 1], [1, 1, 3, 1, 2], [1, 1, True, 2, 2],
                    [1, 1, 4, 2, 3], [1, 0, 2, 2, 1], [1, 1, 13, 2, 2]):
            with self.assertRaises(RuntimeError):
                count([bad], [0, 0, 1, 0], 12)

    def test_capture_is_minimal_and_checks_provenance(self):
        import copy
        from journey_returns import project
        row = dict(mission="one", modelTurns=4, missionState="blocked")
        detail = dict(mission=dict(id="one", mode="local", revision=1, localModel="ensemble-qwen3-4b",
                                   deviceTurns=4, state="blocked", goal="private"),
                      next=dict(tasks="", artifacts=""),
                      tasks=[dict(id="one", parent="ab", grant=dict(target="private.js"), state="accepted",
                                  created="2027-01-01T10:00:00Z", role="builder", revision=1, failures=2,
                                  mission="one", attempt="first", output="private", turn=4)],
                      artifacts=[dict(task="one", mission="one", author="first", revision=1, kind="finding",
                                      created="2027-01-01T10:00:01Z", text="private")])
        self.assertEqual(project(row, detail), [[1, 1, 4, 2, 2]])
        for mutate in (lambda d: d["next"].update(tasks="more"), lambda d: d["next"].update(artifacts="more"),
                       lambda d: d["artifacts"][0].update(author="another"),
                       lambda d: d["tasks"][0].update(state="failed"),
                       lambda d: d["tasks"][0].update(parent="")):
            changed = copy.deepcopy(detail)
            mutate(changed)
            with self.assertRaises(RuntimeError):
                project(row, changed)


class AuditTest(unittest.TestCase):
    def test_patch_whitespace(self):
        for path in Path("docs/results").glob("*.patch"):
            for number, line in enumerate(path.read_bytes().splitlines(), 1):
                if line != b" ":
                    self.assertEqual(line.rstrip(), line, f"{path}:{number}")

    def setUp(self):
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        self.root = Path(work.name).resolve()

    def test_exact_delivery(self):
        repo = self.root / "source"
        repo.mkdir()
        git(repo, "init", "--template=", "-q", "--initial-branch=main", "--object-format=sha1")
        mission = "mission_" + "a"*26
        branch = f"refs/heads/isa-review/{mission}-r1"
        data = repo / "f"
        other = repo / "elsewhere"

        def commit(*parents):
            git(repo, "add", "f", "elsewhere")
            return git(repo, "-c", "user.name=Study", "-c", "user.email=study@example.invalid",
                       "commit-tree", git(repo, "write-tree"), *parents,
                       "-m", "Synthetic", stamp="1796119200 +0000")

        data.write_text("before\n")
        other.write_text("untouched\n")
        base = commit()
        data.write_text("after\n")
        patch = self.root / "change.patch"
        patch.write_bytes((git(repo, "diff", "--", "f") + "\n").encode())
        for unexpected in (False, True):
            if unexpected:
                other.write_text("also edited\n")
            tip = commit("-p", base)
            bundle = self.root / f"{unexpected}.bundle"
            git(repo, "update-ref", branch, tip)
            git(repo, "bundle", "create", bundle, branch, "^"+base)
            receipt = dict(commit=tip, parent=base, mission=mission, ref=branch,
                           bundleSHA256=digest(bundle), patchSHA256=digest(patch))
            if unexpected:
                # The review commit and pack have valid hashes but contain
                # an unrelated change outside the selected area.
                with self.assertRaisesRegex(RuntimeError, "bundle tree differs"):
                    verify_tree(repo, base, bundle, patch, receipt)
            else:
                self.assertEqual(verify_tree(repo, base, bundle, patch, receipt), tip)

    def test_unpinned(self):
        archive = self.root / "archive"
        target = self.root / "copy"
        archive.mkdir()
        target.mkdir()
        for file in ("report.json", "plan.json", "usage.json"):
            (archive / file).write_text("{}")
        pins = ("0"*64, digest(archive / "report.json"))
        with self.assertRaisesRegex(RuntimeError, "untrusted study"):
            snapshot(archive, pins, target)
        (archive / "case-01.bundle").symlink_to(archive / "report.json")
        with self.assertRaisesRegex(RuntimeError, "unexpected file"):
            snapshot(archive, pins, target)


class ReviewLimitTest(unittest.TestCase):
    def test_strictly_sequential_findings(self):
        from review_limit import after_two
        a, b = [1, 1, 2, 0, 3], [4, 1, 2, 0, 6]
        for events in (
            [a, [3, 1, 2, 0, 5], [6, 1, 2, 0, 0]],  # start ties first finding
            [a, b, [6, 1, 2, 0, 0]],  # ties second
            [a, [2, 1, 2, 0, 4], [6, 1, 2, 0, 0]],  # parallel
            [a, [4, 1, 2, 0, 0], [7, 1, 2, 0, 0]],  # no second finding
            [a, b, [7, 2, 2, 0, 0]],  # other group
        ):
            self.assertEqual(after_two(events), 0)
        self.assertEqual(after_two([a, b, [7, 1, 2, 0, 0]]), 1)
        # Only the earliest completed pair matters. Count each later job
        # once, even when it follows several different completed pairs.
        self.assertEqual(after_two([a, b, [5, 1, 2, 0, 9], [7, 1, 2, 0, 8],
                                    [8, 1, 2, 0, 9], [10, 1, 2, 0, 0]]), 3)

    def test_rates_include_the_delivery_denominator(self):
        from review_limit import failures
        old = dict(calls=40, tokens=400, accepted=4)
        new = dict(calls=63, tokens=630, accepted=6)
        self.assertEqual(failures(old, new, 105), [])
        self.assertEqual(failures(old, new, 100), ["calls", "tokens"])
        self.assertEqual(failures(old, dict(new, tokens=631), 105), ["tokens"])
        self.assertEqual(failures(old, dict(new, calls=64), 105), ["calls"])

    def test_new_successes_cannot_offset_losses_or_new_loops(self):
        from collections import Counter
        from review_limit import evaluate
        before = Counter(accepted=29, calls=100, tokens=1000, repeats=27)
        after = Counter(accepted=30, calls=101, tokens=1001, repeats=10)
        pair = (set(range(29)), before), (set(range(30)), after)
        self.assertEqual(evaluate({"trial": pair})[-1], [])
        pair[1][0].remove(0)
        pair[1][0].add(30)
        after.update(repeats=1, third=1, high=1)
        self.assertEqual(evaluate({"trial": pair})[-1], [
            ("trial", "retention"), ("combined", "repeats"),
            ("combined", "third"), ("combined", "high")])


if __name__ == "__main__":
    unittest.main()
