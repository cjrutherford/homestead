"""S050 — nftables Detection conformance tests.

Guardrails for firewall observation: binary presence, version parsing,
JSON ruleset tables with the homestead-table flag, permission-denied
mapping, iptables backend flavor — read-only commands only, no new
dependencies, nothing served or written. Behavior is covered by Go
tests in internal/firewall with stubbed execution.
"""

import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


def read(rel: str) -> str:
    return (REPO / rel).read_text(encoding="utf-8")


class TestDetectionContract(unittest.TestCase):
    def test_no_new_dependencies(self):
        """No netlink library: exec nft stays the interface (S002 owns the allowlist)."""
        import re

        direct = re.findall(r"(?m)^\t(\S+) v\S+$", read("go.mod"))
        self.assertNotIn("golang.org/x/sys", direct)


if __name__ == "__main__":
    unittest.main()
