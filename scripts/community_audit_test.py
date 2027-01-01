"""Synthetic negative controls for the learning community delivery archive."""

from pathlib import Path
import tempfile
import unittest

from community_audit import decision, snapshot, verify_tree
from handoff import git
from mission_bench import local_usage
from product_journeys import digest


class UsageTest(unittest.TestCase):
    def setUp(self):
        self.mission = dict(state="blocked", deviceTurns=2)
        self.normal = dict(attempt="one", provider="local/isa-qwen3-4b", reference="reply",
                           charged=0, reserved=0, state="settled", input=320, output=55)
        self.void = dict(attempt="two", provider="local/isa-qwen3-4b",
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
        detail = dict(mission=dict(id="one", mode="local", revision=1, localModel="isa-qwen3-4b",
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


class AuditTest(unittest.TestCase):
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


if __name__ == "__main__":
    unittest.main()
