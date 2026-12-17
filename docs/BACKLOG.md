# Backlog

Triaged on 2026-12-17 in S538 from `docs/DEFERRED.md`. That file is still the detailed ledger; this page ranks what is open. Of 741 ledger entries, 89 were closed or obsolete and were removed from the ledger (they remain in git history before S538), 23 are v1 non-goals, and 629 are open: 4 P1, 151 P2 and 474 P3.

Priorities: **P1** security, data loss, or a correctness bug that can break an owner's appliance. **P2** a gap or rough edge an owner would hit. **P3** internal, developer, test or nice-to-have work.

When a slice closes an item, delete it from `docs/DEFERRED.md` and from this page.

## P1

1. **SSO link URL is a bearer credential (S286, sso).** Whoever completes the Authentik link URL within its 10 minutes links their account as the owner's. Bind the link intent to the owner's browser, or have the dashboard confirm the subject before it is recorded. Candidate for the S539 threat model.
2. **Disabling a person leaves live sessions (S317, people).** The person is set inactive in Authentik, but sessions they already hold last until they expire. Homestead's own person sessions are revoked through `EndSessions` (`internal/server/people.go`); verify whether the remaining gap is Authentik's sessions only, and end those too.
3. **A failed app move can leave the app stopped silently (S401, apps).** A move that fails between its stop and up steps leaves the stack down, and the error does not say so. The failure path should bring the stack back up, or say that it is down.
4. **Everything backups copy live SQLite files (S368, backup).** The backup copies `data/` as is, with no online SQLite backup first, so a backup taken during a write can be inconsistent. Add a pre-copy snapshot hook.

Close calls kept at P2, worth a look in S539: sign-in made before S314 stays open to every Authentik user until the owner re-plans; the credential-reveal audit is not fail-closed (S317); Gitea's per-person "none" access is not enforced while local passwords work (S416); the firewall boot window (S421, S422) the owner accepted.

## P2

### security (S539 threat model)

- Step-up for trust-key, backup-recipient, tunnel, firewall and platform-apply routes (G-4, S539)
- Audit the recovery socket password reset (G-2, S539)
- Container hardening defaults for catalog services (G-7, S539)
- Bind the secret name as AES-GCM additional data (G-8, S539)
- Tamper-evident audit log with an off-box copy (G-10, S539)
- Dockge stack binds 5001 on all interfaces with a first-visitor login; latent, nothing deploys it (G-6, S539)

### apps (50)

- Immich GPU grant not re-applied; pre-S514 installs need reinstall (S514)
- Cannot change GPU choice on installed app without reinstall (S513)
- Drift misses env/command etc; stopped stack not seen as drift (S262)
- Pre-S249 installs lack edge network; no planned flow attaches it (S254)
- Stack with missing compose.yaml cannot be uninstalled via API (S288)
- Uninstall leftovers: public names and sign-in not removed in same operation (S299)
- Path move refused while app has a public name; Authentik needs tunnel teardown (S315)
- Stale revealed Immich admin password if changed in the app (S318)
- Owner-chosen first-run admin password not supported in secret schema
- Stale Homestead-added Nextcloud trusted names stay trusted (S396)
- Path-served apps keep local base URL after publishing (S407)
- Moving a gated app to a path route fails validation (S418)
- Vikunja team membership from Authentik groups (the vikunja_scope mapping and vikunja_groups claim) is not wired; (S357)
- CalDAV against Nextcloud is not wired: Vikunja serves its own CalDAV and the owner adds it in the calendar app. A (S357)
- Sign-in is not exclusive: Vikunja's local login and open registration stay on (auth.local.enabled, (S357)
- Vikunja's OpenID provider cannot be a *_FILE or environment value, so the client secret lives in a rendered config (S357)
- Vikunja cannot run under a path, so it keeps a name of its own (vikunja.<zone>), like Immich; Mailer, reminders by (S357)
- Actual Budget takes no role from Authentik groups: the first person to sign in becomes the server owner and (S358)
- Actual stores the OpenID client secret in its own account.sqlite (auth table, written by Actual at startup from (S358)
- Sign-in is not enforced (ACTUAL_OPENID_ENFORCE unset): a server password set before sign-in stays as a second (S358)
- Memos takes no role from Authentik groups: people created at first Authentik sign-in are always ordinary users, (S359)
- Memos stores the client secret in its own database (data/memos_prod.db, backed up with the app) and in the private (S359)
- The Kuma script writes Kuma's own database and must be re-verified on every Kuma update (pin test (S422)
- BookStack sign-in must be re-verified on every BookStack update (roles table, GroupSyncService role matching, OIDC (S366)
- The seeded administrator keeps a generated password nobody sees unless revealed; no Homestead-run reset. BookStack (S366)
- The docker exec one-liner for the database check in the slice file reads the password from the mounted file; a CLI (S366)
- the Gitea administrator's one-time password is read from gitea admin user create --random-password output because (S444)
- while Authentik sign-in is on, Memos password sign-in is off for ordinary users (the only way to refuse anonymous (S446)
- Memos's declarative users (bootstrap users) were not used: the first-user API (needsSetup, CreateUser) was (S446)
- Actual Budget's owner is seeded in its account database (users table) at install; verified against 26.10.0, (S447)
- Authentik 2026.8 sends email_verified=false for every user. Mealie's check is turned off in its package; other (S448)
- Navidrome's /share/* and /rest stay open at the gate by design (own credentials; share links are open once the (S451)
- Komga's library administration (scan, add library) needs its recovery administrator; people who sign in are (S452)
- Paperless-ngx documents are private to the uploader (object permissions); there is no shared household library by (S453)
- the install wizard (i1 flow) ticks "Also publish" by default for Paperless-ngx's address; check that default (S453)
- acceptance (Immich): every person who signs in to Immich for the first time lands on Immich's own per-person (S458)
- acceptance (Jellyfin): <bulk>/jellyfin/media/* is root-owned mode 0750, so the checklist's "copy a video in" needs (S458)
- Immich 3.3.0 has no setting that skips the per-person /auth/onboarding tour. The only switch is the per-user (S460)
- (1) Two gated path apps would share one Authentik external host (the dashboard's), and a proxy provider matches (S472)
- Audiobookshelf 2.37.1 cannot serve under /apps/audiobookshelf/: the Nuxt client bakes /audiobookshelf/ into its (S473)
- Komga's /apps/komga/ session cookie path and the mobile/OPDS clients (Komelia, Tachiyomi extensions) pointing at (S474)
- Paperless-ngx's mobile and API clients (paperless-mobile, scanner uploads) pointing at the old (S475)
- Linkding's browser extension and mobile clients pointing at the old linkding.<zone> name need the new address (S476)
- FreshRSS 1.30.4 cannot serve under /apps/freshrss/ with Authentik sign-in: Docker/FreshRSS.Apache.conf hard-codes (S477)
- (1) Resolves S472 item 1: a second gated path app uses the shared provider (ADR-062), not one of its own. (2) An (S480)
- (1) A craft app is published in two approved steps (apps public, then apps sign-in); between them its public path (S481)
- apps public plan|apply --route (flag gap G8) has no dashboard field. Every one of the 46 catalog manifests has (S488)
- PAPERLESS_PROXY_SSL_HEADER is in the manifest, so new installs have it; an install from before S497 keeps its (S497)
- the published-path LAN redirect (ADR-062 amendment) is by name only; an API client on the LAN that cannot follow a (S498)
- other packages with API/sync clients behind S498's redirect (Navidrome/Subsonic clients, Komga/Kavita readers, (S517)

### sso (30)

- Link sets max_age=30 but auth_time not verified (S286)
- Sign-in drift is reported but never put back (no repair action) (S314)
- Sign-in made before S314 stays open to every Authentik user until re-plan (S314)
- After a move the owner must re-plan app sign-in by hand (S315)
- Publishing or cert change does not re-plan app sign-in (S323)
- Install without a kept Authentik token skips sign-in (S324)
- Move with failed sign-in step leaves sign-in on old address (S400)
- Rotating an env-oidc client secret does not re-sync Authentik (S404)
- Paperless provider-file-only re-apply does not recreate container (S413)
- CWA stores redirect host; address change needs sign-in re-apply (S415)
- Gitea per-person none not enforced; local passwords keep working (S416)
- Audiobookshelf advanced permissions claim and the guest role are not mapped (S417)
- Turning sign-in off leaves accounts created by it; they keep a link and can no longer sign in with OpenID (S417)
- Forward-auth is wired for Navidrome only: MariaDB-backed apps, a second (non-embedded) outpost and other apps are (S418)
- ADR-054 install-review does not yet show forward-auth apps (installAccessMode still says self-managed for (S418)
- ReadAccounts runs docker cp on every status call for an enabled gate; no cache (S418)
- Owner username is not in the people table, so owner/local-account collisions are not checked; a person added later (S418)
- Kuma's own login stays on behind the gate (two sign-ins). The route back to a single login is a host firewall rule (S419)
- MariaDB-backed Kuma and Prometheus scraping of /metrics through the gate are not handled (S419)
- ADR-054 install review does not yet show Kuma's admin-only gate (S419)
- Apply reports success a few seconds before the embedded outpost has loaded a new provider; the gate answers 404 (S419)
- nft --check of the gate rules is skipped in unprivileged local test runs (S506 closes this for CI, which runs it (S421)
- Only the built-in SQLite database is supported for Kuma's own-login-off; a Kuma on MariaDB (embedded or external) (S422)
- The Kuma account has a random unknown password; the owner who wants Kuma's own login back sets one with npm run (S422)
- the forward-auth sign-in plan opens with "Nothing changes: the Authentik gate is on…" even when the own-login-off (S422)
- restoring grants runs when sign-in is applied; a person added to Authentik by hand to a group Homestead has no (S456)
- every OIDC app's claim now lists only its own three groups (users, admins, owner) and answers to profile (the (S499)
- Komga's public-name denial: Casey's refusal shows in Komga's Authentik popup ("Permission denied"), not on Komga's (S499)
- Nextcloud admin rights are removed at once when a person is revoked from Nextcloud, demoted to user, disabled or (S500)
- turning Nextcloud sign-in off disables the homestead_sso app but leaves its files in custom_apps/ and leaves any (S500)

### other (10)

- Setup/tunnel/app-name/backup/sign-in residuals (mixed; many sub-items closed in S294-S312) (S292)
- ADR-058 (S441), unproven live, listed once; the owner checks them in the "ADR-058 owner acceptance (S441)" section
- Acceptance run, public names for Nextcloud, Immich, Jellyfin, BookStack and Linkding were not published, so
- Acceptance PLAT-DOCTOR-1 (info): with the appliance resolver off, Doctor shows one amber app-reach item per app
- Acceptance run, Everything apps (low, Tasks/Projects/Records/Notes/Contacts/Inventory/Time tracking on VM 2): (1)
- Public name refusal message (low, EV-API-CLIENT-7): the appliance's own public name resolves to IPv6 Cloudflare
- Low: API Client empty state says "save, share and run them together" though there is no sharing; 3D drops an
- Medium (CRAFT-FIGCRAFT-5, CRAFT-SOUNDCRAFT-5): FigCraft and SoundCraft keep no work in the browser. (DesignCraft
- Medium (CRAFT-FIGCRAFT-4): FigCraft export produces no file. The Export dialog (PNG..PDF) closes without a
- Test notes: SoundCraft Bounce Mix, DesignCraft Export Page as PNG, CADCraft DXF save and FilmCraft/EffectCraft

### dashboard (8)

- No operation cancel route; hung operation needs daemon restart (S255)
- Operation detail has no cancel or retry action (S283)
- Unlink Authentik and Re-issue all run without confirm dialog (S284)
- Owners with no stored theme choice now get dark by default (S310)
- the app page has no Update ready fact; the Sign-in fact is omitted for forward-auth apps (no source field); there (S526)
- the Get step is a page at /admin/catalog/:name/install (owner 2026-11-29: no side sheet). Hostname, port, extra (S527)
- the catalog shows "Update ready" only from the last recorded check (opening the Updates page records it); there is (S529)
- Craft files and the apps dashboard were not converted; they do not list catalog apps in the old list style. Craft (S530)

### updates (8)

- Platform apply: no daemon-state backup before move; one previous binary kept (S265)
- First signed release and signing ceremony; dev builds placeholder key (S493)
- CWA sign-in depends on internal app.db schema; every update must be re-verified (S415)
- Gitea sign-in depends on internal login_source schema; re-verify each update (S416)
- Audiobookshelf sign-in must be re-verified on every update (S417)
- Release trust (S443, from the platform run; PLAT-UPDATE-3, PLAT-DOCTOR-1): plain builds still embed the
- Acceptance PLAT-UPDATE-3 (low): updates verify and the dashboard Verify answer "artifact, checksums, and signature
- keygen.sh needs minisign on the owner machine and was not run against the real binary here; S506 installs minisign (S493)

### network (7)

- Other containers sharing a network with an auth-off app can still reach its port (ADR-055 §5 residual); a (S421)
- The gate table is applied by the daemon's own reconcile and a five-minute pass, not persisted across reboot by an (S421)
- With firewall_mode=external the rules are not applied and no script for them is shown in the firewall plan; owners (S421)
- The host block drops non-root access to unpublished ports of every Docker container, not only Homestead's (S421)
- The boot window before the daemon's first host-block reconcile (accepted by the owner) and containers sharing a (S422)
- the redirect is a 307 to the first public name; a client that does not follow redirects or drops credentials on a (S449)
- the Nextcloud craft-files link base URL (craftlink.go), the move plan's craft-files target (appmove.go), the (S524)

### backup (6)

- Restore execution has no API/CLI route; SSH-key recipients unsupported (S275)
- Restoring app data from backup runs lacks a surface (S234)
- Immich/Nextcloud DB copies not crash-consistent; restore no CLI (S276)
- Only one SQLite export per package; restore loses sessions or CWA settings
- rotation re-wraps existing runs under the resolved backup destination only; runs on another mount that is not the (S492)
- rotation re-wraps in the background and no longer resumes: a re-wrap interrupted by a daemon restart is cancelled, (S505)

### craft (6)

- Existing Nextcloud needs manual occ trusted_domains on route change (S254)
- Puter strings remain only in places a person does not reach on Homestead: sign-in-only screens, the hidden AI (S467)
- Notes, Circuits, Parametric, API Client, Records and 3D ship no service worker, so with the container stopped they (S468)
- FigCraft web build has no working document save or export (upstream gap, no Homestead shim, owner 2026-11-08) (S491)
- SoundCraft web build has no working document save or export (upstream gap, no Homestead shim, owner 2026-11-08) (S491)
- DesignCraft save works; the CRAFT-DESIGNCRAFT-5 failure was a harness problem (the run did not listen for the (S491)

### people (5)

- No detection of generated or temporary admin password (S287)
- People audit record written after change, not fail-closed (S317)
- a pending purge is retried by a two-minute timer only, not at the moment the app starts; a stopped app that starts (S427)
- disabling a person in People does not purge (ADR-058 purges on removal and on app revoke only); Authentik refuses (S427)
- Acceptance PLAT-PEOPLE-3 (low): a Homestead person whose username already exists as a local account in an app

### tunnel (5)

- Held tunnel plan not guarded against sign-in change elsewhere (S322)
- No in-place refresh of an existing tunnel's routes (S395)
- removing a public name from a forward-auth app (Kuma) leaves its Authentik provider on the old name: the LAN name (S451)
- (1) A move that fails after the edge step (for example the sign-in re-plan) stops before the old name's removal, (S471)
- (1) Rollback of a half-done move (put the app back on its old name) is not built: the app's settings (app_url, (S479)

### catalog (4)

- Multi-arch, maintenance and source checks are human-verified and recorded in each slice file; no registry (S360)
- The publisher is not shown to the owner in apps show, the plan or the dashboard; only the manifest and the catalog (S360)
- The LinuxServer FILE__ secret convention versus the ADR-052 secret entrypoint is confirmed per package in (S360)
- Wave 3 (owner 2026-11-01, after S422): the *arr suite is deferred — S361 Prowlarr, S362 Sonarr+Radarr (bundled, (S422)

### cli (3)

- Session follow-ups: Origin check, list/revoke sessions, CLI keyring (S256)
- CLI cannot approve sign-in or people with an install (S324)
- (1) The export holds secret names, never values, so it needs no fresh sign-in; if a later export ever carries (S483)

### install (3)

- No canonical repo URL; curl-pipe install awaits distribution (S220)
- Setup running at daemon restart is not resumed automatically (S324)
- Install-time Authentik for adapterless apps and partial grant recovery

### docs (2)

- the guide has no search, no versioned archive of older guides and no PDF/print stylesheet (owner decision: none (S494)
- /guide/ needs a sign-in, so an anonymous visitor gets a bare 401 instead of a redirect to the login page; revisit (S494)

### everything (2)

- Tasks (upstream, shared with real Puter) mints a dataset epoch per device on first boot of an empty account. Two (S367)
- rate-limit state is in memory per bridge process (a restart resets it). X-Forwarded-For is believed from loopback (S431)

### storage (1)

- Applying suggested layout is not atomic; partial state on refusal (S293)

### tls (1)

- Public dashboard certificate is a separate TLS approval (S323)

## P3

474 items, by area. They are in `docs/DEFERRED.md` under their slice.

| Area | Items |
|---|---|
| everything | 152 |
| craft | 51 |
| dashboard | 49 |
| sso | 48 |
| apps | 38 |
| tests | 31 |
| network | 17 |
| tls | 14 |
| people | 11 |
| install | 10 |
| catalog | 8 |
| cli | 8 |
| tunnel | 7 |
| docs | 6 |
| ci | 6 |
| backup | 6 |
| storage | 4 |
| other | 4 |
| updates | 3 |
| setup | 1 |

## v1 non-goals

These stay out of v1 by project principle (`AGENTS.md`).

- Custom ISO / installer media
- Disk partitioning and formatting
- RAID/ZFS/Btrfs management
- Clustered/multi-node Homestead
- Fleet management
- Community/third-party catalog
- Automatic domain purchasing
- Router automation beyond validated adapters
- Hosted HAI coordination service
- Multi-appliance dashboard
- Live storage migration between devices
- Hard install refusals on browser capability (owner decision 2026-10-14) (S252)
- WordCraft showSaveFilePicker patching rejected (S254)
- Non-Cloudflare droplet/relay tunnels; Cloudflare only (ADR-017)
- RP-initiated logout, multi-link, non-owner SSO, disable local login out of scope
- OIDC for CLI, RP logout, multi-link, non-owner SSO stay deferred (S286)
- Setup state per appliance, multiple admins out of scope for v1 (S287)
- Dashboard names under owner domain need ACME and ADR amendment (S289)
- Danger risky blocks stay risky panels, not permits (S309)
- Craft image verify report is a report, not a permit (S309)
- /sign-in is a settings page, uses fields (design note) (S311)
- Mail, chat, Home Assistant, object storage, CMS not planned for v1
- SAML, LDAP, rotation, group mapping out of scope
