# S533: the Python suite is a policy suite

First slice of the 2026-12-16 scorecard Phase B (tests that check behaviour). Depends on S532.

## Problem
`make test-py` ran 1192 tests. Most of them asserted that strings exist in product source, for example `assertIn("func removeAppRoutes", read("internal/server/uninstallguard.go"))`. Many files were copied from a template and kept dead branches such as `if "S457" == "S456":`. These checks test nothing at runtime and fail on harmless refactors such as a rename or a file split. They also duplicated coverage that the Go and dashboard suites already provide as real behaviour tests.

## Fix
- Test methods whose only assertions were presence or absence of text in `internal/`, `cmd/`, `dashboard/src/` or `images/` were removed. Source assertions were dropped from mixed methods.
  - 118 files were deleted and 103 were edited.
  - The suite went from 1192 tests to 655.
- Kept: checks on docs, ADRs, PARITY and slice records; catalog, scripts, packaging, Makefile and CI checks; tests that run scripts, node or php; parity cross-checks; drift checks between copies or between Go and TypeScript; and repository-wide bans.
- Safety rule: before a removed assertion guarded a security or safety invariant, a Go or spec behaviour test for it was found. Areas checked include passwords off argv, the firewall, lockout, step-up, CSP and `__Host-` cookies, gates, secret storage permissions, audit redaction, symlink refusal and never-publish. Eight methods have no such test yet, so they stay, marked `# S533 keep`, and are listed in `docs/DEFERRED.md`.
- Two checks were restored in a stronger form:
  - `test_s233_recovery` now bans `x-homestead` Compose extensions across `internal/`, `catalog/`, `scripts/` and `images/`, not just `compose.go` (the ownership rule).
  - `test_s169_parity` `test_body_keys_match` (dashboard install keys against server-decoded keys) is back as parity drift.
- New `tests/test_s533_suite_policy.py`:
  - Only allowlisted test files may reference product source paths, each with a reason: parity, drift, build, ban or safety.
  - Safety entries must carry `# S533 keep` and appear in DEFERRED.
  - Allowlisted files must exist.
  - Template dead branches like `if "S1" == "S2"` are refused.
- `docs/DEVELOPMENT.md` states the policy.

## Not changed
No product code, API, CLI or dashboard surface; PARITY unchanged.

## Results
- `make test-py`: 655 tests OK (was 1192).
- `python3 -m compileall tests`: clean.
- Go and dashboard suites: not affected, since no product code changed.
