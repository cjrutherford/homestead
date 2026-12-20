# S540 — Live checks on shangrila

Phase D of the 2026-12 scorecard plan. Read-only checks on the client demo
appliance (shangrila, 0.0.9-1) on 2026-12-17. Nothing was deployed or
changed; SQLite was opened with `-readonly`.

## Results

| Check | Result |
|---|---|
| Package and units | `homestead 0.0.9-1`; `homestead-server` and `homestead-tunnel` active, tunnel 0 restarts since 2026-12-13 |
| `/healthz` (local and public) | `{"status":"ok","version":"0.0.9"}` |
| Daemon log, 24 h | no errors, no warnings |
| Containers | all 21 Homestead containers up 3 days; every one with a healthcheck reports healthy |
| Local names | all `.local` and `.lan` names answer (200, or 302/307 to sign-in) with Homestead Local CA certificates valid to Feb 2027 |
| Shared-origin paths | `/apps/nextcloud/status.php`, `/apps/photocraft/`, `/apps/wordcraft/`, `/_homestead/` 200; Jellyfin and Authentik redirect |
| Public names (from the internet) | dashboard, Actual Budget, Immich, Mealie, Vaultwarden 200 through Cloudflare; dashboard name has a Let's Encrypt certificate valid to Feb 2027 |
| Public dashboard gate | the SPA shell is public; `/api/v1/session` and `/api/v1/version` answer 401 without a session |
| Nightly backups | policy 02:00, keep 7; all 9 data-keeping apps backed up at 02:00 with succeeded operations; PhotoCraft and WordCraft are skipped as stateless |
| Storage | `/` 79 % (shared host), app storage 1 %, backup 23 % |

## Findings

- The tunnel connector logs about 30 QUIC idle-timeout errors an hour
  (`datagram manager error: timeout: no recent network activity`). The
  connector reconnects each time, never restarts, and the public names
  stayed reachable, but the log is noisy and a dropped connection can
  fail an in-flight request. Recorded in `docs/DEFERRED.md`.
- Doctor was not run: it needs an owner session, and the check was kept
  to read-only host access. The probes above cover its edge, cert, backup
  and tunnel checks.

## Verification

Commands ran over SSH as the host user, with `sudo` only to read the Caddy
route files, the journal and the database.
