# S554: tamper-evident audit log with a backup copy

## Goal
Close threat-model gap G-10 (ADR-067). The audit log was a plain SQLite table: root could edit or delete entries without a trace, and the only copy lived on the appliance.

## Changes
- Migration 64 adds `audit_entries.prev_hash` and `hash`, and the `audit_copy_state` table (last copied id and hash, time, last error). The migration's `after` hook chains existing rows in id order, in the same transaction (`internal/store/auditchain.go`).
- `store.AuditEntryHash` is the canonical encoding: SHA-256 of the previous hash (32 zero bytes first) then id (8 bytes big endian) and the created_at text exactly as stored (RFC 3339, UTC, nanoseconds), actor, action, outcome and detail, each length-prefixed (8 bytes big endian).
- `Record` now opens a transaction, `RecordTx` uses the caller's; both insert the row, read the previous hash and write the entry's hash before commit. The store has one connection, so concurrent records stay in order.
- `audit.Service.Verify` recomputes the chain (first broken id and reason, entry count, head hex) and checks the recorded copy head is still in the chain with the same hash; if not, "the log was rewritten since the last backup copy". Read-only.
- `GET /api/v1/audit/verify` (session class), `homesteadctl audit verify` (exit 1 when not intact), the Audit page's Check integrity, and the Doctor check `audit-chain` (warning on a broken chain, a rewrite, or a failed copy).
- Backup copy: scheduler job `backup-audit:copy`, added with the nightly policy 15 minutes after the app backups. `backup.CopyAudit` writes entries since the last copy to `<backup root>/audit/audit-<first>-<last>.jsonl` (`.jsonl.age` when recipients exist; the nightly job always has them), through a temp file and rename, then records the head. Nothing new writes nothing. The app backups use one destination root (the backup class), so there is one root to write.
- A failed copy does not fail any app backup (they are separate jobs): the job records an audit entry `backup.audit.copy` with outcome error and the reason, stores it in `audit_copy_state.last_error`, and Doctor warns. The next night copies the same entries again.

## Tests
`internal/audit` (chain, edited detail, deleted middle row, unhashed row, parallel records, RecordTx, rewrite against a copy), `internal/store` (migration chains existing rows), `internal/backup/auditcopy_test.go` (written, head recorded, second night only new entries, age encryption, failure keeps head), `internal/server` (route, Doctor, failed copy is a warning, policy jobs), CLI, apiclient contract, dashboard spec.

## Not done
No audit restore (DEFERRED). Pruning is not built; if added it must keep the pruned range's head hash.
