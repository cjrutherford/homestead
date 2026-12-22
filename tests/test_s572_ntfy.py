"""S572: ntfy is closed by default and Homestead sets it up."""
import unittest
from pathlib import Path

import yaml

ROOT = Path(__file__).resolve().parent.parent


class S572NtfyTest(unittest.TestCase):
    def test_nothing_is_open_without_an_account(self):
        m = yaml.safe_load((ROOT / "catalog/ntfy.yaml").read_text(encoding="utf-8"))
        env = m["services"][0]["environment"]
        self.assertEqual(env["NTFY_AUTH_DEFAULT_ACCESS"], "deny-all")
        self.assertEqual(env["NTFY_REQUIRE_LOGIN"], "true")
        self.assertEqual(env["NTFY_ENABLE_SIGNUP"], "false")
        # Messages stay in memory, and only Homestead signals ntfy.sh.
        self.assertNotIn("NTFY_CACHE_FILE", env)
        self.assertNotIn("NTFY_UPSTREAM_BASE_URL", env)
        self.assertEqual(m["firstrun"]["account"], "homestead-admin")


if __name__ == "__main__":
    unittest.main()
