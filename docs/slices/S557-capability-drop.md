# S557: cap_drop ALL with per-service add-backs

## Goal
Close the rest of threat-model gap G-7 (owner decision 2026-12-17): every catalog service renders `cap_drop: [ALL]` plus a `cap_add` list declared in its manifest. S551 added no-new-privileges; read-only root and user mapping stay out of scope (see `docs/DEFERRED.md`).

## Changes
- `internal/catalog/schema.go`: `hardening` gains `capabilities` (the add-back list) and `dropcapabilities: false` (opt-out). Names must be on a fixed allow-list of Linux capabilities, uppercase and without `CAP_`. `SYS_ADMIN`, `NET_ADMIN` and `SYS_PTRACE`, and an opt-out, need `hardening.reason` (at least 20 characters); a reason without one of those is refused.
- `internal/catalog/compose.go`: `Generate` renders `cap_drop: [ALL]` and `cap_add` for every service (Authentik included); an opt-out renders neither. `mergeCapAdd` merges with any `cap_add` already on the rendered service (the renderer has none today).
- `internal/docker/{caddy,adguard,headscale}.go`: the platform stacks drop ALL and add back Caddy `NET_BIND_SERVICE`, `DAC_OVERRIDE`; AdGuard `NET_BIND_SERVICE`, `NET_RAW`, `DAC_OVERRIDE`; Headscale `DAC_OVERRIDE`.
- Every catalog manifest carries a comment per service with its reason and confidence.
- No service opts out. Existing installs pick this up on their next re-render (install, configure, update); there is no migration.

## Rules applied by image family
- Root then drop to a user (LinuxServer s6, gosu, su-exec, Nextcloud, FreshRSS, linkding, Mealie): `CHOWN, DAC_OVERRIDE, FOWNER, SETGID, SETUID, KILL, NET_BIND_SERVICE`; s6-overlay v3 images add `SETPCAP`.
- Official Postgres, MariaDB, Redis and Valkey: `CHOWN, DAC_OVERRIDE, FOWNER, SETGID, SETUID`.
- Root with no drop (Jellyfin, Immich, Komga, Navidrome, Memos): the same five, kept conservatively so files owned by other users stay writable. Actual Budget, which never drops, keeps only `CHOWN, DAC_OVERRIDE, FOWNER`.
- Non-root from the start (Authentik server and worker, craft nginx images, everything bridges): nothing.
- Uptime Kuma adds `NET_RAW` for ping.

## Tests
- `internal/catalog/hardening_test.go`: render default and opt-out, merge, validation (unknown, lowercase, dangerous without reason, opt-out rules), and a table over every curated manifest.
- `internal/docker/hardening_test.go`: the three platform stacks.

## Live checklist
Each row must be checked on a real appliance after a re-render: the service starts, reaches healthy, and the named function works. A failure that shows `Operation not permitted` or `permission denied` at start means a missing capability: add it to the manifest with a reason and re-run. Medium confidence means the image behaviour was inferred, not tested.

| App | Service | Add-back list | Confidence | Watch for |
|---|---|---|---|---|
| actual-budget | actual-budget | CHOWN, DAC_OVERRIDE, FOWNER | medium | fails to write /data at start; open a budget |
| audiobookshelf | audiobookshelf | CHOWN, DAC_OVERRIDE, FOWNER, SETGID, SETUID, NET_BIND_SERVICE | medium | fails to bind port 80 or write /config and /metadata; library scan works |
| authentik | server | (none) | medium | login page loads; no "permission denied" on /data or /media |
| authentik | worker | (none) | medium | worker logs show tasks running; certificate discovery and blueprints apply |
| authentik | postgresql | CHOWN, DAC_OVERRIDE, FOWNER, SETGID, SETUID | high | container reaches healthy; no "chown: Operation not permitted" at start |
| bookstack | bookstack | CHOWN, DAC_OVERRIDE, FOWNER, SETGID, SETUID, KILL, NET_BIND_SERVICE, SETPCAP | medium | fails to chown /config or nginx fails to bind 80 at start; sign-in works |
| bookstack | db | CHOWN, DAC_OVERRIDE, FOWNER, SETGID, SETUID | high | mariadb fails to initialise or chown /var/lib/mysql at start |
| calibre-web-automated | calibre-web-automated | CHOWN, DAC_OVERRIDE, FOWNER, SETGID, SETUID, KILL, NET_BIND_SERVICE, SETPCAP | medium | fails to chown /config or /calibre-library at start; ingest of a dropped book works |
| freshrss | freshrss | CHOWN, DAC_OVERRIDE, FOWNER, SETGID, SETUID, KILL, NET_BIND_SERVICE | medium | apache fails to start; feed refresh (cron) runs |
| gitea | gitea | CHOWN, DAC_OVERRIDE, FOWNER, SETGID, SETUID, KILL, NET_BIND_SERVICE, SETPCAP | medium | fails to chown /data at start; git push over HTTPS works |
| immich | server | CHOWN, DAC_OVERRIDE, FOWNER, SETGID, SETUID | medium | start fails writing /data; upload a photo; video transcode with GPU if granted |
| immich | machine-learning | CHOWN, DAC_OVERRIDE, FOWNER, SETGID, SETUID | medium | smart search/face jobs run; model cache writes succeed |
| immich | database | CHOWN, DAC_OVERRIDE, FOWNER, SETGID, SETUID | high | fails to chown the data directory at start |
| immich | cache | CHOWN, DAC_OVERRIDE, FOWNER, SETGID, SETUID | high | fails to chown /data at start |
| jellyfin | jellyfin | CHOWN, DAC_OVERRIDE, FOWNER, SETGID, SETUID | medium | library scan writes /config; hardware transcode works with GPU (/dev/dri group access) |
| komga | komga | CHOWN, DAC_OVERRIDE, FOWNER, SETGID, SETUID | medium | fails to write /config at start; library scan works |
| linkding | linkding | CHOWN, DAC_OVERRIDE, FOWNER, SETGID, SETUID, KILL, NET_BIND_SERVICE | medium | bootstrap.sh fails to chown data; bookmark save and sign-in work |
| mealie | mealie | CHOWN, DAC_OVERRIDE, FOWNER, SETGID, SETUID, KILL, NET_BIND_SERVICE | medium | fails to chown /app/data at start; recipe import works |
| memos | memos | CHOWN, DAC_OVERRIDE, FOWNER, SETGID, SETUID | medium | fails to re-own /var/opt/memos at start; create a memo |
| navidrome | navidrome | CHOWN, DAC_OVERRIDE, FOWNER, SETGID, SETUID | medium | fails to write /data at start; library scan and playback work |
| nextcloud | nextcloud | CHOWN, DAC_OVERRIDE, FOWNER, SETGID, SETUID, KILL, NET_BIND_SERVICE | medium | first-start rsync/chown into /var/www/html fails; upload and cron job run |
| paperless-ngx | webserver | CHOWN, DAC_OVERRIDE, FOWNER, SETGID, SETUID, KILL, NET_BIND_SERVICE, SETPCAP | medium | s6 fails to start services or chown /usr/src/paperless/data; consume a document |
| paperless-ngx | db | CHOWN, DAC_OVERRIDE, FOWNER, SETGID, SETUID | high | fails to chown the data directory at start |
| paperless-ngx | broker | CHOWN, DAC_OVERRIDE, FOWNER, SETGID, SETUID | high | fails to chown /data at start |
| uptime-kuma | uptime-kuma | CHOWN, DAC_OVERRIDE, FOWNER, SETGID, SETUID, NET_RAW | medium | ping monitors fail (needs NET_RAW); HTTP monitors and push endpoint work |
| vaultwarden | vaultwarden | CHOWN, DAC_OVERRIDE, FOWNER, SETGID, SETUID, NET_BIND_SERVICE | medium | fails to bind port 80 or write /data; log in and sync |
| vikunja | vikunja | CHOWN, DAC_OVERRIDE, FOWNER, SETGID, SETUID | medium | fails to write files dir or database at start; create a task |
| Caddy (platform) | caddy | NET_BIND_SERVICE, DAC_OVERRIDE | medium | fails to bind 80/443, cannot write caddy-data or reach the craft and dashboard sockets |
| AdGuard (platform) | adguard | NET_BIND_SERVICE, NET_RAW, DAC_OVERRIDE | medium | fails to bind port 53, cannot write work/conf, DHCP (if enabled) cannot open raw sockets |
| Headscale (platform) | headscale | DAC_OVERRIDE | medium | cannot write config/data or its unix socket |

Static craft and everything-bridge apps (nothing added back, high confidence; watch only that the page loads and, for bridges, that sign-in and saves work): api-client, cadcraft, circuits, contacts, deckcraft, designcraft, effectcraft, expense, figcraft, filmcraft, gridcraft, inventory, lightcraft, notes, parametric, pdfcraft, photocraft, projects, records, solitaire, soundcraft, sudoku, tasks, three-d, time-tracking, vectorcraft, wordcraft.
