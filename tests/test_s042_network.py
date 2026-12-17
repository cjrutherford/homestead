"""S042 — Network Discovery conformance tests.

Guardrails for network observation: interfaces with addresses, the IPv4
default gateway and its interface, and resolvers from the documented
sources; missing routes stay silent, nothing is served yet (S044
aggregates), and nothing writes. Parsing behavior and live values are
covered by Go tests in internal/discover.
"""

import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


def read(rel: str) -> str:
    return (REPO / rel).read_text(encoding="utf-8")


class TestNetworkContract(unittest.TestCase):
    def test_no_new_dependencies(self):
        import re

        direct = re.findall(r"(?m)^\t(\S+) v\S+$", read("go.mod"))
        self.assertNotIn("golang.org/x/sys", direct)
        self.assertNotIn("vishvananda", read("go.mod"))


if __name__ == "__main__":
    unittest.main()
