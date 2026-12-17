# Threat Model

Written in S539 (2026-12-17) against `main` at S538 (451aeb4). It describes
what Homestead defends, against whom, where, and what is left over. Every
control below cites a code path or an ADR. A claim marked "per ADR-xxx, not
verified in code" was read in the ADR but not traced to code in S539. A gap
marked **found in S539** is new to `docs/BACKLOG.md`; it carries its evidence.
This page does not replace the ADRs: where it and an ADR disagree, the ADR
wins and this page is wrong.

## 1. Scope and assumptions

**In scope.** One appliance: the root `homestead-server` daemon
(`systemd/homestead-server.service`, `User=root`), `homesteadctl`, the
embedded Angular dashboard, the privileged apply unit
(`systemd/homestead-apply.service`, ADR-027), the Caddy edge, Authentik and
the first-party catalog apps, the craft and Everything bridge apps, backups,
signed releases, and the Cloudflare tunnel (ADR-017, ADR-037).

**Assumptions (from the docs, not invented).**

- Single appliance, owner-administered (ADR-012, `docs/PROJECT.md`). The owner
  holds root on the host; root on the host is outside the model (see
  non-goals).
- The LAN is **not** trusted as an identity boundary. ADR-020 states that
  "network-only protection ... is not an identity boundary": the TCP listener
  is deny-by-default and needs an operator session. The LAN is trusted only to
  the extent that local names, mDNS and internal-CA TLS are convenience, not
  authentication (ADR-006, ADR-030, ADR-035).
- The daemon listens on `127.0.0.1:8080` only (`systemd/homestead-server.service`
  `ExecStart`); everything else reaches it through the edge via unix sockets
  (ADR-032, ADR-035).
- Management is local/overlay by default. The only public management path is
  the dashboard through the tunnel, behind Authentik, planned and approved
  (ADR-037 section 4, `AGENTS.md`).
- Docker access is root-equivalent and the daemon uses it (see 4.6). Homestead
  does not claim to contain a malicious owner or a malicious root process.
- Owner-supplied artifacts (release files, craft upstream files) are
  untrusted until verified (ADR-025, ADR-028).
- The first-party catalog ships inside the signed platform package
  (ADR-063, ADR-014); there is no separate catalog signature and no
  third-party catalog in v1.

**Non-goals (v1).** Fleet or cluster security; defending against root on the
host; defending against physical access or a stolen unencrypted disk (no disk
encryption is managed; mounted storage only, ADR-013); defending Authentik or
upstream apps against their own bugs beyond the fences listed here;
multi-tenant isolation between invited people beyond what each app provides
(apps are not mutually hostile sandboxes); hiding the existence of the
appliance from the LAN (mDNS announces it, ADR-039); hosted HAI services
(there are none, `docs/PROJECT.md` ownership rule).

## 2. Assets

| Asset | Where it lives | Why it matters |
|---|---|---|
| Owner password hash, sessions | SQLite `identities`, sessions table (`internal/auth/auth.go`: bcrypt hash, sessions stored as SHA-256 of the token) | Owner session is near-full control of the appliance (4.1, 4.2) |
| Secret store and key | AES-GCM rows in SQLite; keys in `secret.key.v<N>` under `/var/lib/homestead`, mode 0600 (`internal/secret/secret.go`, `keys.go`; ADR-021) | Cloudflare token, Authentik API token, OIDC client secrets, app DB passwords, backup identity |
| Materialised secret files | `<stack>/secrets/*`, mode 0600 (ADR-021, S266) | Plaintext on disk by design |
| App data | Bind mounts under assigned mounted storage (`docs/ARCHITECTURE.md` "Application data") | The owner's files, photos, passwords (Vaultwarden), documents |
| Backups and recovery identity | Age files on mounted storage; identity is `sys_backup_identity` (ADR-022) | Backups hold everything above in encrypted form; the identity decrypts them |
| Cloudflare / DNS tokens | Secret store `dns_cloudflare_api_token` (ADR-037 section 2) | Zone DNS edit and Tunnel edit: can redirect every public name |
| Authentik admin and API token | Authentik DB; API token sealed in the secret store (ADR-033) | Authentik is the root of trust for sign-in (ADR-059 section 2) |
| TLS keys | Internal CA key sealed (ADR-030); leaf and ACME keys 0600 (`internal/cert/issuance.go`) | Impersonation of local and public names |
| Trust roots | Embedded HAI minisign key plus owner-added keys (ADR-025); craft trust keys (ADR-028) | Decide what code the apply unit installs |
| Audit log | Append-only SQLite table (`internal/audit/audit.go`) | The only record of who did what; hash-chained and copied nightly to backup storage (S554, 4.12) |
| Claim token | Root-only file, `claim.DefaultTokenPath` (`cmd/homestead-server/main.go`) | First administrator on an unclaimed appliance |

## 3. Actors

| Actor | Capability assumed | Trusted? |
|---|---|---|
| Owner | Local password, optionally the linked Authentik account (ADR-033); root on the host | Fully |
| Invited person | An Authentik user Homestead created, in `homestead-<app>-users` groups; may hold a Homestead "person" session (ADR-043, ADR-050) | Partly: can use granted apps, owner-only routes refused |
| LAN guest or device | Can reach the edge, the TCP port is loopback-only, can sniff or spoof LAN names | No |
| Internet attacker | Can reach public names served through the tunnel (Cloudflare edge to `cloudflared` to Caddy) | No |
| Compromised app container | Runs as the image's user inside Docker, on the app network and possibly the `homestead-edge` network; holds that app's secrets | No |
| Malicious upload or craft document | Content opened in a craft app or fetched by the Everything `net.fetch` | No |
| Compromised upstream image or registry | Can change what a pinned tag resolves to | Yes since S555: installs pull by digest (a compromised publisher can still ship a bad new release the owner approves) |
| Compromised CA or DNS provider answers | Can answer ACME dns-01 and Cloudflare API calls wrongly | No |
| Local unprivileged host user | Shell on the host without root | No |

## 4. Trust boundaries and entry points

Each subsection lists what crosses, the controls, STRIDE threats, and
residual risk. S, T, R, I, D, E are Spoofing, Tampering, Repudiation,
Information disclosure, Denial of service, Elevation of privilege.

### 4.1 LAN to dashboard and API

**Crosses.** Browser or CLI to the daemon, either on the TCP listener
(`127.0.0.1:8080`, loopback only) or, from the LAN, through Caddy and the
dashboard unix socket `/run/homestead-dashboard/dashboard.sock`
(`internal/server/dashsocket.go`, directory 0750, socket 0660, group
`homestead-dashboard`).

**Controls (verified).**

- Deny-by-default session boundary: `internal/server/boundary.go` `check`
  classifies every route (`Classify`), refuses an unclassified route (403),
  refuses everything but the claim window before claim, and returns 401 without
  a valid session. A test enumerates routes (ADR-020, `TestEveryRegisteredRouteIsClassified`).
- Cookie sessions are HttpOnly with CSRF: mutating cookie requests need the
  per-session `X-CSRF-Token`, compared against a SHA-256 in constant time
  (`boundary.go` lines near 575; `internal/auth/auth.go` `CSRFMatches`).
  Bearer requests are exempt because browsers do not send them ambiently.
- Session lifetime 12 h idle / 7 d absolute (`auth.IdleTTL`, `auth.AbsoluteTTL`).
  Revoked on logout, password change and recovery (`auth.go`, `recover.go`).
- Passwords are bcrypt (`auth.go`), with login lockout: five failures in ten
  minutes lock for 15 minutes, applied to unknown usernames too so lockout is
  not an account oracle (`auth.go` constants `LoginLockout` and comments).
- The dashboard socket front wrapper requires exactly one non-loopback
  `X-Forwarded-For`, checks `Host` (421) and `Origin`, and is the only place
  the forwarded address is read (`dashsocket.go` `forwardedClient`, around
  lines 160 to 215). The TCP listener never reads it (ADR-035).
- Request bodies via `decodeBody` are capped at 128 KiB (`internal/server/httpx/httpx.go`
  `MaxJSONBody`).
- A route outside the person allowlist is "owner only" for person sessions
  (`boundary.go` `personRoutes`, `ErrorCodeOwnerOnly`).
- Unauthenticated requests are audited, rate limited and aggregated, without
  tokens (`boundary.go` `reportFrom`, `flush`).

**STRIDE.**

| | Threat | Mitigation | Residual |
|---|---|---|---|
| S | Guess owner password | bcrypt, lockout (5 per 10 min), CSRF-bound cookies | Lockout is per username and an attacker on the LAN can lock the owner out for 15 min; the owner can use the recovery socket (4.4) |
| S | Forge `X-Forwarded-For` to dodge rate limits or audit | Read only on the dashboard socket and only exactly one non-loopback value; TCP listener ignores it | Anyone who can write to the socket (group `homestead-dashboard`, root) can set it |
| T | CSRF on a cookie session | `SameSite=Strict` plus CSRF header (ADR-020) | None known |
| R | Owner denies an action | Audit entries with actor and method | See 4.12; recovery is audited as `admin.recover` (S548) |
| I | Session theft over plain HTTP | `Secure` whenever the request arrived over TLS (ADR-020); `__Host-` cookie names on the public origin (`internal/server/auth.go` lines 239 to 300) | A LAN visitor using an http origin, if one is ever offered, sends cookies in clear. Local names use internal-CA TLS (ADR-030), so the owner must trust that CA on devices |
| D | Flood the API | Body cap; per-route rate limits exist for sensitive routes (identity export, 5 per hour, `docs/ARCHITECTURE.md`) | No global request rate limit was verified; Go `ReadHeaderTimeout` is set (`server.go`) but a LAN flood is only mitigated by the host |
| E | Reach an admin route as a person | Person allowlist; every step-up route refused for persons (`boundary.go`) | None known |

### 4.2 Internet to tunnel to public names and the public dashboard

**Crosses.** Public HTTPS to Cloudflare, over the tunnel to `cloudflared`, to
the edge loopback entry `127.0.0.1:8480`, to Caddy, then to apps, Authentik
(`auth.<domain>` or `/apps/auth/`), or the dashboard (ADR-037, ADR-044, ADR-061).

**Controls.**

- Public exposure is planned, digest-bound and audited: `POST /api/v1/tunnel/plan`
  then `tunnel/setup` with the plan digest; the daemon re-plans and refuses
  with 409 on change (ADR-037 section 3; routes in `boundary.go` lines
  252 to 254). Teardown deletes only records Homestead created (ADR-037, ADR-038).
- On a public dashboard name only Authentik sign-in may create a session.
  `publicHostRefused` in `internal/server/dashsocket.go` refuses claim,
  admin setup and password change, recovery, password login, wizards, and
  SSO link and unlink, and refuses any request carrying the local password
  header (`ReauthHeader`).
- Step-up on the public name: the step-up routes that are not People routes
  answer 403 `local-only` (`boundary.go` `check`, `publicStepUpRoutes`); the
  People routes need a fresh Authentik sign-in within five minutes, checked
  against the linked `(issuer, sub)` and a mandatory `auth_time`
  (`internal/sso/manager.go` `Callback` step-up branch; ADR-049).
- The SSO callback uses PKCE, state and nonce, a stored client secret, and
  validates the ID token: RS256 or ES256 only (none and HMAC refused), exact
  `iss`, `aud`, nonce, and `exp`/`iat`/`nbf` with two minutes skew
  (`internal/sso/oidc.go` `Verify`, ADR-033). The login and step-up states are
  bound to the browser by a state cookie compared in constant time
  (`manager.go` `Callback`).
- Only the owner `(issuer, sub)` pair signs in to the dashboard; no
  auto-provisioning, no claims-based mapping (ADR-033). The dashboard
  application is also group-bound to `homestead-owner` (ADR-043).
- Apps on the shared origin never receive Homestead's own cookies: Caddy
  strips `homestead_session`, `homestead_csrf`, their `__Host-` forms and
  Authentik's cookies from requests to app paths
  (`internal/docker/routes.go` `sharedOriginHeaders`, `ReservedCookieNames`,
  ADR-044, ADR-061).
- Forward-auth gating (4.2a below) for apps that have no OIDC of their own.
- The local password is never accepted on a public name (`refusedOnPublicHost`).

**4.2a Forward-auth gate (ADR-055, ADR-062).** The edge strips every
client-supplied `X-Authentik-*`, `Remote-User` and `X-Forwarded-User`
header first, then asks the Authentik embedded outpost, then checks the
returned groups against the app's groups with an exact, anchored match, failing
closed on a missing header (ADR-062 section 2; header strip rendered in
`internal/docker/routes.go` and asserted in `internal/docker/gatepath_test.go`;
group-match regex and rendering in `internal/docker/` and `internal/server/gateblock.go`,
per ADR-062 text, the regex form not re-derived in S539). Gated apps that
cannot be reached through the edge from other containers are protected by the
`inet homestead_gate` nftables table (ADR-008 clarification, S421).

**STRIDE.**

| | Threat | Mitigation | Residual |
|---|---|---|---|
| S | Attacker signs in to Authentik as someone else | Authentik policy and MFA (owner-set); `(issuer, sub)` mapping | Authentik is the trust root (ADR-059). A compromised Authentik compromises the dashboard sign-in |
| S | Forge identity headers to a gated app | Header strip first, outpost sets headers (ADR-062) | Another container on the same Docker network can reach an auth-off app directly (G-9) |
| T | Replay or swap the tunnel plan | Digest-bound approval; re-plan on approval (ADR-037) | None known |
| R | Public action not attributable | Audit entries name actor and method (`boundary.go` `publicStepUp` writes `session.step-up.authorised`) | Public names pass through Cloudflare; the client address is Cloudflare-sourced |
| I | Cloudflare sees traffic | Accepted in ADR-017; back channel (token, userinfo) stays on the box (ADR-047) | Cloudflare terminates TLS for public names and can read and modify traffic. Explicit owner choice |
| D | Flood public names | Cloudflare proxy; owner-chosen exposure only | No origin-side rate limit was verified for apps |
| E | Public owner session performs a non-step-up admin action | Step-up list covers SSO plan/approve/apply, rekey, config import, identity export/rotate, secret reveal, People, backup recipients, firewall apply, tunnel setup/teardown, platform update apply/rollback, craft and platform trust keys (`stepUpRoutes`) | Backup recipients, firewall apply, tunnel setup and teardown, platform update apply and rollback, and craft and platform trust keys are step-up too (S547, G-4) |
| E | Disabled person keeps access | Homestead person sessions are revoked (`internal/server/people.go` `EndSessions`, `internal/auth/auth.go` `RevokePersonSessions`) | **P1-2**: Authentik's own sessions of the person are not ended, so they can keep signing in to apps until those sessions expire |

### 4.3 Person sessions versus owner sessions

**Crosses.** A person signed in through Authentik gets a Homestead session with
`Role = person` (ADR-050). It must see only its own apps page.

**Controls (verified).** `boundary.go` `check` allows a person only the routes
in `personRoutes` (`/api/v1/me`, `/api/v1/me/apps`, `/guide/`,
`DELETE /api/v1/sessions`) and refuses every step-up route for persons. New
routes are owner-only by default; a test enumerates routes (ADR-050 section 2).
App access is closed by default through Authentik group bindings and, for
forward-auth apps, the edge group check (ADR-043, ADR-062). Homestead only
edits groups with its own `homestead-` prefix (ADR-043 section 1, per ADR,
not verified in code).

**Residual.** Per-person "none" in Gitea is enforced since S556: Homestead sets
Gitea's `prohibit_login` on the person's account (retried, and checked by
Doctor). Sign-in made before S314 is open to every
Authentik user until the owner re-plans (BACKLOG close call, S314).
**P1-2** (disable leaves Authentik sessions) applies here. Apps are
not isolated from each other by a person's group: a person who is an app
admin owns that app's data.

### 4.4 Recovery unix socket

**Crosses.** Local root to `POST /api/v1/admins/recover`: reset the owner
password without a session or claim state.

**Controls (verified).** The route is registered on `socketMux` only
(`internal/server/recover.go`) and is not on the TCP mux or the dashboard or
craft sockets. The socket is created and `chmod 0600` (`internal/server/server.go`
`RunUnix`, line ~195); it is the only root-only socket
(`/run/homestead`, `RuntimeDirectory` in the unit). `Recover` revokes all of
the identity's sessions and clears lockout (`internal/auth/recover.go`). The
public dashboard host also refuses the route if it were ever reached
(`publicHostRefused`).

**STRIDE and residual.**

| | Threat | Mitigation | Residual |
|---|---|---|---|
| S/E | Non-root user uses the socket | File mode 0600 root | A root process, or a process given the socket via a bind mount, resets the owner password. Equivalent to root already |
| R | Recovery leaves no trace | `admin.recover` audit entry for every attempt that names an administrator, success or failure (S548) | **Closed by S548 (G-2).** A failed audit write is logged and does not block the break-glass reset |
| E | Brief window at socket creation | `os.Chmod(socketPath, 0o600)` after `net.Listen` (`server.go` lines 191 to 195); parent dir `/run/homestead` is `RuntimeDirectory` (0755 default) | A socket created under the process umask is connectable by others only if the umask grants write; a narrow window, residual low |

### 4.5 Claim (first administrator)

**Controls (verified).** Pre-claim, only health, version, identity, claim, admin
setup and claim-window wizard routes are reachable (`boundary.go` `check`,
ADR-020 as amended). The claim token is 30 minutes (`internal/claim/claim.go`
`TokenTTL`), single use, stored as a SHA-256 and compared in constant time,
and kept in a root-only file, not printed (`cmd/homestead-server/main.go`
`startClaimToken`; the log line tells the owner to run `sudo homesteadctl
claim token`). Claim and setup are refused on a public host (`publicHostRefused`).

**Residual.** Whoever has root or the token on a freshly installed, unclaimed
appliance can claim it; an attacker on the LAN who obtains the token first
wins the race. The window is bounded by the token TTL and by physical access
to the console in the normal flow.

### 4.6 Daemon to Docker engine (root equivalence)

**Crosses.** The daemon drives Docker and Compose as root
(`internal/docker/health.go` `DefaultSocketPath`).

**Controls.**

- The browser never reaches Docker; the daemon owns host mutation
  (`docs/ARCHITECTURE.md` Control boundary).
- Catalog Compose is generated from a structured schema. The rendered
  `composeService` has no fields for `privileged`, `cap_add`, `pid`,
  `network_mode`, `security_opt`, or arbitrary bind mounts; only devices and
  group_add for declared GPU paths and the volumes declared by the manifest
  (`internal/catalog/compose.go` lines 232 to 257). Images must pin a non-`latest`
  tag (`internal/catalog/schema.go` line ~233).
- The daemon unit is hardened: `NoNewPrivileges`, `ProtectSystem=strict`,
  `ProtectHome`, `PrivateTmp`, with write access limited to listed paths
  (`systemd/homestead-server.service`). It runs as root, so these limit
  daemon-side bugs, not Docker.
- Platform binary replacement happens in a separate unit with its own
  re-verification (ADR-027, `systemd/homestead-apply.service`).

**Threats.**

- E: any daemon RCE is host root, via Docker or directly (`User=root`). The
  mitigation is the boundary in 4.1, the fixed argument forms used for external
  commands, and the apply-unit split. Residual: high impact, low likelihood.
- E: Homestead no longer writes or deploys a Dockge stack. **Closed by S550
  (G-6):** the unused stack writer and deploy plan, which published 5001 on
  all interfaces with the Docker socket and a first-visitor login, were
  deleted. What is left is the Advanced page link: it assesses a Dockge the
  owner runs themselves, using the local-only route policy (S211).
- T: no container hardening defaults. **Found in S539 (G-7). Closed by S551
  and S557** (read-only root and user mapping not done). Every catalog service
  and the Caddy, Headscale and AdGuard stacks render
  `security_opt: no-new-privileges:true`, so a compromised app container cannot
  gain privileges through a setuid binary, and `cap_drop: [ALL]` plus a
  per-service `cap_add` list declared in the manifest, so it holds only the
  capabilities its image needs. It still runs with a writable root and the
  image's user.

### 4.7 App containers, the edge network, and the daemon

**Crosses.** Apps on per-package networks plus the shared `homestead-edge`
network (`internal/catalog/networks.go`, ADR-045); Caddy in a container; the
daemon reached only by unix sockets mounted into Caddy (ADR-032, ADR-035).

**Controls.**

- The daemon listens on loopback only, which is not reachable from the
  `homestead-edge` bridge; the edge reaches it only through the two unix
  sockets in their own directories so the recovery socket is never mounted
  (ADR-032, ADR-035, `systemd/homestead-server.service` `RuntimeDirectory`).
- Craft and dashboard sockets are 0660, group-limited, and serve fixed mux
  routes (`internal/server/craftfiles.go` lines 355 to 377,
  `dashsocket.go` lines 240 to 262).
- Secrets reach containers as 0600 files, never environment, YAML, drift,
  logs or audit (ADR-021, `docs/ARCHITECTURE.md`; manifest-declared via
  `internal/catalog/secrets.go`).
- App-secret reveal is step-up, and the value is withheld if the audit write
  fails (`internal/server/appsecrets.go` lines 247 to 254). The P2 backlog
  entry that says the reveal audit is not fail-closed concerns the People
  password reveal (S317); the app-secret path is fail-closed in code.
- gate firewall: `inet homestead_gate` drops other users and routed hosts from
  gated app ports (ADR-008 clarification).

**Threats and residual.**

- E, I: a compromised app container reaches other containers on any network it
  shares, notably an auth-off app on the same network
  (`docs/DEFERRED.md` S421: "Other containers sharing a network with an
  auth-off app can still reach its port"). The real fix, an app-only network,
  is not built (G-9).
- E: the firewall gate rules are applied by reconcile, not persisted across a
  reboot; between boot and the first pass an auth-off app is unprotected
  (`docs/DEFERRED.md` S421, BACKLOG close call; the owner accepted this).
- I: an app container holds its own admin and database credentials; breach of
  one app discloses that app's data only. The container cannot reach the
  Homestead secret store (sealed, root-only files).

### 4.8 Craft apps and the Everything bridge, and the file proxy

**Crosses.** Static craft apps (ADR-028) and bridge apps (ADR-053, ADR-058) that
store user data and call out: craft to Nextcloud over the file proxy; Everything
apps to the net fence.

**Controls (verified).**

- Craft images are built locally from a signed manifest (separate craft
  trust-key class), an upstream artifact digest, and a shipped build-context
  digest; the archive is scanned before any extraction and refuses absolute
  paths, `..`, backslashes, non-regular entries and expansion above
  1 GiB (`internal/craft/safety.go` `unsafeEntry`, `scanArchive`,
  `DefaultMaxExpanded`; `internal/craft/pipeline.go`; ADR-028). The craft
  manifest has a rollback counter per app (ADR-025).
- The craft file proxy is served only on its own unix socket, behind a craft
  scoped cookie bound to the operator session (`internal/craftfiles/handler.go`
  `CookieName`, `CookiePath`), and refuses traversal, NUL and backslash
  (`internal/craftfiles/path.go` `CleanRel`). The TCP listener returns 403 for
  craft-session routes (`boundary.go` `ClassCraftSession`).
- The Everything net fence classifies addresses, pins the dialer to the
  checked address, limits redirects to 5, and never sets
  `InsecureSkipVerify` (`internal/everything/netfence.go` `fenceMaxRedirects`,
  `cfg.InsecureSkipVerify = false`).
- The Everything bridge authenticates by its own OIDC session with an opaque
  hashed cookie, per-session CSRF token, subject from `sub`, secret from a
  `*_FILE` (ADR-053 amendment); sharing and ICS feeds are patched out at
  build (ADR-053, not verified in code in S539).

**STRIDE.**

| | Threat | Mitigation | Residual |
|---|---|---|---|
| T | Malicious archive writes outside the build root | `scanArchive` first, then extract | A zip or tar parser bug; the parser is fuzzed (`internal/craft/fuzz_test.go`, S535) |
| T | Tampered upstream craft artifact | Signed manifest plus digest | Compromise of the craft signing key (offline, `docs/architecture/CRAFT_SIGNING_RUNBOOK.md`) |
| I | Craft document exfiltrates through app code | Craft apps are static, served under a strict header table (`docs/architecture/CRAFT_HEADER_TABLE.md`, `scripts/craft-header-check.sh`) | JavaScript in a craft app can act as the signed-in user on its origin; shared origin means cookie isolation relies on path scoping (ADR-044 accepted this) |
| E | SSRF through `net.fetch` | Address fence, pinned dialer | Per ADR-058; not re-verified end to end in S539 |
| E | Bridge live SQLite copied during backup | Not mitigated | **P1-4**: Everything backups copy live SQLite files; a restore can be inconsistent (an integrity, not a confidentiality, risk) |

### 4.9 Catalog and release update path

**Crosses.** Owner-supplied `.deb` or binaries, checksums and signature files;
images pulled from public registries.

**Controls (verified).**

- Release verification: minisign non-prehashed Ed25519 over the checksums
  file, key looked up among trusted keys, signature check before the checksums
  are parsed, artifact SHA-256 compared, rollback counter enforced, equal
  counter with different version refused (`internal/release/verify.go` `Verify`,
  ADR-025). There is no override for a bad signature; only the rollback check
  has `AllowOlder`.
- The apply unit re-verifies independently, keeps the previous binary, and has
  no network input (ADR-027, `systemd/homestead-apply.service`; independent
  re-verification per ADR, not re-traced in S539). Debian package mode
  regenerates and matches the approved APT plan digest (ADR-063).
- The embedded HAI key is set by `-ldflags -X` for release builds
  (ADR-025 amendment S493); owners can add and remove keys by configuration.
- Catalog manifests ship in the signed package and are loaded from
  `/usr/local/share/homestead/catalog`; the schema refuses `latest` tags
  (`internal/catalog/schema.go`). There is no separate catalog signature, so
  catalog trust equals platform-package trust.
- Image trust: publisher classes and a "community needs justification" policy
  (ADR-056).

**Threats and residual.**

| | Threat | Mitigation | Residual |
|---|---|---|---|
| S/T | Compromised HAI signing key | Owners can replace trust by configuration (ADR-025) | The key is offline; if leaked, all owners who kept the default key must act |
| T | Registry or tag rewrite changes an image | Pinned non-`latest` tag; digest recorded in the slice (ADR-056 section 2) | Digest pin in the manifest since S555 (ADR-068), refused when absent; the update plan resolves and shows a new tag's digest (G-5 closed) |
| T | Owner adds a malicious trust key | Add is audited (per ADR-025) | A session able to add a platform trust key can then verify attacker artifacts. **Closed by S547:** trust key add, replace and remove are step-up |
| D | Rollback to an old release | Counter check (`verify.go`) | Overridable by the owner only, audited |

### 4.10 Backups and restore

**Controls (verified).** Every run is age-encrypted to the appliance
identity plus owner recipients, using native X25519 recipients only
(`internal/backup/encrypt.go`, `recipients.go`; ADR-022). The appliance
identity lives in the secret store under the reserved `sys_` prefix, which
owner and catalog routes cannot write and configuration export omits
(`internal/secret/secret.go` `SystemSecretPrefix`, `IsReserved`). Export and
rotation of the recovery identity are step-up, rate limited (5 per hour),
audited, and fail closed on audit failure (`docs/ARCHITECTURE.md`;
`boundary.go` `stepUpRoutes`). Restore decrypts into a hidden staging directory,
drains the stream, then swaps by rename, so a wrong key or damaged stream
leaves live data untouched; archive names with `..` or absolute paths are
refused (`internal/backup/restore.go` line 143; `restore_safety_test.go`).

| | Threat | Mitigation | Residual |
|---|---|---|---|
| I | Backup disk stolen | Age encryption | Metadata (`backup.json`: package names, counts, timestamps) is plaintext by design (ADR-022) |
| I | Attacker with owner session adds their own recipient | Add and remove are audited | **Found in S539 (G-4), closed by S547:** `POST /api/v1/backups/recipients` was not a step-up route, so a stolen owner session, including the public OIDC one, could add an age key that reads every future backup. Add and remove now need the local password, or a fresh Authentik step-up on the public name |
| I | Rotated or removed key still reads old runs | Documented limit (ADR-022 S492) | Rotation is not revocation |
| T | Losing every identity | Doctor warns until an owner recipient exists or an export is acknowledged (ADR-022) | Owner behaviour |
| T | Live SQLite files inconsistent in backup | Not mitigated | **P1-4** |

### 4.11 Secret storage at rest

**Controls (verified).** AES-256-GCM with a fresh random nonce per seal, key
versioned and in root-only 0600 files, atomic key write (temp, fsync, rename,
fsync dir), re-key as a single transaction with verify before the old key
is deleted (`internal/secret/secret.go` `seal`, `internal/secret/keys.go`
`writeKeyFile`, `rekey.go`, ADR-021). The daemon refuses to start rather than
mint a key over ciphertext (ADR-021). Values are capped at 8192 bytes. Audit
redaction catches known credential shapes (`internal/audit/redact.go`).

**Threats and residual.**

- I: the key sits on the same disk as the database, so a copy of
  `/var/lib/homestead` decrypts every secret. This is accepted by ADR-021
  (no KMS, unattended boot). It relies on disk and backup custody.
- I: materialised secret files are plaintext at 0600 under the stack
  directory (ADR-021).
- T: **closed by S553 (G-8, ADR-066):** every secret is sealed with AAD
  `homestead/secret/v1/<name>`, so a ciphertext copied onto another row no
  longer opens. Rows from older releases are re-sealed on the next start
  (`secrets.aad` records 0 or 1). An attacker with database write could
  swap two rows' ciphertext before this; the swap is now an error.

### 4.12 Audit log integrity

**Controls (verified).** Append-only API with no update or delete path in the
service (`internal/audit/audit.go`, header comment; `rg` finds no
`UPDATE audit` or `DELETE FROM audit` in non-test code). Changes and their
audit record can be written in one transaction (`RecordTx`). Credential
shapes are redacted (`internal/audit/redact.go`). The dashboard renders audit
fields as plain text, not HTML.

**Residual.** The log is tamper-evident since S554 (G-10, ADR-067): each
entry is chained to the one before it with SHA-256, `GET /api/v1/audit/verify`,
`homesteadctl audit verify`, the Audit page and Doctor recompute the chain, and
each scheduled backup night copies the new entries to backup storage so a
rewrite of the whole table shows up against the last copy. Anyone with root can
still edit SQLite and rewrite the chain together between two nightly copies;
the copies are for comparison and nothing restores from them. Failure to write an audit
record does not always stop the action: fail-closed is explicit for identity
export, rotation, app-secret reveal and the People credential reveal (S549:
the value is withheld if the audit cannot be written, and the owner resets
again). The
recovery socket is audited as `admin.recover` (S548).

### 4.13 ACME, DNS, Cloudflare and mDNS

**Controls.** One Cloudflare token with Zone DNS Edit and Tunnel Edit; the
account id is derived and never shown (ADR-037 section 2). The token is
held sealed (ADR-021) and, per ADR, is not used on argv for the connector
(S300 per memory notes and ADR, not re-traced). ACME certificates for public
names come from dns-01 with owner-approved plans (ADR-024, ADR-047). The
internal CA is name-constrained to the owner's local names
(`internal/cert/ca.go` `PermittedDNSDomains`, critical) and its key is sealed
(ADR-030). The public root certificate only is offered for download. The only
`InsecureSkipVerify` in non-test daemon code is the certificate monitor, which
only inspects (`internal/cert/monitor.go` line 90).

**Threats.**

- S/T: a compromised DNS provider or Cloudflare account can point public names
  anywhere, receive dns-01 challenges, and obtain certificates. Mitigation:
  none technical; the token is least-privilege by documentation only.
  Residual: high impact, owner-controlled.
- S: a LAN attacker spoofs `homestead.local` over mDNS (`internal/mdns`).
  Mitigation: TLS from the internal CA, which the owner must trust on each
  device; apps and sessions use `Secure` cookies. Residual: a device that has
  not installed the CA gets a browser warning and can be trained to click
  through.
- I: Authentik sign-in on a published app needs the internet (ADR-047
  consequence).

## 5. Residual risks and known gaps

Ranked by impact times likelihood. P1 items are the four in
`docs/BACKLOG.md` (P1-1 to P1-4); "found in S539" items are new and carry evidence.

| # | Risk | Rank | Source | Evidence or reference |
|---|---|---|---|---|
| P1-1 | **Closed by S545 (ADR-065).** SSO link URL was a bearer credential: the link intent is looked up by `state` and, unlike login and step-up, is not bound to a browser cookie, so whoever completes the URL within ten minutes links their Authentik account as the owner's | Closed | BACKLOG P1 1 (S286), removed in S545 | `internal/sso/manager.go` `Callback`: the state-cookie check covers only `kindLogin` and `kindStepUp`; `CreateLinkIntent` and ADR-033 ("looked up by state, not by the session cookie"). Needs a re-authenticated owner to mint the URL and a victim to open it. Now the callback only stores a pending link that the owner confirms or discards (`ConfirmLink`, `DiscardLink`; ADR-065) |
| P1-2 | **Closed by S544.** Disabling a person left their Authentik sessions; Homestead's own were revoked | High | BACKLOG P1 2 (S317) | Homestead part verified (`internal/server/people.go` `EndSessions`; `internal/people/people.go` calls `endSessions` on the disable, remove and reset paths); the gap is Authentik's sessions |
| P1-3 | **Closed by S542.** A failed app move could leave the app stopped silently | Medium (availability) | BACKLOG P1 3 (S401) | Per BACKLOG, not re-verified in S539 |
| P1-4 | **Closed by S543.** Everything restores ignored the consistent SQLite snapshot | Medium (integrity) | BACKLOG P1 4 (S368) | Per BACKLOG, not re-verified in S539 |
| G-1 | **Closed by S552 (flag and re-plan; owner acts).** Sign-in made before S314 is open to every Authentik user until re-plan; Doctor and the app's admin card now flag it and offer the re-plan. Gitea per-person "none" closed by S556 (Gitea's `prohibit_login`, set on none, disable and remove, retried and checked by Doctor) | Medium | BACKLOG close calls (S314, S416) | `docs/BACKLOG.md` lines 16 and 77; `docs/DEFERRED.md` line 1398 |
| G-2 | **Closed by S548.** Recovery socket password reset was not audited | Medium | **Found in S539** | `internal/server/recover.go`: `MountRecovery(svc *auth.Service)` takes no audit service and `handleRecover` calls no `Record` |
| G-3 | **Closed by S549.** People credential reveal was audited after the change, not fail-closed | Low | BACKLOG close call (S317) | `docs/DEFERRED.md` lines 1050 to 1052. App-secret reveal is fail-closed (`internal/server/appsecrets.go` lines 247 to 254) |
| G-4 | **Closed by S547.** Trust and backup-recipient changes were not step-up: `POST /api/v1/platform/trust-keys`, `PUT` and `DELETE .../trust-keys/{id}` (platform and craft), `POST /api/v1/backups/recipients`, `DELETE .../recipients/{fingerprint}`, firewall apply, tunnel setup and teardown, platform update apply and rollback were session-only. A stolen owner session (including the public OIDC session, 12 h idle) could add a recipient that reads every future backup, or add a trust key | Closed | **Found in S539** | All 13 routes are now `stepUpBoundary` in `stepUpRoutes` and in `publicStepUpRoutes` (none is refused on the public name), so an oidc session needs the local password locally or a fresh Authentik step-up publicly (ADR-033, ADR-049 §1). Tests: `TestExposureAndTrustRoutesStepUp`, `TestPublicNameStepUpMatrix` |
| G-5 | **Closed by S555 (ADR-068).** Catalog images were pinned by tag, not digest; a registry retag changed what installs | Closed | ADR-056 (amended by ADR-068) | Every pulled catalog image, GPU variants included, is `repo:tag@sha256:<digest>`; `internal/catalog/schema.go` refuses a pulled image without one, `TestEveryCuratedImageIsPinnedByDigest` checks the catalog, and the update plan resolves a new tag's digest at plan time (`internal/update/digest.go`) |
| G-6 | **Closed by S550.** Dockge stack published `5001` on all host interfaces, mounts the Docker socket, and its first-visitor login is not generated by Homestead | Low (latent) | **Found in S539** | `internal/docker/dockge.go` `WriteDockgeStack` (`ports: "5001:5001/tcp"`, docker.sock volume, "No credentials are generated"). Optional stack; the Advanced page assesses and warns when it is not local-only (`docs/ARCHITECTURE.md`) Latent: no product code calls `DockgeDeployDefinition` or `WriteDockgeStack` outside tests (S539 check), so no appliance runs this stack today; bind to loopback/LAN and generate credentials before it is ever wired. |
| G-7 | No container hardening defaults for catalog services (`cap_drop`, `no-new-privileges`, read-only root, user mapping) | Medium | **Closed by S551 and S557** (read-only root and user mapping not done) | `internal/catalog/compose.go` renders `security_opt: no-new-privileges:true` and `cap_drop: [ALL]` plus the manifest's `hardening.capabilities` as `cap_add` on every service; a service opts out only with a written reason, and `SYS_ADMIN`, `NET_ADMIN` and `SYS_PTRACE` need one. The three platform stacks carry the same options. `read_only` and user mapping are still absent. The renderer cannot express `privileged` |
| G-8 | **Closed by S553 (ADR-066).** Secret rows were sealed without AAD, so a ciphertext was not bound to its name | Closed | **Found in S539** | `internal/secret/secret.go` seals and opens with AAD `homestead/secret/v1/<name>`; migration 63 adds `secrets.aad`; the daemon re-seals old rows on start. Tests: `internal/secret/aad_test.go` |
| G-9 | Other containers on a shared network can reach an auth-off app directly; the firewall gate is not persisted across reboot | Medium | `docs/DEFERRED.md` S421, S422 | Owner accepted the boot window (BACKLOG close call) |
| G-10 | **Closed by S554 (ADR-067).** Audit log was not tamper-evident and had no off-box copy | Closed | **Found in S539** | `internal/audit/audit.go` chains every entry (migration 64 chains existing rows); `internal/audit/verify.go` recomputes it and checks the last copy; `internal/backup/auditcopy.go` writes `audit/audit-<first>-<last>.jsonl[.age]` nightly (`internal/server/auditcopy.go`). Tests: `internal/audit/audit_test.go`, `internal/backup/auditcopy_test.go` |
| G-11 | Secret key and database on one disk; materialised secret files plaintext 0600 | Accepted | ADR-021 | Design choice |
| G-12 | Cloudflare terminates TLS for public names | Accepted | ADR-017, ADR-037 | Explicit owner exposure |
| G-13 | LAN name spoofing relies on internal-CA trust distribution | Accepted | ADR-030, ADR-039 | `internal/cert/ca.go` name constraints limit the CA's reach |
| G-14 | Authentik bootstrap window: until the Authentik admin exists, anyone who can reach Authentik on the LAN can complete its initial setup and become the admin | Accepted (owner, 2026-12-17) | Owner decision; ADR-037 | Authentik is configured during setup, before the tunnel opens, so the window is LAN-only. Public exposure needs a planned and approved tunnel, which comes after the admin exists |

## 6. Keeping this current

- Update this page in the same slice that adds or changes a trust boundary: a
  new listener or socket, a new public route class, a new credential type, a
  new signing key, a new exposure path, a new class of app (new `composeService`
  field, a new bridge), or an ADR that amends ADR-020, ADR-025, ADR-033,
  ADR-037, ADR-043, ADR-049, ADR-055 or ADR-062.
- Review it once per release against `docs/BACKLOG.md`: promote any new P1
  security item here and retire a row when its slice lands (delete the row
  and the BACKLOG line together).
- Re-verify each cited path with `rg` before a release; a moved file should
  change the citation, not delete the claim.
- A claim that says "not verified in code" is a task: close it by tracing the
  code and replacing the phrase with a path, or by removing the claim.
- Keep the gap table authoritative; section text should cite row numbers
  rather than restating gaps.
