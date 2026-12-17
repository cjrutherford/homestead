# Tamper-Evident Audit Log With a Backup Copy

## Status

Accepted

Decided by the owner on 2026-12-17 (threat model G-10).

## Context

The audit log is a plain SQLite table. Root, or anyone who can write the
database, can edit or delete entries without a trace, and the only copy lives
on the appliance.

## Decision

- **Chain.** Every audit entry stores `hash = SHA-256(prev_hash || canonical
  entry)`. The canonical entry is a length-prefixed encoding of id, time
  (RFC 3339, UTC, nanoseconds), actor, action, outcome and detail. The first
  entry chains from 32 zero bytes. Entries are written inside a transaction
  that reads the previous hash, so concurrent writes stay in order.
- **Existing entries.** The migration chains existing entries in id order.
  The chain proves nothing about edits made before the migration.
- **Verify.** `GET /api/v1/audit/verify`, `homesteadctl audit verify` and the
  Audit page recompute the chain. They report the first broken id, or "intact"
  with the entry count and head hash. Doctor runs the same check as a warning.
  Verifying is read-only.
- **Backup copy.** Each scheduled backup night also writes the audit entries
  added since the last copy, with their hashes, as JSON Lines to the backup
  storage the nightly app backups use. The file is encrypted to the backup
  recipients when backup encryption is on. The last copied id and hash are
  recorded, and the next copy must continue from them. When the appliance
  chain no longer contains the recorded head, verify and Doctor say the log
  was rewritten since the last copy. A failed copy is a warning on that
  night's run and is retried the next night.
- **Pruning.** If audit pruning is ever added, it keeps the head hash of the
  pruned range so the chain stays verifiable.

## Consequences

- Editing or deleting an entry shows up as a broken chain. A whole-table
  rewrite by root shows up against the last backup copy.
- Root can still rewrite the table and the chain together between copies;
  the backup copy limits that window to one night.
- The backup storage gains one small file per night.
