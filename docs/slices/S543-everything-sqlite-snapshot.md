# S543 — Restore puts back the consistent SQLite snapshot

Phase P1 of `docs/BACKLOG.md` (originally S368).

## Goal

Every SQLite app's backup already holds a consistent `VACUUM INTO` snapshot
(the `export:db` step) beside the file copy of its data directory. The
restore ignored the snapshot and put back only the copied live file, which
could be torn or depend on a WAL file that had not been checkpointed. This
mattered most for the Everything apps (`data/bridge.db`).

## What changed

- `internal/backup`: the run manifest records `database`
  (`entry`, `tree`, `path`) when a SQLite export belongs to one of the run's
  file trees (`DatabaseRecord`, written by `writeJobManifest`).
- `PlanRestore` no longer asks for a target for the snapshot entry of such a
  run. It plans a `PlannedSnapshot` at `<restored tree>/<database path>`
  (the tree's target, so overrides move it too), adds the note "the database
  ... is restored from its consistent snapshot" and the stop-the-app warning.
- `RestoreDefinition` adds a `restore-database:<path>` step after the tree
  steps (`restore_snapshot.go`): the snapshot (decrypted when the run is
  encrypted) is staged beside the target, checked with `integrity_check`,
  given the restored live file's mode and owner, and renamed over it after the
  `-wal`, `-shm` and `-journal` files are removed. A bad snapshot fails before
  anything is replaced. Verification skips the database and its journal files.
- Generic for every `kind: sqlite` package. Older runs without the record
  restore as before.
- Tests: `internal/backup/everything_snapshot_test.go` (WAL-mode database
  with rows only in the WAL, plain and encrypted, through the real job and
  restore definitions over a torn live copy; an older run without a snapshot).
- Removed the S368 entry from `docs/DEFERRED.md` and P1 item 3 from
  `docs/BACKLOG.md`. No manifest or image change.

## Not done

Restore still has no CLI/API surface (`docs/DEFERRED.md`).

## Verification

`gofmt -l`, `go vet ./...`, `go test ./...`, `images/everything` tests,
`make coverage-floor` and `make test-py`.
