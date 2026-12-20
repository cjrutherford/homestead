# S562: registry database majors are an explicit owner opt-in

## Goal
Let the owner choose a database major found in the registry (ADR-070 amendment). The default plan stays in-major and only shows the offer; the opt-in turns the move into a `DatabaseUpgrade` with the S561 engine.

## Changes
- `internal/update/plan.go`: `PlanOptions{DatabaseMajor}`, `PlanUpdateWith`, `UpdatePlan.DatabaseMajor` and `DatabaseMajorsAvailable`; unsupported services stay in-major with a warning under the opt-in.
- `internal/update/database.go`: `stableSameVariant` (exact suffix, no prerelease) and `newestOtherMajor`.
- `internal/server/updates.go`: `GET /api/v1/updates?database_major=<package>`; the apply body's `database_major` plans with the same choice, so reviewed targets bind it (409 on mismatch).
- `internal/apiclient/updates.go`: `UpdatesListMajor`, `ApplyUpdateMajor`, plan fields.
- `cmd/homesteadctl/updates.go`: `updates list --database-major PACKAGE`, `updates apply --database-major`; the list prints each offer.
- Dashboard: `ApiService.updates(databaseMajorFor?)`, Updates page offer with Include database upgrade (re-plans that row), apply sends `database_major`.
- Docs: ADR-070 amendment, PARITY, CHANGELOG, DEFERRED.

## Tests
- `internal/update/dbmajor_test.go`: default offer, opt-in upgrade, unsupported held with warning, variant kept, prereleases skipped, targets differ.
- `internal/server/updates_test.go`: reviewed targets bind the opt-in both ways.
- `cmd/homesteadctl/updates_test.go`: flag parsing, query and body.
- `internal/apiclient/contract_test.go`; dashboard `updates.spec.ts`.

## Live checklist
- On a disposable app with a supported database: `updates list` shows `database major available`; applying without the flag stays in-major.
- `updates list --database-major <app>` shows the DatabaseUpgrade, warning and backup; `apply --database-major --backup` runs the S561 steps.
- Applying with the flag after a default review (or the reverse) answers 409.
- The Updates page offer re-plans only that app; Leave the database on its running major returns to the default plan.
