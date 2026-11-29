# S529: the catalog shows which apps have an update ready

Completes the app-store visual language from the owner-approved mockup.

## Design
- `GET /api/v1/updates` plans every package against registries and 502s on one failure, so the catalog must not call it. No update-check result was stored anywhere, so (option b): each successful per-package plan in that handler is recorded in a new SQLite table `update_checks` (migration 61: package, available, version, checked_at). A package that is uninstalled clears its row; a failed package keeps its previous row and does not stop earlier results being recorded.
- `GET /api/v1/catalog` adds an optional `update: {version, checked_at}` to installed apps whose last recorded check found a move. It reads SQLite only. No check, no field.
- Not in scope and not added: scheduled or background registry polling (DEFERRED).

## Surfaces
- Dashboard: "Updates · n" segment (only when n>0), "Update ready" pill on installed cards, "Update ready" fact, hero pill and notice linking to `/admin/updates` on the app page.
- CLI: `homesteadctl apps list` appends `[update ready: <version>]`.

## Results
Go, dashboard and Python tests pass; screenshots from the mock API.
