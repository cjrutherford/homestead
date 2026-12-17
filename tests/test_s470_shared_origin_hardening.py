"""S470 - shared-origin hardening: names, edge strips, headers, docs."""

import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


def read(rel):
    return (REPO / rel).read_text(encoding="utf-8")


class SharedOriginHardening(unittest.TestCase):
    def test_slice_docs(self):
        doc = read("docs/slices/S470-shared-origin-hardening.md")
        self.assertIn("Re-login needed once", doc)
        self.assertIn("S470", read("docs/SLICE_INDEX.md"))
        self.assertIn("S470", read("docs/DEFERRED.md"))


if __name__ == "__main__":
    unittest.main()
