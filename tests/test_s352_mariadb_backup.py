"""S352 — MariaDB/MySQL backup export conformance tests.

Guardrails for the F2 foundation: MariaDB and MySQL join the server
database kinds the catalog can declare, dumps use each engine's own
client with one consistent snapshot and no password in argv, the
password secret resolves for scheduled backups, and password setting or
verification refuses clearly instead of half-working. Behavior is
covered by Go tests in internal/backup and internal/catalog.
"""

import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


def read(rel: str) -> str:
    return (REPO / rel).read_text(encoding="utf-8")


class TestMariaDBBackupContract(unittest.TestCase):
    def test_restore_is_documented(self):
        runbook = read("docs/architecture/BACKUP_RESTORE_RUNBOOK.md")
        for symbol in ("### MariaDB and MySQL",
                       "```sh runbook mariadb-up",
                       "```sh runbook mariadb-restore",
                       'MYSQL_PWD="$DBPASS"',
                       '"$DBCLIENT"'):
            with self.subTest(symbol=symbol):
                self.assertIn(symbol, runbook)

    def test_slice_is_recorded(self):
        plan = read("docs/SLICE_PLAN.md")
        self.assertIn("| S352 | MariaDB/MySQL backup export (F2)", plan)
        self.assertIn("S352", read("docs/SLICE_INDEX.md"))
        self.assertIn("S352", read("docs/DEVELOPMENT.md"))


if __name__ == "__main__":
    unittest.main()
