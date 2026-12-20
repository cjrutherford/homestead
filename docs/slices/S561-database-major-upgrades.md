# S561: database major upgrades by dump and restore

## Goal
Make a database major change in an update plan work instead of refusing it (ADR-070, amends ADR-069), for manifest-driven majors: backup, dump, stop, move the old data directory aside, fresh init on the new major, restore, verify the whole stack, roll back on any failure.

## Changes
- `docs/adr/ADR-070-database-major-upgrades.md` plus README index; ADR-069 notes the amendment.
- `internal/catalog/backup.go`: `database.majorupgrade` (`dumprestore` default, `refuse`), `SupportsMajorUpgrade`; `catalog/immich.yaml` sets `refuse` (vector extensions).
- `internal/catalog/compose.go`: `PostgresDataEnv` / `PostgresNeedsPGDATA`; a postgres 18+ database service that mounts `/var/lib/postgresql/data` renders `PGDATA=/var/lib/postgresql/data` (the official 18 image refuses that mount without it).
- `internal/update/database.go`: `DatabaseUpgrade` plan entry, `planDatabaseUpgrade`, `UpdatePlan.ResolveDatabaseData` (host data dir from the stack's compose bind mount, size, space needed).
- `internal/update/plan.go`: supported major changes plan an upgrade (forces backup, warning lists the steps); unsupported ones keep S559's refusal.
- `internal/update/dbupgrade.go`: the engine (preflight, dump after stopping dependents, stop, move aside, rewrite pins and PGDATA, start database and wait, restore through the container client with the password on stdin, full `up` and `verifyHealthy`, finish with audit) and rollback (stop, drop new dir, rename old back, restore `compose.yaml` bytes, up, verify). `UpdateRequest` gains `Upgrades`, `Manifest`, `DatabasePassword`, `Audit`.
- `internal/server/updates.go`: resolves data dirs in the plan, wires the password (request override or secret store) and the audit entry `update.database.upgrade`.
- `internal/apiclient/updates.go`, `cmd/homesteadctl/updates.go`, `dashboard/src/app/core/api.service.ts`: plan JSON field `DatabaseUpgrades`; CLI prints data dir and space; the dashboard shows the warning through its generic warning list. No new routes or commands; PARITY.md unchanged.

## Tests
- `internal/update/dbupgrade_test.go`: plan entry; unsupported refused (opt-out, no block, other service, sqlite, no data mount, mongo, unparseable tag); Immich and Authentik catalog blocks; preflight space and missing directory; step order and call order of a success; dump file 0600; restore stdin carries the password line then the dump, never argv; PGDATA for 18 only; every failure point (quiesce, dump, stop, rewrite, database start, never ready, restore with password redaction, unhealthy stack, final up) rolls back with data dir restored, pins restored, dump kept and named in the error; incomplete rollback is reported.
- `internal/update/dbupgrade_docker_test.go` (`HOMESTEAD_DOCKER_TESTS=1`): real containers, real compose, real exporter, real verifier: postgres 16 to 17, 16 to 18, MariaDB 10.11 to 11.8, 500 rows survive each.

## Live checklist
Not on Authentik. Use a disposable app with a manifest-declared database (BookStack with MariaDB, or Paperless) or a test manifest copy:
- Install it, add some data, apply backup.
- Bump the database image in a catalog copy to the next major with its pinned digest; `homesteadctl updates list` shows the warning and the data dir and space line.
- Apply with backup: operation steps show database-preflight, backup, pull, database-dump, database-stop, database-move-aside, database-rewrite, database-start, database-restore, up, database-finish (old data dir named in the step).
- The app works with its data; the old directory sits beside the new one; the audit log has `update.database.upgrade`.
- Break it on purpose (stop the new image from starting) and confirm the rollback leaves the old data and pins in place and the error names the dump file.
