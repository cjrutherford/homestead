# The Owner Confirms the Authentik Link

## Status

Accepted

Decided by the owner on 2026-12-17. Amends ADR-033 (dashboard sign-in via
Authentik): it changes only the last step of the link ceremony. Related:
ADR-046 and ADR-049 (unchanged).

## Decision

The link URL is a bearer credential: whoever completes it within its ten
minutes would otherwise become the owner's linked account. So the link
callback no longer records the link. It stores a pending link: the Authentik
issuer and subject, plus the user name and email Authentik reports (for
display only, never for matching). The pending link is bound to the identity
that started the intent, is single use, expires after ten minutes, and a
newer callback for the same identity replaces it.

The owner then confirms it from the dashboard or `homesteadctl sso link
confirm`, which shows the account by name, or discards it (`sso link
discard`; `sso link pending` shows it). Confirm and discard need the owner
session and the fresh local password, as link and unlink do, and both consume
the pending link. Confirm records the link exactly as the callback did before.
An expired or consumed pending link is refused. Every step is audited
(`sso.link.pending`, `sso.link.confirm`, `sso.link.discard`, and refusals),
with no secrets.

## Consequences

- The callback never writes `sso_link`; only confirm does.
- Someone who completes a leaked URL creates a pending link the owner can see
  by name and discard; nothing is linked until the owner confirms.
- New routes `GET /api/v1/sso/link`, `POST /api/v1/sso/link/confirm` and
  `POST /api/v1/sso/link/discard`, with CLI and dashboard parity.
- Login, step-up and the rest of ADR-033 are unchanged.
