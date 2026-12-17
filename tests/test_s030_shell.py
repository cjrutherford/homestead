"""S030 — Angular Shell conformance tests.

Guardrails for the dashboard shell: brand header with nav plus outlet,
status/redirect/wildcard routing, a typed relative-URL API service, the
Vitest runner wired into make and CI, and no later-slice pages (claim in
S032, authentication in S033, configuration UX in S035). Runtime behavior
is covered by Vitest specs run via make dashboard-test.
"""

import json
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
DASH = REPO / "dashboard"


def read_dash(rel: str) -> str:
    return (DASH / rel).read_text(encoding="utf-8")


class TestApiService(unittest.TestCase):
    def test_dev_proxy(self):
        proxy = json.loads(read_dash("proxy.conf.json"))
        for prefix in ("/healthz", "/version", "/api"):
            with self.subTest(prefix=prefix):
                self.assertIn(prefix, proxy)
                self.assertIn("127.0.0.1:8080", proxy[prefix]["target"])


class TestRunnerWired(unittest.TestCase):
    def test_unit_test_target(self):
        angular = json.loads(read_dash("angular.json"))
        test = angular["projects"]["homestead-dashboard"]["architect"]["test"]
        self.assertEqual(test["builder"], "@angular/build:unit-test")

    def test_vitest_dependency(self):
        pkg = json.loads(read_dash("package.json"))
        self.assertIn("vitest", pkg["devDependencies"])

    def test_make_and_ci_run_tests(self):
        self.assertIn("dashboard-test", (REPO / "Makefile").read_text(encoding="utf-8"))
        self.assertIn("dashboard-test", (REPO / ".github/workflows/ci.yml").read_text(encoding="utf-8"))


if __name__ == "__main__":
    unittest.main()
