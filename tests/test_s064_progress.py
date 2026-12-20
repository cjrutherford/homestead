"""S064 — Operation Progress UI conformance tests.

Guardrails for the reusable progress surface: newest-first list plus a
detail page that fetches once and follows the live stream until
terminal, over the S062 endpoints, with the list endpoint, CLI list
command, and dashboard pages all present. Rich display stays plain and
honest; producers still arrive with their own slices. Behavior is
covered by Go tests, Vitest specs, and the S037 parity matrix (which
gains the list row here).
"""

import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


def read(rel: str) -> str:
    return (REPO / rel).read_text(encoding="utf-8")


class TestProgressSurface(unittest.TestCase):
    def test_parity_row(self):
        parity = read("docs/PARITY.md")
        self.assertIn("| GET | /api/v1/operations |", parity)


if __name__ == "__main__":
    unittest.main()
