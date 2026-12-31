"""Parse CPU sets without changing the caller's affinity or starting a guest."""

from copy import deepcopy
from pathlib import Path
import runpy
import unittest

from policy_audit import check_placement

spec = runpy.run_path(str(Path(__file__).with_name("linux-capacity")))


class PlacementTest(unittest.TestCase):
    def test_partition(self):
        parse = spec["processors"]
        validate = spec["partition"]
        self.assertEqual(parse("7,0-3,5"), [0, 1, 2, 3, 5, 7])
        for bad in ("", "1, 2", "0-", "4-2", "1-4,2", "3,3", "@", "0;id", "-2", "9999999"):
            with self.assertRaises(ValueError):
                parse(bad)
        available = set(range(4))
        validate(dict(database=[3], control=[0], workers=[1, 2]), available)
        for mask in ([0], [3], [4], []):
            with self.assertRaises(ValueError):
                validate(dict(database=[3], control=[0], workers=mask), available)

    def test_claims(self):
        data = dict(profile="policy-trial", succeeded=True, binarySha256="a"*64, machine="aarch64",
                    kernel="6.18.71-0-virt", postgres="postgres (PostgreSQL) 17.12", observedPostgres=[1],
                    requested=dict(workers=[2, 3], control=[0], database=[1]),
                    observedLaunches=dict(worker=2, api=1, peer=1, replay=2))
        check_placement(data, 500, 2, 60, 500)
        stopped = dict(data, profile="policy-stop-scale", observedLaunches=dict(api=1, peer=1, worker=20))
        check_placement(stopped, 26000, 20, 60, 27000, stopped=True)
        for wrong in (dict(stopped, profile="policy-reserve"), dict(stopped, observedLaunches=dict(
                api=1, peer=1, worker=20, replay=1))):
            with self.assertRaises(RuntimeError):
                check_placement(wrong, 26000, 20, 60, 27000, stopped=True)
        with self.assertRaises(RuntimeError):
            check_placement(stopped, 26000, 20, 60, 27000)
        for field, value in (("succeeded", False), ("profile", "policy-reserve"), ("observedPostgres", [0]),
                             ("observedLaunches", dict(data["observedLaunches"], peer=0)),
                             ("requested", dict(data["requested"], workers=[1, 2])),
                             ("requested", dict(data["requested"], control=[-1]))):
            bad = deepcopy(data)
            bad[field] = value
            with self.assertRaises(RuntimeError):
                check_placement(bad, 500, 2, 60, 500)


if __name__ == "__main__":
    unittest.main()
