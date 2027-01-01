"""An interrupted collection must never turn the first page into a full ledger."""
from contextlib import redirect_stdout
import io
import unittest

from matrix import process_diagnostic, save_failed_run


def page(low, size, more, revision=1):
    rows = [dict(executor=f"p{n:03}", graded=n) for n in range(low, low+size)]
    result = dict(revision=revision, items=rows)
    if more:
        result["next"] = rows[-1]["executor"]
    return result


class DiagnosticTest(unittest.TestCase):
    def collect(self, *pages, seconds=3):
        calls = []

        def run(command, mid, *args, **kw):
            self.assertEqual((command, mid), ("executors", "m"))
            self.assertGreater(kw["seconds"], 0)
            self.assertLessEqual(kw["seconds"], seconds)
            calls.append(args)
            item = pages[len(calls)-1]
            if isinstance(item, Exception):
                raise item
            return item

        with redirect_stdout(io.StringIO()):
            found = process_diagnostic(run, "m", seconds=seconds)
        return found, calls

    def test_two_pages_and_exact_boundaries(self):
        for size in (0, 1, 16, 17, 24, 32, 57):
            pages = [page(n, min(size-n,16), n+16<size) for n in range(0, max(1,size), 16)]
            result, calls = self.collect(*pages)
            self.assertEqual(result, page(0, size, False))
            self.assertEqual(calls, [()] + [(p["next"],) for p in pages[:-1]])

    def test_partial(self):
        first = page(0,16,True)
        for last in (TimeoutError(), page(16, 8, False, 2), first, {}, page(16,0,False),
                     page(16, 17, False), dict(page(16,16,True),next="wrong"),
                     page(15,8,False),page(16,4,True)):
            result, calls = self.collect(first, last)
            self.assertEqual(calls, [(), ("p015",)])
            self.assertEqual(result, dict(first, incomplete=True))
        self.assertEqual(self.collect(seconds=0), (dict(items=[],incomplete=True), []))

    def test_best_effort_capture_keeps_other_evidence(self):
        saved = {}
        def run(command, *args, **kwargs):
            if command == "executors":
                if args == ("m",):
                    return page(0, 16, True)
                raise TimeoutError()
            return dict(observed=command)
        with redirect_stdout(io.StringIO()):
            save_failed_run(run, saved.__setitem__, "m")
        self.assertEqual(saved["failure-status.json"], {"observed":"status"})
        self.assertTrue(saved["failure-executors.json"]["incomplete"])
        self.assertEqual(saved["failure-activity.json"], {"observed":"activity"})


if __name__ == "__main__":
    unittest.main()
