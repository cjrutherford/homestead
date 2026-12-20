# Database Major Upgrades by Dump and Restore

## Status

Accepted

Decided by the owner on 2026-12-20. Amends ADR-069 (updates hold database
majors).

## Context

ADR-069 stopped updates from moving a database across a major version, because
a new major cannot read the old data directory, and refused such plans. That
leaves no way to ever move Authentik, Paperless or BookStack to a newer
Postgres or MariaDB. The owner wants the upgrade to work, safely and
reversibly.

## Decision

- A database major change in a plan is no longer refused when the engine
  supports the service. The plan carries a `DatabaseUpgrade` entry (service,
  engine, from and to major, data directory, estimated space) and a warning
  listing the steps. It forces a backup.
- Where the new major comes from. The catalog manifest may move a database to
  another major (this slice). Registry discovery stays inside the running major
  until the owner opts in explicitly (S562). Retention expiry of the old data is
  S563.
- Supported: the service named by the manifest's `database:` block, for kinds
  postgres, mariadb and mysql, with a persistent data mount marked
  `database: true`, whose tags have a parseable major. The block's
  `majorupgrade:` field is `dumprestore` (the default) or `refuse`. Immich
  sets `refuse`: its database image carries vector extensions (VectorChord,
  pgvecto.rs) whose data a plain dump does not move between majors, and Immich
  publishes its own upgrade steps.
- Unsupported, and still refused with ADR-069's message: database services
  without such a block, MongoDB, SQLite (an embedded file the app migrates
  itself), unparseable tags, and any manifest that opts out. MariaDB and MySQL
  point releases inside one leading number (10.6 to 10.11) are not majors here;
  the engine upgrades those in place.
- The upgrade, as visible operation steps:
  1. preflight: the data directory exists and its filesystem has at least twice
     its size plus 64 MiB free (a restored copy plus the dump); otherwise refuse
     with the numbers, before anything is touched;
  2. backup (the existing step) and image pull;
  3. dump: stop the other services so nothing writes after the dump, then
     export the database with the backup exporter (the container's own
     pg_dump, mariadb-dump or mysqldump, password on stdin) into a 0600 file in
     `<data parent>/.homestead-upgrade/`, on the data directory's filesystem;
     it must be non-empty;
  4. stop the stack;
  5. move the data directory aside to `<dir>.<engine><oldmajor>-<YYYYMMDDHHMM>`
     and recreate it empty with the manifest's mode, uid and gid;
  6. rewrite the image pins (and the PGDATA environment, below), start only the
     database service, and wait, bounded, until it accepts connections over TCP
     (the official images only listen after first-start initialisation);
  7. restore the dump through the container's own client (psql with
     `ON_ERROR_STOP=1`, mariadb, mysql) with the password on the first stdin
     line, never argv or the host environment;
  8. start the whole stack and run ADR-069's health verification;
  9. remove the dump, record the audit entry `update.database.upgrade`, and name
     the retained old directory in the final step's name and the audit entry.
- Rollback. Any failure after the dependents are stopped stops the stack,
  removes the new data directory, renames the old one back, restores
  `compose.yaml` byte for byte, starts the old stack and verifies it. The error
  names the original failure, the rollback outcome (or what could not be
  undone and where the old data is), and the dump file, which is kept on
  failure.
- Retention. The old data directory is kept 14 days and removed automatically;
  S563 records each retained directory in SQLite (`retained_database_data`)
  and a daily daemon job (`retained-data:expire`) removes it once expired,
  only when the path is recorded, a real directory (never a symlink), named
  like a retained directory of its own data directory and a sibling of it;
  each removal or refusal is audited (`update.database.retained.removed` /
  `.refused`). Doctor lists the kept directories and their removal dates.
- Postgres 18 and newer. The official images default PGDATA to
  `/var/lib/postgresql/<major>/docker` and refuse to start, even on an empty
  directory, when `/var/lib/postgresql/data` is a mount. Verified with
  `postgres:18-alpine`: no PGDATA exits 1 with that message; setting
  `PGDATA=/var/lib/postgresql/data` explicitly on the existing mount starts
  and serves. So for a postgres database service whose image major is 18 or
  newer and whose data mount is `/var/lib/postgresql/data`, Homestead sets
  `PGDATA` to that path, both when it renders a stack and when the upgrade
  rewrites an existing one. Services that mount `/var/lib/postgresql`
  (Paperless) already match the 18 layout and need nothing.

## Consequences

- Database majors can move through Homestead, by the owner's catalog bump now
  and by registry opt-in later.
- An upgrade is downtime: the whole stack is stopped for the dump-to-restore
  window, which grows with database size. The plan shows this before approval.
- Disk: the old data stays beside the new for 14 days, so the filesystem holds
  both; the preflight checks only the room to build the new copy and the dump.
- The dump covers the one database named in the block, not the whole cluster
  (other roles or databases are not carried); a fresh cluster is created from
  the manifest's own variables.
- Rollback restarts the old images from the pins in the previous
  `compose.yaml`, so it needs the old images still present locally (pulls
  never delete them).

## Amendment: registry majors are an opt-in (S562)

- The default plan stays in-major. It lists `DatabaseMajorsAvailable`
  (service, running tag, offered tag) for supported services when the
  registry has a newer major, so the owner can see the option.
- The opt-in is `database_major` on the plan request (`GET
  /api/v1/updates?database_major=<package>`, one package) and on the apply
  body. With it, a supported service's registry-newer tags across majors are
  allowed and the move becomes a `DatabaseUpgrade` like a manifest-driven
  one. Unsupported services stay in-major and the plan carries a warning.
- Tag choice: the offered tag keeps the running tag's exact variant suffix
  (`16-alpine` offers only `-alpine` tags) and skips prerelease tags (rc, beta,
  alpha, devel, dev, pre, preview, nightly, snapshot); it is the newest such
  tag of the newest major.
- Binding: no separate digest exists for updates. The owner reviews the
  digest-pinned targets and apply re-plans with the same opt-in and refuses
  (409) when the targets differ, so a default review cannot apply an opted-in
  plan or the reverse.
