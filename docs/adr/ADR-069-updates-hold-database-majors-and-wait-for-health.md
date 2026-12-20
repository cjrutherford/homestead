# Updates Hold Database Majors and Wait for Health

## Status

Accepted

Decided by the owner on 2026-12-20, after the Shangri-La Authentik outage.
Amends ADR-068 (update planning) and the update apply flow. The refusal of a
database major change is amended by ADR-070, which upgrades supported
databases by dump and restore.

## Context

An Authentik update plan moved the `postgresql` sidecar from
`postgres:16-alpine` to `postgres:19.0-alpine`. The planner took the newest
registry tag across any major version and only added a warning. Postgres
refuses a data directory written by another major version without
`pg_upgrade`, so the database crash-looped and Authentik went down. The
apply step then checked `compose ps` once, right after `up -d`, saw the
container `running` before it exited, and never rolled back. It also only
checked the services that had moved, not their dependents.

## Decision

- A database service never crosses a major version in an update. A service
  is a database service when it is the manifest's server database backup
  target, mounts a data path marked `database: true`, or runs an image
  whose repository is postgres, mariadb, mysql or mongo, or contains
  "postgres" (pgvecto-rs and similar).
- For a database service the planner only offers registry tags in the same
  major as the running tag. If the running tag has no parseable major, no
  registry tag is offered and the service holds at its manifest target.
- If the target (registry or manifest) is a different major than the
  running tag, the plan is refused with the service, both tags, and the
  statement that a major upgrade needs a dump/restore or pg_upgrade path
  Homestead does not do yet.
- Other services keep today's behaviour: a major jump is allowed with a
  warning.
- After `up -d`, apply waits (5 minutes by default) until every service in
  the compose project is running and, where it has a health check, healthy.
  It then requires a 30 second window in which every poll (2 seconds) shows
  every service still running and healthy. Any failure rolls back, using
  the same verifier on the rolled-back stack, and the error lists the
  observed states.
- Compose hides stopped containers from `ps`, which also keeps one-shot
  services that exited cleanly out of the check; a moved service that is
  missing from `ps` fails.

## Consequences

- An update can no longer silently destroy a database's availability by
  jumping majors; the owner sees a refusal and the reason.
- Database major upgrades are not possible through Homestead until a real
  upgrade path exists (deferred).
- Updates take at least 30 seconds longer, and longer for slow health
  checks.
- A service that only misbehaves after the stability window is not caught.
