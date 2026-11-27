# S519 — an approved app publish survives other apps publishing first

## Goal

Seen live on 2026-11-27 (audit log): the owner approved Jellyfin's install and its setup plan, including the publish digest, at 17:04:44. Immich's setup, running at the same time, published `immich.<domain>` at 17:05:24. Jellyfin's publish step then stopped at 17:06:06 with "The plan changed since it was approved". Re-approving gave the identical Jellyfin route and succeeded.

## Dependencies

S290, S313, S326 (setup publish step), ADR-041, ADR-044, ADR-048.

## Root cause

`appPublicPlan.digest()` hashed the plan's JSON, which includes `connector_before` and `connector_after`: every public name on the tunnel, other apps' included. Any other app's publish changed those lists, so a digest approved earlier no longer matched. Address, sign-in and people steps were not involved.

## Design

- The digest no longer covers `connector_before` / `connector_after`. They are still shown in the plan, as context. What stays authorized: the hostname or path, target route, tunnel and tunnel id, zone, DNS changes (and the record ids they replace or keep), certificate coverage, app settings, sign-in digest, warnings.
- Something this app depends on that really changed still refuses:
  - the tunnel replaced or the zone moved (digest changes);
  - a name already used: `<name> is already on the tunnel, delivered to <route>, which belongs to another app`;
  - a path used by another route (`planPathAdd`): `/apps/x/ is already used by another app's route <host>, so <app> cannot answer there`.
- The refusal says what changed. The install handler checks the public digest against a freshly built plan; it now also stores a `publishBasis` (tunnel, tunnel id, zone, name, path, route, DNS summary) on the setup's public approval. It is set by the daemon, never read from a client. When the digest later differs, `appPublic.start` returns `planChangedError`, which still matches `errPlanChanged`, and the setup step reason reads, for example, "The plan changed since it was approved: the tunnel changed from homestead (tid) to replaced (tid2). Nothing was changed. Review the new plan, then resume or skip." Records saved before this slice have no basis and keep the generic message.
- The standalone `.../public/plan` and `.../public/apply` flow shares `digest()` and `start`, so it has the same fix; the 409 text names the change when a basis is given (only the setup supplies one).
- ADR-041 says the plan "shows the connector's ingress before and after"; that is unchanged. No ADR states that the digest covers it, so none is contradicted.
- Digest values change with this slice, so a publish approval made before upgrading will ask to be approved again once.

## Results

Go tests (`internal/server/apppublic_survive_test.go`): approve immich, publish gitea, then immich's apply succeeds; tunnel replaced is refused naming the tunnel change; another app taking the hostname is refused naming its edge route; another app taking the path is refused naming its route. `TestAppPublicAnticipatedSignIn` "tunnel" case now replaces the tunnel instead of adding an unrelated name (which is, by design, no longer a change). No route, command or dashboard change, so `docs/PARITY.md` is unchanged. Not checked live.
