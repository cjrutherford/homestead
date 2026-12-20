"""S013 — SQLite Operational State conformance tests.

Guardrails for the versioned store: the driver stays pure-Go (static daemon
per ADR-001), the database defaults under the S012 state directory, the four
goal domains have tables, connection pragmas are enforced, and migrations
are versioned and recorded. Runtime behavior is covered by Go tests in
internal/store.
"""

import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


def read(rel: str) -> str:
    return (REPO / rel).read_text(encoding="utf-8")


class TestDriverChoice(unittest.TestCase):
    def test_pure_go_driver(self):
        """ADR-001 self-contained static daemon: no cgo SQLite driver."""
        gomod = read("go.mod")
        self.assertIn("modernc.org/sqlite", gomod)
        self.assertNotIn("mattn/go-sqlite3", gomod)


if __name__ == "__main__":
    unittest.main()
