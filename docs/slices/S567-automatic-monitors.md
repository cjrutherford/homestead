# S567 — Automatic monitors in Uptime Kuma

ADR-071 §1, §2. Depends on S566.

## Goal
Homestead keeps one Uptime Kuma monitor for each app and each public address,
and the owner sees every monitor's state in the dashboard and the CLI.

## Changes
- `internal/monitor/kuma.js` runs in Kuma's container and uses Kuma's socket
  API. It lists or makes the changes and returns every monitor's last state.
  It writes only on versions in its `VERIFIED` list (2.5.7 and 2.5.13).
- `internal/monitor` holds the switch and the last states (migration 66) and
  syncs once a minute. A run that cannot read the installed apps in full stops
  before it asks Kuma, so it never removes a monitor by mistake.
- Monitors: the dashboard, each installed app with a web address, and each
  public address. App monitors ask the container directly, at the path and
  with the Host header the edge sends. Kuma does not watch itself.
- A monitor counts as Homestead's only if its tag holds the monitor's own ID.
  A clone copies the tag but not the ID, so it stays the owner's.
- `monitoring`, `monitoring plan`, `monitoring apply` and the Monitoring page.
  Turning it on or off needs an approved plan. Doctor warns when the last run
  failed or changes wait for a verified version.

## Tests
- The script against real containers of both versions
  (`HOMESTEAD_KUMA_TEST_IMAGE`): plan changes nothing, a second run changes
  nothing, the owner's interval and pause survive an update, the owner's own
  monitors and clones stay, off removes only Homestead's.
- Service, targets, routes, Doctor, CLI and page.
- The address rule was checked against all apps on shangrila on 2026-12-22,
  read-only.

## Out of scope
Alerts and subscriptions (S568), containers and server health (S570).
