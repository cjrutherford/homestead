"""S471 - move plan from a subdomain to a subpath, read `publish`, docs."""

import re
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent


def read(rel):
    return (REPO / rel).read_text(encoding="utf-8")


class MoveToSubpath(unittest.TestCase):
    def test_never_publish_field_is_gone(self):
        for p in sorted((REPO / "catalog").glob("*.yaml")):
            self.assertNotIn("\nnever_publish:", "\n" + p.read_text(encoding="utf-8"), p.name)

    def test_surfaces_and_docs(self):
        self.assertIn("S471", read("docs/PARITY.md"))
        self.assertIn("S471", read("docs/SLICE_INDEX.md"))
        self.assertIn("PLAT-TUNNEL-8", read("docs/reviews/OWNER_ACCEPTANCE_CHECKLIST.md"))
        self.assertTrue(re.search(r"^- S471:", read("docs/DEFERRED.md"), re.M))
        self.assertTrue((REPO / "docs/slices/S471-move-plan-subdomain-to-subpath.md").exists())

    def test_no_app_moved(self):
        # S472 moved Navidrome, S474 Komga, S475 Paperless-ngx, S476 Linkding; S473 to S477 move the rest; this slice changes no package serving.
        for name in ("audiobookshelf", "freshrss"):
            self.assertNotRegex(read("catalog/%s.yaml" % name), r"(?m)^serve: path")


if __name__ == "__main__":
    unittest.main()
