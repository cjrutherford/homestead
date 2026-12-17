"""S071 — Debian Docker Installation conformance tests.

Guardrails for the first operation producer: a planned Docker CE plus
Compose v2 install for Debian-family distros, executed step by step
through the S061 runner with per-step idempotent skips and a closing
verify. No new dependencies (stdlib exec plus fetch); surfacing belongs
to the bootstrap (S220) and future Docker UX. Behavior is covered by Go
tests in internal/docker with stubbed execution.
"""

import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


def read(rel: str) -> str:
    return (REPO / rel).read_text(encoding="utf-8")


class TestInstallContract(unittest.TestCase):
    def test_no_new_dependencies(self):
        self.assertNotIn("apt-go", read("go.mod"))


if __name__ == "__main__":
    unittest.main()
