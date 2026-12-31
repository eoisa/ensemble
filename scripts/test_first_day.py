"""Check the illustration's byte allowlist independently of bundle approval."""
from pathlib import Path
import unittest

from first_day import PINS, reviewed


class FixedProduct(unittest.TestCase):
    def test_only_read_the_known_six_files(self):
        for name, (old, new) in PINS.items():
            raw = Path("examples/intake", name + ".js").read_bytes()
            self.assertEqual(raw, reviewed(raw, name, 0).encode())
            self.assertNotEqual(old, new)
            with self.assertRaises(RuntimeError):
                reviewed(raw, name, 1)
            for side in [0, 1]:
                with self.assertRaises(RuntimeError):
                    reviewed(raw + b"\n", name, side)


if __name__ == "__main__":
    unittest.main()
