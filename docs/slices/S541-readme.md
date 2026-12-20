# S541 — README rewrite

Phase D of the 2026-12 scorecard plan.

## Goal

The README was a 10-line link list. Make it the front page: what Homestead
is, its principles, what an owner gets, how the parts fit, how to install
and develop, and where security and open work are documented.

## What changed

- `README.md` rewritten. It keeps the `docs/INSTALL.md` link that
  `tests/test_s307_install_guide.py` requires, and points to the new
  `docs/THREAT_MODEL.md` (S539) and `docs/BACKLOG.md` (S538).

## Verification

Every claim was checked against the code or docs: the catalog count (46
`catalog/*.yaml`), the make targets, the install commands in INSTALL Part B,
`filippo.io/age` for backups, and ADR-025 rollback protection. `make test-py`
passes.
