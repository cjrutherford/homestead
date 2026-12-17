"""S203 — Application SSO Metadata conformance tests.

Guardrails for SSO posture: manifests declare one of
unsupported/optional/recommended/required with protocols drawn
from the identity capabilities, support without a protocol and
protocols on unsupported apps both refuse, unset reads as
unsupported, and every curated package pins an honest posture —
clients optional with the protocols upstream supports, the
provider itself unsupported. Behavior is covered by Go tests in
internal/catalog.
"""

import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


class TestSSOMetadata(unittest.TestCase):

    def test_curated_postures(self):
        catalog = REPO / "catalog"
        want = {
            "authentik": ["class: unsupported"],
            "immich": ["class: optional", "protocols: [oidc]"],
            "jellyfin": ["class: optional", "protocols: [oidc, saml]"],
            "nextcloud": ["class: optional", "protocols: [oidc, saml, ldap]"],
        }
        for name, symbols in want.items():
            text = (catalog / f"{name}.yaml").read_text(encoding="utf-8")
            for symbol in symbols:
                with self.subTest(package=name, symbol=symbol):
                    self.assertIn(symbol, text)


if __name__ == "__main__":
    unittest.main()
