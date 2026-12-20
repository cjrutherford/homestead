# S559: updates hold database majors and wait for health

## Goal
Prevent a repeat of the Shangri-La Authentik outage (ADR-069): an update moved Postgres 16 to 19, the data directory was unreadable, and the apply step's single `compose ps` snapshot saw the container running before it crashed, so no rollback happened.

## Changes
- `internal/update/database.go`: `IsDatabaseService` classifier (server database backup target, `database: true` data path, or postgres, mariadb, mysql, mongo or `*postgres*` image repository; SQLite apps do not count), plus same-major tag filtering and major-change detection.
- `internal/update/plan.go`: for database services registry tags are limited to the running tag's major (none when it cannot be parsed); a target in a different major, including a manifest-driven one, refuses the plan with `*RefusedError` naming the service and both tags and saying a dump/restore or pg_upgrade path is not done yet. Other services keep the major-jump warning.
- `internal/update/verify.go`: `verifyHealthy` replaces `verifyRunning`. It polls `compose ps` until every service in the project is running and healthy (`healthTimeout` 5 min), then requires a stability window (`stabilityWindow` 30 s, `pollInterval` 2 s) in which every observation stays ready. Exited or dead services fail at once; moved services missing from `ps` fail. The rollback path uses the same verifier.
- `docs/adr/ADR-069-...md`, README index, `docs/DEFERRED.md`, `CHANGELOG.md`.
- No API, CLI or dashboard route changes; PARITY.md is unchanged.

## Tests
- `internal/update/verify_test.go`: verifier table (steady, `health: starting` then healthy, restarting in the window, unmoved dependent unhealthy, moved service missing, exited), Postgres 19 held to 16.x, manifest major change refused, unparseable tag holds, database mount classification, non-database major jump still warns. Existing rollback tests in `apply_test.go` cover the rollback trigger.
- Timing vars are shortened to milliseconds in the test package.

## Live checklist
- On an appliance with Authentik, plan an update: the `postgresql` service must not move to another major; with only a newer major offered it shows no move.
- Force a manifest major change on a test stack: the plan is refused with the reason.
- Apply an update and watch the operation: it stays in verify for at least the stability window, and a stack with a broken dependent rolls back.
