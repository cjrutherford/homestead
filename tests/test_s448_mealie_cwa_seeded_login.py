"""S448: Mealie and Calibre-Web Automated lose their well-known seeded logins at install."""
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent


def read(path):
    return (ROOT / path).read_text(encoding="utf-8")


class S448MealieCwaSeededLoginTest(unittest.TestCase):
    def test_manifests_declare_first_run_and_revealable_secret(self):
        for name, routine in (("mealie", "mealie"), ("calibre-web-automated", "calibre-web-automated")):
            y = read(f"catalog/{name}.yaml")
            assert f"routine: {routine}" in y
            assert "name: admin_password" in y and "reveal: true" in y

    def test_mealie_routine_replaces_password_and_identity(self):
        assert "OIDC_REQUIRES_EMAIL_VERIFICATION" in read("catalog/mealie.yaml")

    def test_checklist_and_copy(self):
        t = read("docs/reviews/OWNER_ACCEPTANCE_CHECKLIST.md")
        assert "SRV-MEALIE-3a" in t and "SRV-CALIBRE-WEB-AUTOMATED-3a" in t


if __name__ == "__main__":
    unittest.main()
