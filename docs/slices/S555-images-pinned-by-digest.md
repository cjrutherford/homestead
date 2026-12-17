# S555: catalog images are pinned by digest

## Goal
Close threat-model gap G-5 (ADR-068, amends ADR-056). Catalog images were pinned by tag only, so a registry retag changed what a new install or re-render pulled and nothing noticed.

## Changes
- `internal/imageref` is the single image-reference parser (`Host`, `Repository`, `Tag`, `Digest`; `Name`, `Canonical`, `WithTag`, `WithDigest`). Manifest validation, `GPUVariantOf`, drift comparison (`normalizeImage`), update discovery (`ParseImage`, `dockerHubRepo`, `tagOf`) and the Authentik version read in `internal/server/sso.go` all use it; the ad hoc `:`/`@` splits are gone. `tag@digest` is parsed correctly (the old `tagOf` split on the colon inside the digest).
- Validation (`internal/catalog/schema.go`): a pulled image, and every `gpuimages` value, needs `@sha256:<64 hex>` and a non-`latest` tag. `homestead/craft-*` and `homestead/everything-*` images are exempt and still held to the craft form by `validateCraftServices`.
- `cmd/catalog-digests` (run through `scripts/catalog-digests` and `make catalog-digests`) resolves each manifest image's tag to the registry digest and rewrites `image:` and `gpuimages:` values in place, keeping comments and layout. A failure is printed, the image is left as it was (so validation keeps failing for it) and the exit code is 2.
- `internal/update/digest.go`: `DigestResolver` and `RegistryResolver`, a registry v2 client with anonymous bearer tokens (HEAD manifest, `Accept` covering OCI index, Docker manifest list and single manifests, read `Docker-Content-Digest`). It follows the registry's own `Www-Authenticate` challenge, so Docker Hub, ghcr.io, lscr.io, quay.io and others work through one path.
- Update plan: when discovery proposes a newer tag, `PlanUpdate`/`PlanUpdateFromDiscoveries` take a `DigestResolver`, resolve the new tag's digest and set `Target` to `repo:tag@digest`; `ServiceUpdate.Digest` carries the digest. A resolver error, a malformed digest or a nil resolver refuses the plan (`*update.RefusedError`) and never falls back to the bare tag. The updates list shows a refused package with its reason (`refused` field); apply binds to the preview: the body carries `targets` (service to the exact pinned `Target` that was shown), apply re-plans, and any difference, missing or extra service answers 409 "the image changed since you reviewed it; review the update again". `homesteadctl updates apply` plans first, prints the targets and sends them; the dashboard sends the targets of the row it shows. Tests: `TestUpdatesApplyBindsToReviewedTargets` (moved tag refused, matching targets apply), the CLI stub and the dashboard spec assert the targets are sent. The CLI prints `digest:` under each move and the refusal; the dashboard shows the digest and the refusal.
- The rendered `compose.yaml` carries `image: repo:tag@sha256:...`, which plain `docker compose` accepts.
- All curated manifests were filled by running `make catalog-digests` against the live registries.

## Registries that failed
None. All 54 pulled catalog images resolved (Docker Hub, ghcr.io and lscr.io).

## Tests
Parser table tests (`internal/imageref`), digest required/refused and craft exemption (`schema_test.go`), `TestEveryCuratedImageIsPinnedByDigest`, drift of `tag@digest` against the running container (`TestLiveTagPlusDigestPins`), resolver against a local registry double (`internal/update/digest_test.go`, no network), plan resolves and shows the digest and refuses on failure (`plan_test.go`), the script against a fake resolver (`cmd/catalog-digests`), dashboard spec for the digest and the refusal. Existing fixtures that build manifests now carry a digest.

## Not done
See DEFERRED (no retry or backoff on rate limits).
