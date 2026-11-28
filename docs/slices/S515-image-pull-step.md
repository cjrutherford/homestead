# S515 — Image pull as its own install step

## Goal

A registry throttle or network blip while downloading images must not
roll back a whole install, and a failed pull or up must store a short,
readable error instead of pages of progress lines.

Seen live on 2026-11-27: an Immich install failed in `up` while pulling a
~950 MB image (`error from registry: retry-after ... allowed: 44000/minute`).
The install rolled back, a second attempt worked, and the stored error was
a dump of pull progress.

## Dependencies

None beyond the existing catalog install operation.

## Scope

- New install step `pull`, between `write-stack` and `up`
  (`internal/catalog/pull.go`, `operations.go`). It runs
  `docker compose pull --quiet --policy missing --ignore-buildable` (`--policy missing` added by S521) through the injectable
  `composeRun` seam, so locally built craft images are never pulled.
- Retry with injectable delays (10s, 30s, 60s, 120s; five attempts) only
  for throttling or transient network output: `toomanyrequests`,
  `retry-after`, `429`, `TLS handshake timeout`, `i/o timeout`,
  `connection reset`, `unexpected EOF`, `502`/`503`/`504`. Other errors
  (manifest unknown, unauthorized) fail at once.
- A final pull failure names the image when identifiable, the last
  meaningful line, and a plain explanation. A failed pull rolls back like
  a failed `up`.
- `composeRun` errors (so the `up` step too) drop progress lines and keep
  only the last few meaningful ones.
- No route, CLI or dashboard change; step names come from the operation,
  so `pull` shows automatically. `docs/PARITY.md` is unchanged.

## Verification

- `go build ./...`, `go vet ./...`, `go test ./...`.
- Tests: step order, throttle-then-success, no retry on permanent error,
  give-up error is short, progress trimming, `--ignore-buildable` passed.

## Results

Done. See the S515 commit. Deferred: the update operation
(`internal/update`) already has a `pull` step but without retry or
trimming (see `docs/DEFERRED.md`).
