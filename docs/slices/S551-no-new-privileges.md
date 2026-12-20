# S551: no-new-privileges by default

## Goal
Part-close threat-model gap G-7 (owner decision 2026-12-17): every catalog service runs with `security_opt: ["no-new-privileges:true"]`. `cap_drop`, `read_only` and user mapping are not added.

## Changes
- `internal/catalog/compose.go`: `Generate`, the one renderer of every catalog app (Authentik included), adds `security_opt` to every service through `mergeSecurityOpt`. An existing `security_opt` list is merged, and a service that already sets `no-new-privileges` is not doubled.
- `internal/catalog/schema.go`: optional per-service `hardening:` block (`nonewprivileges: false` plus a required `reason` of at least 20 characters). Validation refuses an opt-out without a reason and a reason without an opt-out.
- `internal/docker/{caddy,headscale,adguard}.go`: the three static platform stacks carry the same option. Authentik is a catalog app, so it gets it from `Generate`; cloudflared runs on the host, not in Compose.
- No app opts out: no catalog compose file or entrypoint in the repo needs setuid at runtime (no `sudo`; `gosu`, `su-exec`, `s6-setuidgid` and `su` run by root only drop privileges).
- Existing installs pick the option up on their next re-render (install, configure, update). There is no migration. Drift fingerprints are re-baselined on every write, so a re-render reports no drift.

## Tests
- `internal/catalog/hardening_test.go`: merge cases, default and opt-out render, opt-out validation, and a table over every curated manifest checking each rendered service.
- `internal/docker/hardening_test.go`: the three platform stacks.

## Apps needing a live check
Apps whose images may rely on file capabilities or setuid helpers: uptime-kuma (ping monitors), jellyfin and immich (ffmpeg, GPU devices), nextcloud (entrypoint `su`/apache, cron), paperless-ngx, calibre-web-automated, bookstack, gitea and audiobookshelf (s6 init), authentik, and the Caddy and AdGuard platform stacks (ports 80, 443, 53 as root). Check each starts and its main function works after the next re-render.
