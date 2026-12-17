"""S221 — First-run Local Discovery conformance tests.

Guardrails for LAN discoverability without public prerequisites:
the daemon answers homestead.local A records plus a service
advertisement carrying live claim state, scoped to IPv4
multicast-capable LAN interfaces with no probing (single
appliance per LAN by design), startup conflicts failing loudly
instead of silently undiscoverable, and discovery never failing
the boot. Behavior is covered by Go tests in internal/mdns
including a loopback socket round-trip.
"""

import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


def read(rel: str) -> str:
    return (REPO / rel).read_text(encoding="utf-8")


class TestLocalDiscovery(unittest.TestCase):
    def test_no_new_dependencies(self):
        modem = read("go.mod")
        self.assertNotIn("miekg/dns", modem)
        self.assertNotIn("mdns", modem)


if __name__ == "__main__":
    unittest.main()
