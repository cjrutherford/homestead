# Secrets Are Bound to Their Name

## Status

Accepted

Decided by the owner on 2026-12-17 (threat model G-8). Amends ADR-021
(secret key custody); key files, versioning and rekey are unchanged.

## Context

Secret rows are sealed with AES-256-GCM and no additional authenticated data,
so a ciphertext is not bound to the row it sits in. Anyone who can write the
database but not read the key can copy one row's nonce and ciphertext over
another's, for example putting a known app password in place of the
Authentik API token. Homestead then opens it without error.

## Decision

- Every secret is sealed with AAD `homestead/secret/v1/<name>`, where name is
  the row's name. Open uses the same AAD, so a moved ciphertext fails to open
  and is reported as an error.
- A new column, `aad`, records the binding per row: 0 is the old sealing with
  no AAD, 1 is bound. Rows with 0 still open with nil AAD.
- When the daemon starts, it re-seals every row with `aad = 0` under its own
  key version with the name bound, in one transaction. A failure aborts start,
  as a failed key migration does today. After this, writes only produce
  bound rows.
- Rekey (`secrets rekey`) writes bound rows.
- A restored backup with unbound rows is re-sealed on the next start.
- Nothing else that reads sealed values changes, because every reader goes
  through the store.

## Consequences

- A swapped ciphertext no longer opens as another secret.
- The one-time re-seal is ordinary migration work; there is no owner step.
- Downgrading to an older release after the re-seal makes bound rows
  unreadable. Release notes say so; going back means restoring the
  pre-upgrade backup.
