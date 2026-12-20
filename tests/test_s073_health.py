"""S073 — Docker Health API conformance tests.

Guardrails for read-only Engine health: versions plus image, container,
and network inventory over the Unix socket with stdlib HTTP (no SDK),
served on one endpoint, printed by the CLI — with unreachable daemons
reported as data. Lifecycle stays in the Compose CLI (S074/S075).
Behavior is covered by Go tests in internal/docker, internal/server,
internal/apiclient, and cmd/homesteadctl.
"""

import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


def read(rel: str) -> str:
    return (REPO / rel).read_text(encoding="utf-8")


class TestHealthContract(unittest.TestCase):
    def test_parity_row(self):
        parity = read("docs/PARITY.md")
        self.assertIn("| GET | /api/v1/docker/health |", parity)


if __name__ == "__main__":
    unittest.main()
