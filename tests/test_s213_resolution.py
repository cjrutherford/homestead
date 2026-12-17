"""S213 — Drift Resolution conformance tests.

Guardrails for the choices: recorded content pairs both sides for
review, accept adopts current files as managed, restore rewrites
recorded bytes with generated modes and converges through an
operation, clean stacks report no-op instead of empty operations,
and unknown actions refuse. Behavior is covered by Go tests in
internal/catalog and internal/server plus dashboard specs.
"""

import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


def read(rel: str) -> str:
    return (REPO / rel).read_text(encoding="utf-8")


class TestDriftResolution(unittest.TestCase):
    def test_parity_rows(self):
        matrix = read("docs/PARITY.md")
        for symbol in ("| /api/v1/catalog/{name}/drift |",
                       "`driftReview`", "`driftResolve`"):
            with self.subTest(symbol=symbol):
                self.assertIn(symbol, matrix)


if __name__ == "__main__":
    unittest.main()
