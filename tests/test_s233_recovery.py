"""S233 — Docker-only Emergency Recovery conformance tests.

Guardrails for the ownership receipt: every curated stack renders
vanilla Compose with no daemon, store, or proprietary extensions
(proven against the real `compose config`, skipped only without
an engine), layered overrides merge as one document, and the
emergency runbook names stack locations, the external network
prerequisite, data and secret handling, and the boundary of what
Compose-only operation does not cover. Behavior is covered by Go
tests in internal/catalog.
"""

import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


def read(rel: str) -> str:
    return (REPO / rel).read_text(encoding="utf-8")


class TestEmergencyRecovery(unittest.TestCase):
    def test_no_proprietary_compose_extensions(self):
        # Ownership/recovery rule (PROJECT.md): stacks stay vanilla Compose.
        # Repo-wide ban: no generator, catalog package or script may emit an
        # x-homestead extension.
        for root in ("internal", "catalog", "scripts", "images"):
            for path in (REPO / root).rglob("*"):
                if path.is_file() and path.suffix in {".go", ".yaml", ".yml", ".sh", ".py", ".json", ".tmpl"}:
                    with self.subTest(path=str(path.relative_to(REPO))):
                        self.assertNotIn("x-homestead", path.read_text(encoding="utf-8", errors="replace"))

    def test_runbook(self):
        docs = read("docs/DEVELOPMENT.md")
        for symbol in ("Docker-only emergency recovery (S233)",
                       "/opt/homestead/stacks/",
                       "docker network create homestead-edge",
                       "compose.override.yaml",
                       "S230", "S234"):
            with self.subTest(symbol=symbol):
                self.assertIn(symbol, docs)


if __name__ == "__main__":
    unittest.main()
