"""Synthetic negative controls for the learning community delivery archive."""

from pathlib import Path
import tempfile
import unittest

from community_audit import snapshot, verify_tree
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
