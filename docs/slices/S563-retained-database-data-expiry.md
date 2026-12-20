# S563: retained old database data is removed after 14 days

## Goal
Remove the old data directory a database major upgrade keeps (ADR-070, S561) 14 days after the upgrade, automatically, and show what is kept in Doctor.

## Changes
- `internal/store/store.go`: migration 65 `retained_database_data` (package, service, engine, old and new major, data_dir, path, size_bytes, created_at, expires_at, removed_at); schema version 65.
- `internal/update/retained.go`: `RecordRetained`, `ListRetained`, `ExpireRetained`. Removal needs a recorded path that is a real directory (Lstat, never a symlink), named `<datadir>.<engine><major>-<YYYYMMDDHHMM>`, a sibling of the recorded data directory and not that directory. A missing path marks the row gone. Removals audit `update.database.retained.removed`, refusals `update.database.retained.refused` with the reason.
- `internal/update/dbupgrade.go`: a successful upgrade records the directory (expiry 14 days, size from the plan). A recording failure is logged and audited as `update.database.retained.record` (failed) and never fails the upgrade.
- `internal/server/retainedexpiry.go`: scheduler job `retained-data:expire`, daily, due at the first tick after start; runs as an operation `update.retained-expire`.
- `internal/server/retaineddoctor.go`, `internal/doctor/meta.go`: Doctor check `retained-database-data` (Storage, status ok, guidance only) listing package/service, size, path and removal date; absent when nothing is kept. Dashboard and CLI Doctor share the framework.
- No new routes, commands or pages, so PARITY is unchanged.

## Tests
- `internal/update/retained_test.go`: engine success records a row; recording failure keeps the upgrade succeeded and audits it; expiry of expired, not-yet-expired, missing, symlink, bad name, current data dir and non-sibling paths.
- `internal/server/retaineddoctor_test.go`: Doctor output and annotation; `scheduler_test.go` counts the new job.
- `internal/store/auditchain_test.go` follows the version bump.

## Live checklist
- After a database major upgrade, `homesteadctl doctor` and the Doctor page list the kept folder with a removal date 14 days out.
- Set `expires_at` in the past for a retained row on a test appliance; within a day (or after restart) the folder is gone and the audit shows `update.database.retained.removed`.
- A recorded path swapped for a symlink is refused and audited, and its target is untouched.
