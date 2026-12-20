"""S456 slice recorded and wired."""

import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


def read(*p):
    return (REPO.joinpath(*p)).read_text(encoding="utf-8")


class TestS456(unittest.TestCase):
    def test_slice_recorded(self):
        self.assertIn("S456", read("docs", "SLICE_INDEX.md"))
        self.assertTrue(list((REPO / "docs" / "slices").glob("S456-*.md")))


if __name__ == "__main__":
    unittest.main()
