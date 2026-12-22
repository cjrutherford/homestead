# Changelog

## 0.1.0

- Added: Homestead can keep Uptime Kuma's monitors for you. Turn it on from the new Monitoring page or with `homesteadctl monitoring plan` and `monitoring apply`; it then keeps one monitor for each app, each public address, the dashboard, the server's own health (app containers, disk space, backups, certificates and Doctor's other checks) and every other container on the server. Monitors you made yourself in Kuma are never touched, and Kuma gets no access to Docker.
- Added: alerts. The owner gets alerts for everything by default; other people choose alerts for the apps they can open, on the apps page or with `homesteadctl alerts`, and the owner can set those choices for them on the People page. Alerts hold back while Homestead itself installs, updates or changes an app.
- Added: alerts by browser push (Chrome, Edge, Firefox and Safari; on an iPhone, add Homestead to the Home Screen first), with a test message and a list of the devices that get them.
- Added: alerts by email through your own mail server, set on the Monitoring page or with `homesteadctl mail set`. The connection is always encrypted and the password is stored sealed.
- Added: ntfy in the catalog, and alerts through the ntfy phone app. Each person gets their own login that reads only their own alerts. Waking iPhones goes through ntfy.sh, which gets no alert text; it is off until the owner turns it on.
- Changed: Uptime Kuma moves to 2.5.13, and its sign-in can be applied again after an update.
- Fixed: Uptime Kuma, and any other app behind Authentik sign-in that is not published, now opens on its `.local` name instead of sending you to `.lan`. On an existing appliance, apply its sign-in again (`homesteadctl apps sign-in plan uptime-kuma`, then `apply`).
- Fixed: a published BookStack opened on its local name could not sign anyone in. Its local names now redirect to the public name.

## 0.0.11

- Changed: the old data directory kept after a database major upgrade is now removed automatically 14 days later. A daily job deletes only the recorded folder (never a link or any other path) and audits each removal, and Doctor lists the kept folders with the date each goes.
- Added: an update plan now lists when the registry offers a newer major version of an app's database (Postgres, MariaDB or MySQL), and the owner can opt in to it: `homesteadctl updates list --database-major <app>` then `updates apply <app> --database-major`, or Include database upgrade on the Updates page. The offered tag keeps the running image's variant (an `-alpine` database stays `-alpine`) and never a release candidate or beta. Without the opt-in an update still keeps the database on its running major; apps whose database Homestead cannot upgrade stay on it either way, and the plan says so.
- Added: an update that moves a database to a new major version (for example Postgres 16 to 17, or MariaDB 10 to 11) can now run, for Authentik, Paperless, BookStack and other apps with a Postgres, MariaDB or MySQL database. The plan shows it and requires a backup; apply stops the app, dumps the database, moves the old data directory aside, starts the new version on an empty directory, restores the dump, and verifies the whole app, rolling everything back on any failure. The old data directory stays beside the new one (named like `postgres.postgres16-202612201305`) and is removed after 14 days. Immich, MongoDB and apps without a declared database are still refused. Postgres 18 and newer is given an explicit `PGDATA` where the app mounts `/var/lib/postgresql/data`.
- Fixed: an Everything app (Sudoku, Solitaire, Tasks and the rest) published by path on the public dashboard name sent people back to its `.lan` name after Authentik sign-in, so it never loaded. The app now builds its origin and sign-in return on the address you are on: the public name once published, else its `.local` name. On an existing appliance, apply each Everything app's sign-in again (`homesteadctl apps sign-in plan <app>`, then `apply`).
- Fixed: an update could move a database (such as Authentik's Postgres) to a new major version, which the old data cannot be read by, and take the app down without rolling back. Updates now keep Postgres, MariaDB, MySQL and MongoDB services on their running major version unless the plan includes a database upgrade (below), and after an update wait until every service in the app is running and healthy and stays so for 30 seconds before calling it done; otherwise the update rolls back.

## 0.0.10

- Fix: the install wizard now offers Verify and build for the Everything apps (such as Sudoku and Solitaire), whose images are built on the appliance from the source shipped with Homestead. Before, it went straight to install and the install was refused because the image was not built. A failed Everything build no longer points at craft signing keys.
- Security: every app Homestead installs now runs with all Linux capabilities dropped (`cap_drop: [ALL]`) and gets back only the few its image needs, such as `CHOWN` and `SETUID` to start as root and drop to its own user. The Caddy, Headscale and AdGuard stacks do the same. Existing apps pick this up the next time Homestead re-renders them (install, configure or update); check each app still starts and works, using the list in `docs/slices/S557-capability-drop.md`.
- Security: taking Gitea away from a person on the People page, disabling them or removing them now blocks their sign-in inside Gitea too, so a Gitea password they set earlier stops working. Their account and repositories stay, and granting Gitea again or enabling them turns sign-in back on. If Gitea cannot be reached, the change still applies and you are told; Homestead retries every ten minutes and Doctor warns if Gitea does not match People.
- Security: every app image Homestead installs is now pinned by digest (`name:tag@sha256:...`), so a registry retag or a compromised publisher account cannot change what a new install or re-render pulls. A proposed update shows the digest it will install, in the dashboard and in `homesteadctl updates list`, and is refused with the reason when the registry cannot be asked. Installed apps move to the pinned reference on their next update or re-render; the compose file still works with plain `docker compose`.
- Security: the audit log is now tamper-evident. Every entry is chained to the one before it, so an edited or deleted entry shows up; check it with `homesteadctl audit verify`, the Check integrity button on the Audit page, or Doctor. Each night with backups on, Homestead also copies the new entries to your backup storage (`audit/audit-<first>-<last>.jsonl.age`, encrypted like your backups), so a rewrite of the whole log shows up against the last copy. Existing entries are chained on first start; that proves nothing about edits made before it. The copies are for comparison only: nothing restores the log from them.
- Security: stored secrets are now bound to their name, so a database writer can no longer copy one secret's ciphertext over another and have it open. Homestead re-seals existing secrets once on the next start; a failure stops the daemon from starting. Going back to an older release after this start cannot read the re-sealed secrets, so a downgrade needs the pre-upgrade backup.
- Security: an app whose Authentik sign-in was set up before access groups (open to every Authentik user) is now flagged on its card on the Apps admin page and in Doctor, each with a Re-plan sign-in button or link that opens the usual plan, preview and approve step. Nothing changes until you approve.
- Security: every app container and the Caddy, Headscale and AdGuard containers now start with `no-new-privileges`, so a compromised container cannot gain privileges through a setuid program. Existing installs pick it up the next time Homestead rewrites the app (install, configure or update).
- Security: removed the unused Dockge stack writer and deploy plan, which would have published Dockge on every interface with the Docker socket and a first-visitor login. The Advanced page still links to a Dockge you run yourself.
- Security: a password or recovery link shown once on the People page is now withheld if the audit record of showing it cannot be written; the new credential is already set, so you reset the password again.
- Security: a password reset through the recovery socket (`homesteadctl admin recover`) is now written to the audit log as `admin.recover`, whether it succeeds or fails.
- Security: adding or removing a backup recipient, applying the firewall, setting up or removing a tunnel, applying or rolling back a platform update, and changing craft or platform trust keys now ask for your local password again when you signed in with Authentik (on the public dashboard name, a fresh Authentik sign-in instead), so a stolen dashboard session can no longer add a key that reads your backups or one that approves attacker software.
- Security: linking your Authentik account no longer links whoever opens the link address first; Homestead now shows the account Authentik returned by name and you confirm or discard it in the dashboard or with `homesteadctl sso link confirm` or `discard`.
- Security: disabling a person (or releasing an adopted one) now also ends the Authentik sign-ins and app tokens they already hold, so they cannot keep using apps or mint new tokens; if some cannot be ended, the owner is told and the audit log records it. An app's own session cookie can still last until it expires.
- Fixed: restoring a backup of an app with a SQLite database (Notes, Tasks, Gitea and the rest) now puts back the database from its consistent snapshot and removes the leftover journal and WAL files, instead of the copy of the live file, which could be half-written.
- Fixed: when an app move fails after the app was stopped, Homestead now puts the app's files back and starts it again on its old settings, and the error says whether the app is running or stopped; a failed craft files link step now also says sign-in was not updated.
- Security: backups now refuse to follow a symlink swapped in while a file is being archived, so an app container can no longer make the backup copy a host file such as `/etc/shadow`; mDNS answers now clamp over-long name labels.
- Fixed: a certificate authority answering with a huge Retry-After delay no longer makes renewal ignore it; the delay is now capped at 7 days instead of overflowing.
- Security: Homestead now builds with Go 1.26.12 and golang.org/x/net 0.64.0, fixing 18 Go standard library advisories the code reached (net/http, crypto/tls, crypto/x509, html/template and others) and 7 x/net advisories it did not, including in the Everything bridge image. Release and CI builds take the Go version from `go.mod`, and CI now fails on known reachable vulnerabilities and runs every night.
- Fixed: the certificate tests no longer fail once the calendar passes their test certificates' expiry; certificate placement now checks expiry with the same clock that issued the certificate.

## 0.0.9

- The Craft apps page now shows its apps as the same cards as the catalog, with Open (or Add an address) on each card and a link to the app page.
- The catalog now shows which apps have an update ready: an Updates segment next to Installed, an Update ready pill on the app card and an Update ready fact with a link to Updates on the app page, all from the last update check (nothing is checked until the Updates page runs one); `homesteadctl apps list` marks them too.
- Installing an app now gives every person No access by default (the owner always has full access); you can grant roles in the install step or later on People, and Install is no longer blocked until each person is chosen.
- Installing an app is now one short "Get" step at the same address: the few choices that matter (where to keep files, who can use it, sign-in with Authentik, publishing to the internet), a one-line summary and an Install button, with the full plan under "Review everything that will change" and the old step-by-step flow behind "Advanced options".
- Every catalog app now has its own page with a hero, facts and Overview, Access, Settings, Secrets and Advanced tabs; the catalog cards link to it and the old inline Manage panel is gone.
- The admin Catalog now browses like an app store: search, an Installed filter, category chips (Craft office, Media, System and more), a Collections shelf for the curated bundles and a grid of app cards with Get or Manage. Solitaire and Sudoku are filed under Games, and the craft apps under Craft office.

## 0.0.8

- Homestead now shows and links the `.local` names (`homestead.local`, `<app>.local`) everywhere, because they work on your network with no router setup. The `.lan` names are still served as an optional alias, listed on the Names page with the resolver that needs router DNS.

## 0.0.7

- Installing a craft app with public publishing now sets up its Authentik
  sign-in with the publish, so its public address works right after the
  install instead of answering 404. When sign-in cannot be set up at install,
  the setup shows the sign-in step as skipped, says the app answers 404 on
  the internet until sign-in is on, and names the fix.

## 0.0.6

This is the first published release since 0.0.3, so it also carries the
0.0.4 and 0.0.5 changes listed below.

- BookStack's first start waits for the image's own database setup to finish
  before Homestead checks or repairs anything, so a slow host no longer fails
  the install.
- The install pull step skips images that are already on the host, so craft
  apps (PhotoCraft, WordCraft, PDFCraft) install again. A craft image that
  was never built gets a clear "build it first" error.
- An app's publish plan approved at install matches the plan after install,
  so craft apps no longer stop at "The plan changed since it was approved".
  When a plan does change, the refusal names which part changed.

## 0.0.5

- App installs pull images as their own step and retry when a registry
  throttles (for example the ghcr.io rate limit), with a short error.
- BookStack waits for its database to be healthy and runs missing
  migrations once, so a slow first start no longer leaves it broken.
- Published path apps keep API and sync paths on the local names, so the
  Nextcloud files link for craft apps and LAN sync clients keep working.
- The Cloudflare token check names missing permissions, accepts
  account-owned tokens, and runs before a tunnel plan can be approved.
- An approved app publish is no longer invalidated when another app
  publishes first; real conflicts say what changed.

## 0.0.4

- Give apps the host GPU (ADR-064). NVIDIA works through the Docker
  `nvidia` runtime, and AMD and Intel through their render nodes.
  Generated stacks stay plain Compose.
- Jellyfin transcodes on the GPU from first start.
- Immich transcodes video on the GPU and runs machine learning on the
  CUDA, ROCm, or OpenVINO image for the host's vendor. Updates keep that
  variant.
- An explicit GPU switch at install: `homesteadctl apps plan|install --gpu
  auto|on|off`, or "Use the host GPU" in the install wizard. The plan
  shows what is granted before approval.

## 0.0.3

- Update Debian-managed Homestead installations through the CLI or dashboard
  using signed packages, an owner-approved APT preview, and a privileged
  package transaction. The daemon verifies health after restarting and records
  the operation durably.
- Keep source-managed binary updates available and preserve the owner’s
  existing configuration and state during package upgrades.

## 0.0.2

- Apply the supplied Fieldwork supporting identity to the dashboard shell and
  navigation, retaining the existing Homestead corn mark and dashboard theme
  tokens.
- Add monochrome catalog illustrations for package IDs present in the current
  catalog: Nextcloud, Immich, Jellyfin, Paperless-ngx, and Vaultwarden. Other
  packages keep their existing bundled icons.
- Build local Debian packages with the updated dashboard assets for amd64 and
  arm64. No API, CLI, application lifecycle, or network behavior changes.

## 0.0.1

First release. Homestead is a private-cloud appliance you own: a native Go
daemon managed by systemd, a CLI (`homesteadctl`) and an Angular dashboard
that configure the same things through the same API.

- Claim and setup wizard: the first owner claims the appliance, then a guided
  setup covers the host, storage, firewall, networking and domain.
- Curated first-party catalog on Docker Compose: Nextcloud, Immich, Jellyfin,
  Authentik and the craft apps. Compose stays usable without Homestead.
- App sign-in with Authentik, including the Jellyfin SSO plugin, and the
  dashboard's own Authentik sign-in.
- People and groups: apps are closed by default; owners grant access and
  app-admin rights from the People page or the CLI.
- Apps are served under `/apps/<name>/` on the appliance, and on public names
  once exposed.
- Cloudflare tunnel setup with a planned, previewed and audited public
  exposure, the public dashboard behind Authentik, and a Let's Encrypt
  certificate.
- Backups (nightly), and update checks. Platform releases are verified
  against a minisign signature and a rollback counter before they can be
  applied.
- Doctor: every check plus live probes, with guidance for fixing problems.
- Bootstrap and recovery scripts, systemd install and a factory reset for
  preparing a unit for a customer.

### Known limits

- The release is unsigned until the owner signs `SHA256SUMS` offline with
  minisign and publishes `SHA256SUMS.minisig`.
- The embedded HAI release key is a labelled placeholder (Doctor warns about
  it). Import your own key with `homesteadctl updates trust add` meanwhile.
- Single appliance only: no clustering or fleet management.
- Mounted storage only: no formatting or partitioning.
- Catalog is first-party only; releases are not fetched automatically.
- Binaries are for linux amd64 and arm64.
