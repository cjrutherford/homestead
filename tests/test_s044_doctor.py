"""S044 — System Doctor conformance tests.

Guardrails for explainable diagnostics: thresholded checks with stable
names over the S040-S043 facts, served on one endpoint, consumed by the
Go client, the CLI (exit 1 on failure), and the status page. Thresholds
are S044 baselines, documented as tunable. Behavior is covered by Go
tests in internal/doctor, internal/server, internal/apiclient, and
cmd/homesteadctl plus Vitest specs run via make dashboard-test.
"""

import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


def read(rel: str) -> str:
    return (REPO / rel).read_text(encoding="utf-8")


class TestDoctorContract(unittest.TestCase):
    def test_parity_row(self):
        parity = read("docs/PARITY.md")
        self.assertIn("| GET | /api/v1/doctor |", parity)
        self.assertIn("`doctor`", parity)


if __name__ == "__main__":
    unittest.main()
