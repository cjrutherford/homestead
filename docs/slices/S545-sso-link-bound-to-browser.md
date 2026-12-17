# S545 — The owner confirms the Authentik link

Phase P1 of `docs/BACKLOG.md` (originally S286). Amends ADR-033 through ADR-065.

## Goal

The Authentik link URL was a bearer credential: whoever completed it within
its ten minutes, signed in as their own Authentik user, became the owner's
linked identity and could then sign in to the dashboard as the owner. A
browser cookie could not bind the URL, because `homesteadctl sso link` prints
it for any browser, so the owner now confirms the account by name.

## What changed

- ADR-065 (amends ADR-033): the callback stores a pending link instead of
  recording the link.
- `internal/sso`: the callback of a `link` intent writes `sso_link_pending`
  (issuer, subject, user name and email from the ID token, ten minutes, one
  per identity, replaced by a newer callback). `PendingAccountFor`,
  `ConfirmLink` (records the link as the callback did; consumes the pending
  row) and `DiscardLink`. Unlink clears any pending link. Store migration 62.
- Routes (owner only): `GET /api/v1/sso/link`, `POST /api/v1/sso/link/confirm`
  and `POST /api/v1/sso/link/discard`. Confirm and discard need the fresh
  local password like link and unlink, are refused on the public name and need
  the local password for Authentik-started sessions (step-up list).
- The callback redirects to `/sign-in?link=confirm`.
- Audit: `sso.link.pending` (ok and refused callbacks), `sso.link.confirm`,
  `sso.link.discard`, each with refusals. Details carry the subject only.
- CLI: `sso link pending`, `sso link confirm` (shows the account, asks y/N or
  `--yes`), `sso link discard`; `sso link` prints the next step.
- Dashboard: the link panel shows the pending account with Confirm and
  Discard. A link started from the setup wizard returns to the wizard
  (`/setup?link=confirm`), where the embedded panel confirms it.
- `docs/PARITY.md`, the guide, CHANGELOG, THREAT_MODEL row P1-1 (closed),
  BACKLOG P1 (None open) and DEFERRED updated.

## Not done

- Refreshing the Sign-in page's status panel after Confirm
  (`docs/DEFERRED.md`).
- A cookie-bound intent: it cannot cover `sso link`, whose URL is opened in
  any browser.

## Verification

- Go tests: the callback does not link; confirm links; another Authentik user
  only creates a pending link the owner sees by name and discards; expiry,
  single use, replacement; person sessions refused; audit entries; CLI
  pending/confirm/discard; contract test against PARITY.
- `make dashboard-test`, `gofmt`, `go vet`, `go test ./...`,
  `make coverage-floor`, `make test-py`, gosec on the changed packages.
- Live check: link from the dashboard as the owner; open the same URL with a
  second Authentik user; see that user named as pending, discard it, confirm
  nothing is linked; link again as the owner and confirm.
