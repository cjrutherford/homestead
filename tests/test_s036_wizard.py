"""S036 — Wizard Framework conformance tests.

Guardrails for resumable wizards: server-persisted step plus opaque
payload, shell with progress and back navigation, thin progress service,
and the claim wizard migrated onto both with step-only persistence (no
secrets in wizard state). Framework behavior is covered by Go tests in
internal/wizard and internal/server plus Vitest specs run via make
dashboard-test.
"""

import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
DASH = REPO / "dashboard"


def read_dash(rel: str) -> str:
    return (DASH / rel).read_text(encoding="utf-8")


class TestClaimMigration(unittest.TestCase):

    def test_claim_persists_steps_not_secrets(self):  # S533 keep: claim wizard progress never persists tokens or passwords; no spec.ts behaviour test yet
        """Progress saves carry step names only — never tokens or passwords."""
        src = read_dash("src/app/claim/claim.ts")
        self.assertIn("wizards.save(", src)
        self.assertNotIn("savePassword", src)
        self.assertNotIn("saveToken", src)
        self.assertNotIn("password, confirm", src.replace("submitAdmin(username: string, password: string, confirm: string)", ""))


if __name__ == "__main__":
    unittest.main()
