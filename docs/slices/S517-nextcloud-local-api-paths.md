# S517 — Published path apps keep API and sync paths local

## Goal

The craft-files link (and desktop/mobile sync, CalDAV/CardDAV on the LAN) must work whether or not Nextcloud is published.

Seen live on 2026-11-27: after Nextcloud was published through the tunnel, S498 made every local-name path of it answer 307 to `https://homestead.<domain>/apps/nextcloud/`. The link's PROPFIND on `/remote.php/dav/...` and `GET /ocs/v2.php/core/getapppassword` therefore failed with "the app-password endpoint answered 307". The public name reached through the local edge answers 404 for the app (only `/apps/auth/` is served there), so pointing the link at it is no fix.

## Dependencies

S498, ADR-044, ADR-062.

## Why S498 redirects, and what stays intact

A published path app has one canonical browser address so that cookies, the sign-in issuer and the page origin are consistent (ADR-060/062). Those reasons apply to browser pages. API and sync endpoints are not browser sessions: they authenticate per request (basic auth, app password, login-flow token) and clients cannot follow a redirect to the internet. So only machine paths stay local; every page path still redirects.

## Design

- Manifest field `local_paths` (paths under the app's path, no leading slash, optional trailing `*`), carried on `docker.Route.LocalPaths`. Validated in `Route.Validate` (charset, no leading slash, no `..`) and `Manifest.validateServe` (needs `serve: path`). The Caddy renderer knows nothing about Nextcloud.
- `renderPathHandles`: in the published (S498) local-name block it now emits, ahead of the redirect catch-all, the package's fixed `.well-known` redirects (previously dropped while published) and one local proxy handle per local path, with the same prefix strip and headers as the unpublished handle. Caddy runs the longest matching handle, so local paths win over `/apps/nextcloud/*`. The tunnel entry and the unpublished output are unchanged.
- `catalog/nextcloud.yaml`: `remote.php/*`, `ocs/*`, `status.php`, `index.php/login/v2*`.
- craftfiles: the client already follows no redirects (`NewClient` returns `ErrUseLastResponse`), so credentials never leave the host. A 3xx now reports the status, the `Location`, and why the link does not follow it.
- Running appliances: routes are stored, not regenerated from the manifest, so `server.RefreshLocalPaths` (run by `RunCraftMigration` at daemon start, after the craft migration) copies the package's `local_paths` onto stored path routes and reconciles the edge once when something changed. Install and app-move write the field too. An existing appliance picks it up when the daemon restarts after the update.

## Results

Go tests: `internal/docker/lanredirect_test.go` (published Nextcloud proxies the exempt paths locally and redirects the rest; unpublished output identical with or without `LocalPaths`; validation), `internal/catalog/routehost_test.go` (manifest validation), `internal/craftfiles/review_test.go` (redirect message, no request reaches the redirect target), `internal/server/craftmigrate_test.go` (refresh of an existing route, quiet second pass). `go build`, `go vet`, `go test ./...` and the route/caddy pytest subset pass. Not checked live (no appliance in this session).
