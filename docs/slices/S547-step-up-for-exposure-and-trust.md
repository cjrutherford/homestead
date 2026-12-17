# S547 — Step-up for exposure and trust routes

Closes threat-model gap G-4. Applies ADR-033 and ADR-049 §1.

## Goal

A session that came through Authentik could add a backup recipient, change
the firewall or tunnel, apply a platform update or change a trust key with no
second check. These routes now need the local password again, like the other
step-up routes.

## Changes

- `internal/server/boundary.go`: 13 routes join `stepUpRoutes` as
  `stepUpBoundary`: `POST /api/v1/backups/recipients`,
  `DELETE /api/v1/backups/recipients/{fingerprint}`,
  `POST /api/v1/firewall/apply`, `POST /api/v1/tunnel/setup`,
  `DELETE /api/v1/tunnel/tunnels/{id}`, `POST /api/v1/platform/updates/apply`,
  `POST /api/v1/platform/updates/rollback`, and `POST`, `PUT` and `DELETE` on
  the craft and platform trust-key routes.
- The same 13 join `publicStepUpRoutes`: none of them is refused on the public
  name, so there a fresh Authentik step-up replaces the password (ADR-049 §1).
- Dashboard and CLI: no change. The reauth interceptor already prompts on
  `reauth-required` and `stepup-required` for any route; the CLI signs in
  with a local password session, which passes the boundary.
- Docs: THREAT_MODEL (G-4 closed), DASHBOARD_SSO step-up table, CHANGELOG.

## Tests

- `TestExposureAndTrustRoutesStepUp`: an oidc session without the header gets
  403 `reauth-required`, with the password it passes, a local password session
  passes.
- `TestPublicNameStepUpMatrix` now covers all 20 public step-up routes
  (not stepped up gets `stepup-required`, stepped up passes with an audit
  entry, local names ask for the password).
- `TestSSOStepUpListIsExactAndClassified` lists the new routes.
