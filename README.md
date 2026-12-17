# HAI Homestead

Homestead turns one ordinary Debian or Ubuntu Server machine into a private
cloud that its owner controls. It runs apps, gives them names and TLS on the
local network, adds single sign-on, publishes chosen apps to the internet
through a tunnel, and takes encrypted backups. You manage it from a browser
dashboard or from a command line tool, and both use the same API.

Version: see [`VERSION`](VERSION). Release notes: [`CHANGELOG.md`](CHANGELOG.md).

## Principles

- **The owner owns it.** Nothing depends on a hosted HAI service or a license
  check at runtime. If Homestead is removed, the apps keep running under plain
  Linux, Docker and Docker Compose.
- **Local first, explicit exposure.** Apps are reachable on the local network by
  default. Publishing an app to the internet is planned, shown as a preview,
  approved and audited.
- **One machine.** No clustering and no fleet management.
- **Same features in the CLI and the dashboard.** [`docs/PARITY.md`](docs/PARITY.md)
  lists every API route with its CLI command and dashboard page, and a test
  enforces it.

The full rules are in [`docs/PROJECT.md`](docs/PROJECT.md).

## What you get

- **App catalog.** 46 curated apps, for example Nextcloud, Immich, Jellyfin,
  Vaultwarden, Paperless-ngx, Gitea, BookStack, Mealie and Audiobookshelf,
  plus Homestead's own Craft and Everything apps. Each app is a Compose stack
  with its storage, sign-in and updates already set up. Definitions are in
  [`catalog/`](catalog).
- **Names and TLS.** `<name>.local` through mDNS, with an optional `.lan`, and
  an appliance certificate authority. Public names get Let's Encrypt
  certificates.
- **Sign-in.** Authentik handles single sign-on for the dashboard and the apps.
  On the People page you invite people and choose their access to each app;
  every app starts closed.
- **Public access.** A Cloudflare tunnel publishes chosen apps and the
  dashboard, and the dashboard is reached only after an Authentik sign-in.
- **Backups and updates.** Nightly encrypted backups (age), restore, and
  update plans you approve, with rollback protection.
- **Doctor.** Checks the appliance's health and probes it live, then tells you
  what to fix.

## How it fits together

```
 browser ──► Caddy (edge, TLS) ──► apps (Docker Compose stacks)
                │                    ▲
                ▼                    │ compose up/down, plans
          homestead-server ──────────┘
          (Go daemon, systemd, root)
            │ SQLite state, YAML desired config
            ├─ REST API ◄── homesteadctl (CLI)
            └─ embedded Angular dashboard
 cloudflared tunnel ──► Caddy        (public names only)
```

- `cmd/homestead-server`: the daemon, which owns plans, operations and state.
- `cmd/homesteadctl`: the CLI.
- `dashboard/`: the Angular dashboard, embedded into the daemon at build time.
- `internal/`: daemon packages; `catalog/`: app definitions; `images/`: images
  built for the Craft and Everything apps.

Read [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) for the design and
[`docs/adr/`](docs/adr) for the decisions behind it.

## Install

Follow [`docs/INSTALL.md`](docs/INSTALL.md), which goes from bare metal to
public apps. In short:

```sh
sudo apt install ./homestead_<version>-<revision>_amd64.deb   # or: sudo ./scripts/bootstrap.sh from a checkout
curl -s localhost:8080/healthz                                 # {"status":"ok",...}
```

Then open the dashboard from a browser on the same network, claim the
appliance, and run the setup wizard. To reset a unit before giving it to a
customer, see [Part F](docs/INSTALL.md#part-f--preparing-an-appliance-for-a-customer).
The owner's guide is in [`docs/guide/`](docs/guide).

## Develop

You need Go (the version in `go.mod`), Node 24 with pnpm, Python 3 and Docker.

```sh
make build            # compile every Go package
make check            # lint + build + tests
make lint             # staticcheck, gosec, gofmt, go vet
make test             # Go tests and the Python policy suite
make coverage-floor   # per-package coverage floors
make dashboard-test   # dashboard unit tests
make dashboard-e2e    # Playwright smoke test against a throwaway daemon
make fuzz             # fuzz the parsers that read untrusted input
make deb              # Debian package
```

Before you change anything, read [`docs/DEVELOPMENT.md`](docs/DEVELOPMENT.md)
and [`AGENTS.md`](AGENTS.md). Work lands in slices: one slice is one commit,
with its doc under [`docs/slices/`](docs/slices). Releases are covered in
[`docs/RELEASING.md`](docs/RELEASING.md).

## Security

[`docs/THREAT_MODEL.md`](docs/THREAT_MODEL.md) covers the assets, the actors,
the trust boundaries and the known gaps that remain. CI runs staticcheck,
gosec and govulncheck, plus fuzz tests every night.

## Status and open work

The work still open is ranked in [`docs/BACKLOG.md`](docs/BACKLOG.md).
[`docs/DEFERRED.md`](docs/DEFERRED.md) is the detailed list it is built from.
Third-party licenses are in [`docs/THIRD_PARTY.md`](docs/THIRD_PARTY.md).
