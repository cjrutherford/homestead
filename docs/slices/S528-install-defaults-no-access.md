# S528: installing an app gives everyone No access by default

Owner decision 2026-11-29: install defaults every managed person to No access; the owner (the claimer) always has full access.

## Scope
- Install step: each active managed person is pre-set to No access; Install is no longer blocked by unchosen roles; helper copy is one line. The selects stay so the owner can grant access at install.
- The request carries an explicit `none` for every person not changed, so the API and its validation of supplied roles are unchanged. The CLI already takes an explicit choices file; no CLI change.
- The owner is not in the managed-person list (full access is fixed).
- ADR-043 amended (dated).
- DEFERRED: side-sheet items removed (owner: no side sheet).

## Results
Dashboard tests and build pass; screenshots taken with a mock API.
