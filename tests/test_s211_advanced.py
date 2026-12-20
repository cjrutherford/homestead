"""S211 — Advanced Administration Link conformance tests.

Guardrails for the expert link: the Dockge route constructor
hard-codes local exposure with internal TLS so the engine-control
interface cannot describe anything wider, the engine assessment
proves the posture aligned and finding-free, the API serves the
link read-only with installed status from engine labels, and the
dashboard Advanced page states the policy beside the link without
changing anything. Behavior is covered by Go tests in
internal/docker and internal/server plus dashboard specs.
"""

import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


def read(rel: str) -> str:
    return (REPO / rel).read_text(encoding="utf-8")


class TestAdvancedLink(unittest.TestCase):
    def test_parity_row(self):
        matrix = read("docs/PARITY.md")
        for symbol in ("| /api/v1/dockge |", "`dockge`"):
            with self.subTest(symbol=symbol):
                self.assertIn(symbol, matrix)


if __name__ == "__main__":
    unittest.main()
