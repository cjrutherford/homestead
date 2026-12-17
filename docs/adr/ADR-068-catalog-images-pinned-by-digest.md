# Catalog Images Pinned by Digest

## Status

Accepted

Decided by the owner on 2026-12-17 (threat model G-5). Amends ADR-056: it
reverses that ADR's "pin digests: rejected for now".

## Context

Catalog images are pinned by tag only. A registry retag or a compromised
publisher account changes what a new install or re-render pulls, and nothing
notices.

## Decision

- Every image a catalog manifest names, including GPU variants, is written as
  `repository:tag@sha256:<digest>`. The digest is the multi-arch index (or
  manifest) digest the registry returns for that tag. Locally built craft
  images are exempt, as they are from the publisher class.
- Manifest validation refuses a pulled image without a digest. A test checks
  every curated manifest.
- The rendered `compose.yaml` carries `tag@digest`, so Docker pulls by digest
  and the tag remains readable for people and for Compose without Homestead.
- Update discovery keeps reading the tag. When the update plan proposes a new
  tag, it resolves that tag's digest from the registry at plan time, shows it
  in the preview, and applies exactly that digest. If the digest cannot be
  resolved, the plan is refused with the reason. It never falls back to the
  bare tag.
- Catalog maintenance refreshes digests with a repository script (`make
  catalog-digests`), which needs network access. Its output is reviewed like
  any other manifest change.

## Consequences

- What installs is exactly what was reviewed, until the owner approves an
  update.
- Updates need the registry to be reachable at plan time, as discovery
  already does.
- Existing installs move to digest references on their next re-render or
  update. A digest that resolves to the image already running changes
  nothing at runtime.
