"""S492 - recovery key rotation on both surfaces."""

import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


def read(rel):
    return (REPO / rel).read_text(encoding="utf-8")


class TestRotation(unittest.TestCase):
    def test_docs(self):
        self.assertIn("backups/identity/rotate", read("docs/PARITY.md"))
        self.assertIn("backup identity export/rotate", read("docs/PARITY_FLAGS.md"))
        self.assertIn("S492", read("docs/SLICE_INDEX.md"))
        self.assertIn("Amendment S492", read("docs/adr/ADR-022-backup-encryption-format.md"))
        self.assertIn("S492", read("docs/DEFERRED.md"))
        self.assertIn("PLAT-BACKUP-4", read("docs/reviews/OWNER_ACCEPTANCE_CHECKLIST.md"))
        self.assertTrue(list((REPO / "docs" / "slices").glob("S492-*.md")))


if __name__ == "__main__":
    unittest.main()
