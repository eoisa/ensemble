"""An incomplete or late local return cannot support an early-exit claim."""

from contextlib import redirect_stdout
import copy
import io
from pathlib import Path
import tempfile
import unittest

from policy_stop import check_signals, local_reports


class Two:
    slots, workers = 1300, 2


class StopSignals(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.root = Path(folder.name)
        for i in range(1, 4):
            path = self.root / f"worker-{i}.log"
            log = f"time INFO ensemble worker ready slots={2 if i == 1 else Two.slots} demo=true\n"
            if i != 1:
                log += ("time INFO interrupted calls returned locally calls=1300 "
                        "signalUs=1010000 leftUs=1500000 elapsedUs=490000\n")
            path.write_text(log)
        self.data = dict(stop=dict(receipt={
            "startedAt": "1970-01-01T00:00:00Z",
            "lockedAt": "1970-01-01T00:00:01Z",
            "fencedAt": "1970-01-01T00:00:02Z",
        }), signals=local_reports(self.root, Two))

    def test_completion(self):
        with redirect_stdout(io.StringIO()):
            check_signals(self.data, Two)
        for change in (dict(worker=2), dict(calls=1299), dict(signalUs=999999, elapsedUs=500001),
                       dict(leftUs=2000001, elapsedUs=990001), dict(elapsedUs=1), dict(worker=True)):
            data = copy.deepcopy(self.data)
            data["signals"][0].update(change)
            with self.subTest(change=change), self.assertRaises(RuntimeError):
                check_signals(data, Two)

    def test_duplicate_or_missing(self):
        file = self.root / "worker-2.log"
        file.write_text(file.read_text() + file.read_text().splitlines()[-1] + "\n")
        with self.assertRaises(RuntimeError):
            local_reports(self.root, Two)
        file.unlink()
        with self.assertRaises(RuntimeError):
            local_reports(self.root, Two)


if __name__ == "__main__":
    unittest.main()
