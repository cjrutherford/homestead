# S542 — A failed app move restarts the app

Phase P1 of `docs/BACKLOG.md` (originally S401, S400 review).

## Goal

An app move that fails after its stop step and before the stack is up again
left the app stopped, and the error did not say so. A failed craft files
link step also did not say sign-in had been skipped.

## What changed

- `internal/server/appmove_restart.go`: `stoppedMove` tracks the window from
  the seed step (which stops the stack) to the step that starts it. A failure
  in it restores each first-start file from a copy taken after the stop, then
  starts the stack on its old settings.
- Restart safety: the stack is started only if the move had not begun
  rewriting its configuration (`write-config` not reached) and every
  first-start file was put back. Otherwise it stays stopped and the error
  says so.
- Errors: `the move failed at <step>: <err>; <app> was started again on its
  old settings`, `...; <app> is stopped and could not be started: <err>`,
  `...; <app> is stopped: its old files could not be put back (...), so it
  was not started`, and `...; the app's settings were already changed, so
  <app> was not started again and is stopped; ...`.
- Failures outside the window (before the stop is recorded, after the stack
  is up) are returned unchanged.
- The craft files link error adds "Sign-in was not updated either and still
  uses the old address." when the move includes a sign-in change.
- Removed the two S401 entries from `docs/DEFERRED.md` and P1 item 3 from
  `docs/BACKLOG.md`.

## Not done

Restoring the old configuration after `write-config` succeeded; see
`docs/DEFERRED.md`.

## Verification

New tests in `internal/server/appmove_test.go` and
`appmove_signin_test.go` cover restart and message, restart failure, no
restart outside the window, and the sign-in note. `gofmt`, `go vet`,
`go test ./...`, `make coverage-floor` and `make test-py`.
