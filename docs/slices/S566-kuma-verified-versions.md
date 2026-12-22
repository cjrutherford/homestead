# S566 — Uptime Kuma 2.5.13 and repeatable sign-in

## Goal
Applying Uptime Kuma's sign-in again works after an update. On 2026-12-22 it
moved the gate and then failed at `login-off`, because the script accepted
only 2.5.7 while 2.5.13 was running.

## Changes
- The catalog moves to 2.5.13. The script accepts 2.5.7 and 2.5.13.
- The version is checked right before a write. When nothing would change, any
  version passes; an unverified version is still never written to. Turning
  the login back on works on every version, as before.

## Review of 2.5.13 against the S422 checklist
Compared with the 2.5.7 image's source:
- `server/auth.js`, `server/settings.js` and everything under `db/` are
  identical. `server/database.js` only adds stopping the embedded MariaDB,
  which Homestead refuses to use.
- The API and status page routers differ only in the cache module's name, so
  the open paths expose nothing new.
- `server/server.js` differs in that name and two monitor fields.
- The shipped script ran against a real 2.5.13 container: SQLite chosen,
  account made, login off, healthy after the restart.

## Tests
`TestKumaScriptAgainstARealDatabase` covers an unverified version: the no-op
passes, a write is refused and the database stays as it was.

## Out of scope
The other apps' pinned scripts (`docs/DEFERRED.md`).
