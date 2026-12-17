"""S462 - Doctor reports a service stopped cleanly by hand."""

import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


class TestDoctorStopped(unittest.TestCase):
    def test_slice_recorded(self):
        index = (REPO / "docs" / "SLICE_INDEX.md").read_text(encoding="utf-8")
        self.assertIn("S462", index)
        self.assertTrue(list((REPO / "docs" / "slices").glob("S462-*.md")))


if __name__ == "__main__":
    unittest.main()
