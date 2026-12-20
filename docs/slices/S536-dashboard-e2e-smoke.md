# S536 — Dashboard browser smoke test

Phase B of the 2026-12 scorecard plan (safety net).

## Goal

The embedded dashboard is exercised in a real browser against a real daemon,
so a build that compiles and passes unit tests but renders nothing, fails to
sign in or logs console errors is caught.

## Covered (`dashboard/e2e/smoke.spec.ts`, Playwright, chromium)

| Spec | Asserts |
|---|---|
| owner sign-in | `/login` with the owner's username and password lands on the apps page at `/` with Sign out and the owner-only Administration link |
| apps page | `/` shows the "Your apps" or "Hello" heading for the owner |
| catalog | `/admin/catalog` lists apps; opening one lands on `/admin/catalog/<name>` with a heading |
| people | `/admin/people` renders and states that Authentik sign-in is not set up |

Every spec also fails on an uncaught page error or a console error. The one
tolerated response is the 404 from `/api/v1/sso/options`, which a fresh
appliance without SSO returns by design.

## How the isolated server starts

`e2e/global-setup.ts` runs the prebuilt binary (`HOMESTEAD_E2E_SERVER`, built by
`make dashboard-e2e`) with `--listen 127.0.0.1:18480 --data-dir <tmp>
--config <tmp>/desired.yaml --socket <tmp>/recovery.sock --catalog-dir
../catalog --claim-token-file <tmp>/claim-token`, `HOME=<tmp>` and
`DOCKER_HOST` pointing at a missing socket. It waits for `/healthz`, reads the
claim token, calls `/api/v1/claim` and `/api/v1/admins/setup`, then skips every
walkthrough step (the apps page gates on setup) through `PUT /api/v1/setup/steps/{name}`
with the session and CSRF token. Teardown stops the daemon and deletes the dir.

Sign-in waits for the URL `/` before checking the page; checking only for a
sign-out button raced the admin shell, which shows Log out as soon as the
session starts and before navigation.

## Product change

One line in `cmd/homestead-server/main.go`: the secret key path is now
`<data-dir>/secret.key` instead of the fixed `/var/lib/homestead` path. With the
default `--data-dir` it is the same path, so installed appliances are unchanged;
it lets a non-root throwaway instance run.

## Out of scope

Install flows (need Docker), public/tunnel and Authentik sign-in, non-owner
people, ESLint. See `docs/DEFERRED.md`.
