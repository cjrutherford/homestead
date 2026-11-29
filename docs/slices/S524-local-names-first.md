# S524 - Homestead shows and links `.local` names; `.lan` is optional

## Goal

Owner decision 2026-11-29 (amends ADR-039): `.lan` names only work when the router forwards `.lan` to the appliance, and the owner often has no router access. `.local` names work over mDNS with no setup, so Homestead leads with them everywhere and treats `.lan` as an optional alias.

## Dependencies

S295, S315, ADR-039, ADR-044.

## Design

- Display and link only. Route Host stays `<app>.lan`; the `.local` alias is still derived by `docker.LocalAlias`. Caddy, certificate SANs, the resolver, the Authentik back channel and sign-in redirect URIs are unchanged.
- `docker.LocalFirst` orders names with `.local` first; `Route.DisplayHost` is the name shown. Used by the apps page (`local_url`), the craft apps list, the install plan and setup addresses, the reach check order, and the Names API (`names` lists `.local` first).
- Dashboard: install wizard (Edge dialog, address list with `.lan` marked optional, Done step open link, appliance names order), login hint, Names page intro and table, placeholders. The resolver-off warning fires only when no `.local` name is shown.
- CLI: `apps install` address note says `.local` works with no setup and `.lan` is optional.
- Docs: ADR-039 and ADR-044 amended; guide and INSTALL pages lead with `.local`.

## Results

Tests: `TestAppAddressesLocalURLIsDotLocal` (host route and path route), updated reach, craft apps, names and move tests, dashboard specs. `docs/PARITY.md` description updated; no route, command or screen changes. Not checked live.
