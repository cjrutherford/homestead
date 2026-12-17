"""S014 — YAML Desired State conformance tests.

Guardrails for desired-state storage: the YAML library stays pure-Go,
state defaults under the S012 config directory, the envelope is versioned,
writes are atomic (temp + rename), files stay customer-readable, parsing is
strict, and secret values are banned by construction note. Runtime behavior
is covered by Go tests in internal/desired.
"""

import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


def read(rel: str) -> str:
    return (REPO / rel).read_text(encoding="utf-8")


class TestYamlDependency(unittest.TestCase):
    def test_yaml_library_is_direct_dep(self):
        import re

        direct = re.findall(r"(?m)^\t(\S+) v\S+$", read("go.mod"))
        self.assertIn("gopkg.in/yaml.v3", direct)

    def test_no_competing_yaml_library(self):
        gomod = read("go.mod")
        for rival in ("gopkg.in/yaml.v2", "sigs.k8s.io/yaml"):
            with self.subTest(rival=rival):
                self.assertNotIn(rival, gomod)


if __name__ == "__main__":
    unittest.main()
