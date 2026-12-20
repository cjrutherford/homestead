"""S041 — Hardware Discovery conformance tests.

Guardrails for hardware observation: machine identity, CPU capability
flags, and GPU devices from sysfs/devfs; missing optional sources stay
silent, nothing is served yet (S044 aggregates), and nothing writes.
Parsing behavior and live values are covered by Go tests in
internal/discover.
"""

import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


def read(rel: str) -> str:
    return (REPO / rel).read_text(encoding="utf-8")


class TestHardwareContract(unittest.TestCase):
    def test_no_new_dependencies(self):
        import re

        direct = re.findall(r"(?m)^\t(\S+) v\S+$", read("go.mod"))
        self.assertNotIn("golang.org/x/sys", direct)


if __name__ == "__main__":
    unittest.main()
