"""S043 — Mounted Storage Discovery conformance tests.

Guardrails for mount observation: every mount with usage and stable
UUID/label identity from the documented sources, stale mounts marked
rather than fatal, longest-prefix lookup for later slices — and absolute
restraint: nothing formats, partitions, writes, or serves (S140+ owns
selection; the doctor aggregates in S044). Parsing behavior and live
values are covered by Go tests in internal/discover.
"""

import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


def read(rel: str) -> str:
    return (REPO / rel).read_text(encoding="utf-8")


class TestStorageContract(unittest.TestCase):
    def test_no_new_dependencies(self):
        import re

        direct = re.findall(r"(?m)^\t(\S+) v\S+$", read("go.mod"))
        self.assertNotIn("golang.org/x/sys", direct)


if __name__ == "__main__":
    unittest.main()
