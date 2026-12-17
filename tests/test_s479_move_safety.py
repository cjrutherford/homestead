"""S479 - public-name move safety."""

import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


def read(rel):
    return (REPO / rel).read_text(encoding="utf-8")


class MoveSafety(unittest.TestCase):
    def test_doctor_check(self):
        self.assertIn('"public-name-plan"', read("internal/server/doctorlive.go"))
        self.assertIn("public-name-plan", read("docs/PARITY.md"))

    def test_docs(self):
        self.assertIn("S479", read("docs/SLICE_INDEX.md"))
        self.assertIn("S479", read("docs/SLICE_PLAN.md"))
        self.assertIn("S479", read("docs/DEFERRED.md"))
        self.assertTrue((REPO / "docs/slices/S479-public-name-move-safety.md").exists())


if __name__ == "__main__":
    unittest.main()
