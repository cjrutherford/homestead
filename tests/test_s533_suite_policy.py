"""S533 — the Python suite is a policy suite.

Python tests check documents, the catalog, scripts, packaging and CI, and
run scripts. They do not assert that strings exist in product source
(internal/, cmd/, dashboard/, images/): behaviour is tested by `go test`
and the dashboard specs, and presence checks break on refactors while
proving nothing at runtime.

A test file may read product source only when it is listed here with its
reason. Adding a file to this list needs one of these reasons:
- parity: cross-checks PARITY.md / PARITY_FLAGS.md or the two surfaces;
- drift: compares two copies or two codebases that must agree;
- build: checks project/build configuration (package.json, angular.json);
- ban: a repository-wide prohibition (ownership, privacy);
- safety: guards a safety invariant with no behaviour test yet — mark the
  method `# S533 keep: <invariant>` and record it in docs/DEFERRED.md.
"""

import re
import unittest
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
TESTS = REPO / "tests"

SOURCE_REF = re.compile(r"""["'](internal|cmd|dashboard|images)(["']|/)""")

ALLOWED = {
    "test_s000_constitution.py": "parity",
    "test_s002_repository_bootstrap.py": "build",
    "test_s011_systemd.py": "build",
    "test_s030_shell.py": "build",
    "test_s031_embed.py": "build",
    "test_s036_wizard.py": "safety",
    "test_s037_parity.py": "parity",
    "test_s169_parity.py": "parity",
    "test_s233_recovery.py": "ban",
    "test_s254_craft_wrapper.py": "safety",
    "test_s268_storage_classes.py": "drift",
    "test_s307_install_guide.py": "parity",
    "test_s332_release.py": "drift",
    "test_s340_app_icons.py": "drift",
    "test_s368_tasks_package.py": "safety",
    "test_s369_projects_package.py": "drift",
    "test_s370_records_package.py": "drift",
    "test_s371_notes_package.py": "drift",
    "test_s372_contacts_package.py": "drift",
    "test_s373_inventory_package.py": "drift",
    "test_s374_time_tracking_package.py": "drift",
    "test_s375_circuits_package.py": "drift",
    "test_s376_parametric_package.py": "drift",
    "test_s377_three_d_package.py": "drift",
    "test_s378_solitaire_package.py": "drift",
    "test_s379_sudoku_package.py": "drift",
    "test_s380_expense_package.py": "drift",
    "test_s423_source_offer.py": "drift",
    "test_s436_api_client_package.py": "drift",
    "test_s465_read_link_public_origin.py": "drift",
    "test_s467_everything_no_first_run.py": "drift",
    "test_s468_everything_edge_down.py": "drift",
    "test_s479_move_safety.py": "parity",
    "test_s486_parity_flags.py": "parity",
    "test_s494_guide_builder.py": "drift",
    "test_s495_guide_content.py": "parity",
    "test_s510_fieldwork_branding.py": "drift",
}

REASONS = {"parity", "drift", "build", "ban", "safety"}

# A slice-number comparison against a literal, the shape of copied test
# templates that left dead branches behind.
DEAD_BRANCH = re.compile(r'if\s+"S\d+"\s*==\s*"S\d+"')


def test_files():
    return sorted(p for p in TESTS.glob("test_*.py") if p.name != Path(__file__).name)


class TestPythonSuitePolicy(unittest.TestCase):
    def test_only_listed_files_read_product_source(self):
        for path in test_files():
            if SOURCE_REF.search(path.read_text(encoding="utf-8")):
                with self.subTest(file=path.name):
                    self.assertIn(path.name, ALLOWED,
                                  "reads product source; test behaviour in Go or the dashboard specs, "
                                  "or list the file in ALLOWED with a reason")

    def test_allow_list_is_current(self):
        for name, reason in ALLOWED.items():
            with self.subTest(file=name):
                self.assertIn(reason, REASONS)
                self.assertTrue((TESTS / name).is_file(), "listed file no longer exists")

    def test_safety_keeps_are_marked_and_recorded(self):
        deferred = (REPO / "docs" / "DEFERRED.md").read_text(encoding="utf-8")
        for name, reason in ALLOWED.items():
            if reason != "safety":
                continue
            with self.subTest(file=name):
                self.assertIn("# S533 keep:", (TESTS / name).read_text(encoding="utf-8"))
                self.assertTrue(name in deferred, f"{name} is not recorded in docs/DEFERRED.md")

    def test_no_dead_slice_branches(self):
        for path in test_files():
            with self.subTest(file=path.name):
                self.assertIsNone(DEAD_BRANCH.search(path.read_text(encoding="utf-8")))


if __name__ == "__main__":
    unittest.main()
