# S560: published Everything apps sign in on their public origin

## Goal
Sudoku (and every Everything app) published by path on the public dashboard name sent people to Authentik from the public name, and Authentik returned them to `https://homestead.lan/apps/sudoku/_homestead/callback`: a name the owner's LAN does not resolve and not the origin the browser was on, so the app "did not respond". The bridge's origin and OIDC return address now follow the address its browser is on: the public name once the app is published (the local names redirect there), else the `.local` name (ADR-039, S524).

## Changes
- `catalog/*.yaml` (the 14 Everything apps): `HOMESTEAD_EVERYTHING_ORIGIN` and `HOMESTEAD_EVERYTHING_OIDC_REDIRECT_URL` leave the install-time compose environment (where `{{route_host}}` always rendered the first appliance name, `.lan`) and become env-oidc `set` entries with the new `{{app_origin}}` and `{{app_url}}` placeholders. Until sign-in is applied the bridge waits (`AWAIT_SIGNIN`) with its placeholder origin, as before.
- `internal/appsso`: `Plan.AppURL` (new, in the plan digest) and `PrimaryOrigin`: a public name if the app has one, else a `.local` origin, else the first origin. `Settings.AppURL` carries it into the env-oidc adapter, which renders `{{app_url}}` (origin plus app path) and `{{app_origin}}` (scheme and host).
- `internal/catalog/schema.go`: `app_url` and `app_origin` are allowed env-oidc placeholders (not secretfile ones).
- `{{route_url}}`, `{{route_host}}` and `{{app_url}}` in the compose renderer keep their meaning; no other manifest changed.
- Authentik provider: its redirect URIs already listed every origin the app answers on, local and public (`Origins`), so the URI the app now uses is always registered; a test pins this.
- Publish and unpublish of a path app already re-plan sign-in in the same change (`planSignIn`), which rewrites the override file, so the app picks up the new origin when sign-in is applied as part of the publish. The bridge accepts exactly one origin in production (`identity_prod.go`), so only the primary origin is passed; the other names redirect to it or fail the origin check.
- No API, CLI or dashboard route changes; PARITY.md is unchanged.

## Tests
- `internal/appsso/everything_test.go`: unpublished Sudoku gets `https://homestead.local/apps/sudoku`, published gets the public host, origin and redirect env match and the redirect URI is among the provider's URIs; `PrimaryOrigin` order.
- `internal/catalog/everything_test.go`: the compose environment no longer fixes origin or redirect; the sign-in `set` uses the new placeholders.
- `internal/catalog/appurl_test.go`: route tokens render unchanged for other manifests.

## Live checklist
- On shangrila, re-apply Sudoku's sign-in so the override file gets the new values: `homesteadctl apps sign-in plan sudoku`, then `homesteadctl apps sign-in apply sudoku --digest <digest>` (or Sign-in on the app's admin page). The plan says "Nothing changes" when names are unchanged; applying still rewires the app and restarts it. Other Everything apps need the same once.
- Check `docker inspect` of Sudoku: `HOMESTEAD_EVERYTHING_ORIGIN=https://<public host>` and the callback on `/apps/sudoku/_homestead/callback` while published.
- Open `https://homestead.local/apps/sudoku/` (redirects to the public name) and the public name directly: sign in works from both.
- Unpublish Sudoku, apply the sign-in re-plan: origin becomes `https://homestead.local`, sign-in works on `.local`.
