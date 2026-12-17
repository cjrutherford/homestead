# S544 — Disabling a person ends their Authentik sessions and tokens

Phase P1 of `docs/BACKLOG.md` (originally S317).

## Goal

Disabling a person set them inactive in Authentik, but the Authentik sessions
and OAuth2 tokens they already held kept working until they expired. Already
covered before this slice: Homestead's own person (dashboard) sessions, ended
through `EndSessions`. The real gap was Authentik's sessions and the
access/refresh tokens apps hold.

## What changed

- `internal/sso/people.go`: `API.EndAccess(username, pk)` lists (all pages)
  and deletes the user's authenticated sessions
  (`GET /api/v3/core/authenticated_sessions/?user__username=`, `DELETE
  .../{uuid}/`) and OAuth2 access and refresh tokens
  (`GET /api/v3/oauth2/{access,refresh}_tokens/?user=<pk>`, `DELETE .../{id}/`).
  A row naming another user is never deleted. Every kind is tried even if one
  fails; a 404 on delete counts as already gone.
- `internal/people`: Disable (`SetActive(false)`), a drift "put back" that
  leaves a person disabled, and Remove of an adopted (released) person call
  it after the account is set inactive (or released), so nothing new is minted
  in between. Deleting a created user needs no call: Authentik removes its
  sessions and tokens with the user.
- Failure: the disable still stands. The `people.disable` audit record says
  how many sessions and tokens were ended and, on failure, that it failed; a
  separate `people.authentik-revoke` error event is written; the API/CLI
  response carries a warning saying some could not be ended.
- Dashboard disable confirmation text updated.
- Tests: `internal/people/s544_test.go` with the fake Authentik extended with
  sessions, tokens, two-per-page pagination and a delete failure.
- Removed P1 item 2 from `docs/BACKLOG.md`, updated the S317 entry in
  `docs/DEFERRED.md`.

## Not done

App-local sessions (an app's own cookie after OIDC sign-in) cannot be ended
by Authentik and last until the app expires them (`docs/DEFERRED.md`). No new
routes or commands. Not checked against a live Authentik 2026.8 yet.

## Verification

`gofmt -l`, `go vet ./...`, `go test ./...`, `make coverage-floor`,
`make test-py`, `make dashboard-test`, gosec on `internal/sso` and
`internal/people`.
