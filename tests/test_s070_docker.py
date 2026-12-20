"""S070 — Docker Detection conformance tests.

Guardrails for platform observation: Engine plus API versions and the
Compose v2 plugin version through the CLI, with legacy v1 flagged —
read-only invocations only, no new dependencies, nothing served or
written. Runtime health belongs to S073, installation to S071/S072.
Behavior is covered by Go tests in internal/docker with stubbed
execution.
"""

import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


def read(rel: str) -> str:
    return (REPO / rel).read_text(encoding="utf-8")


class TestDockerContract(unittest.TestCase):
    def test_no_new_dependencies(self):
        """CLI observation needs no SDK; the S002 allowlist is untouched."""
        self.assertNotIn("docker/docker", read("go.mod"))


if __name__ == "__main__":
    unittest.main()
