# S522 — an app's approved publish plan matches the plan after install

## Goal

Seen live on 2026-11-28 (Shangri-La, f39e4bf): PhotoCraft (op 51/52) and WordCraft (op 57/58) installed with publish approved. The setup's address step succeeded, then the publish step stopped with "The plan changed since it was approved". Re-approving gave the identical route and succeeded. The basis compared equal, so no detail was shown.

## Dependencies

S313, S519, S498, ADR-044, ADR-062.

## Root cause (confirmed by test)

The install-time plan stands in a route `{host, path}` for the route the install will store. The installed route also carries `CraftApp` (set by the install plan for craft packages). `lanPathRedirectWarning` reads it: for a craft app the warning says the local address stays open; for the stand-in route (no `CraftApp`) it said requests are redirected with a 307. Warnings are in the digest, so the digest moved. The differing field was `warnings` only. Apps with sign-in and host-published apps were already stable (existing tests).

## Design

- `beforeInstall` marks the stand-in route's `CraftApp` from the manifest's craft image, as `catalog.RecommendRoutes` does at install.
- `publishBasis` stores a short fingerprint per other authorized plan field (`fields`). When the basis matches but the digest differs, the refusal names the moved fields, e.g. "the plan changed (certificate coverage)". Records saved before this slice have no `fields` and keep the generic message.

## Results

Tests (`internal/server/apppublic_installstable_test.go`): craft plan digest equal before and after install (failed first, naming `warnings`); refusal names "certificate coverage" when only the certificate pack changed; field-name helper. Sign-in and host-app stability stay covered by `TestAppPublicAnticipatedSignIn` and `TestAppPublicPlannedBeforeInstall`. No route, command or dashboard change; `docs/PARITY.md` unchanged. Not checked live.
