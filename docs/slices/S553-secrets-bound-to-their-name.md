# S553: secrets are bound to their name

## Goal
Close threat-model gap G-8 (ADR-066, amends ADR-021). Secret rows were sealed with AES-GCM and no additional authenticated data, so one row's nonce and ciphertext could be copied onto another and still open.

## Changes
- Migration 63 adds `secrets.aad INTEGER NOT NULL DEFAULT 0` (0 = sealed with no AAD, 1 = name bound).
- `seal` takes the name and uses AAD `homestead/secret/v1/<name>`; `open` uses it when the row has `aad = 1` and nil otherwise. Every write (`Set`, `SetSystem`, `SetApp`, rekey) sets `aad = 1`.
- `New` re-seals every `aad = 0` row under its own key version with the name bound, in one transaction, after key load and the existing migrations. A failure returns an error, so the daemon does not start. Idempotent.
- Rekey also rewrites rows on the target version that are still unbound.
- Verify-on-start and the S258 legacy backup-identity migration open rows with their recorded `aad`.

## Other users of `secrets`
No code outside `internal/secret` reads or writes the table with SQL. Backup and restore copy the database as a whole, so restored rows keep their `aad` and are re-sealed on the next start. Config export and import, recovery and the CLI go through the `secret.Store`.

## Tests
`internal/secret/aad_test.go`: new rows bound; old rows re-sealed with the same value; swapped ciphertext fails; rekey keeps rows bound; a second `New` changes nothing. The pre-S258 fixture test now expects re-sealed rows.

## Release note
Downgrading after the first start of this release needs the pre-upgrade backup.
