"""S223 — Domain Onboarding conformance tests.

Guardrails for connecting the customer domain: onboarding gates
on the security baseline with failing legs named, proves provider
ownership through the domain flow, records the validated plan as
the single connected domain under the acting owner, re-runs
converge by replacing, failed gates and proofs record nothing,
and actorless attempts refuse. Behavior is covered by Go tests in
internal/onboard over schema v16.
"""

import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


def read(rel: str) -> str:
    return (REPO / rel).read_text(encoding="utf-8")


class TestDomainOnboarding(unittest.TestCase):

    def test_no_new_surfaces(self):
        matrix = read("docs/PARITY.md")
        self.assertNotIn("onboard", matrix.lower())


if __name__ == "__main__":
    unittest.main()
