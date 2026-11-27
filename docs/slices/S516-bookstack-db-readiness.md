# S516 — BookStack waits for its database and recovers missing migrations

## Goal

BookStack must never be left with an empty database because its container
started before MariaDB did.

Seen live on 2026-11-27 (NVIDIA demo host, stack data on a USB HDD): the
LinuxServer image ran `php artisan migrate` once in its init, got
`SQLSTATE[HY000] [2002] Connection refused`, logged `[migrations] done` and
carried on. The database had no tables, and Homestead's first run failed
with "the database is not ready" while the containers stayed up and broken.

## Dependencies

S366 (BookStack), S515 (install steps).

## Scope

- Manifest: optional per-service `healthcheck` (exec-form test, interval,
  timeout, retries, startperiod) and `dependson` (services that must be
  healthy first). Both render as plain Compose `healthcheck` and
  `depends_on: condition: service_healthy`, so the stack still runs with
  `docker compose` alone. Validation: test is CMD or CMD-SHELL plus a
  command, durations like `30s`, and each `dependson` target must be
  another service of the package that declares a healthcheck.
- `catalog/bookstack.yaml`: `db` gets `healthcheck.sh --connect
  --innodb_initialized` (shipped in the official mariadb image; 10s
  interval, 30 retries, 60s start period); `bookstack` depends on it.
- First run: the in-container script now tells "database unreachable"
  (wait) from "reachable but no `migrations` table" (`unmigrated`). On
  `unmigrated` Homestead runs once
  `s6-setuidgid abc php /app/www/artisan migrate --force` in the
  container, then keeps waiting for the migrations to finish. A failed
  migrate stops with a readable error.
- First-run wait raised from 60 to 120 tries at 5s (ten minutes) for slow
  disks; progress ("BookStack is starting: ...") and error text are kept.
- Unchanged: the note that `admin@admin.com` keeps the password
  "password" until setup replaces it.

## Verification

- `go build ./...`, `go vet ./...`, `go test ./...` pass.
- Tests: compose golden for healthcheck and depends_on, manifest
  validation errors, first run migrates once when the schema is missing
  (faked exec), a failed migration is reported with the security note,
  and the wait is at least eight minutes.

## Results

Implemented as scoped. No routes, CLI or dashboard surface changed, so
`docs/PARITY.md` is untouched. Not run live; the exact artisan path
(`/app/www/artisan`) and `s6-setuidgid` follow the LinuxServer image
layout already used by this routine and need a live check on the demo host.
