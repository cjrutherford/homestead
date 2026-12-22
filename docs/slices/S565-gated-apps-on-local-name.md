# S565: an unpublished gated app answers on its `.local` name

## Goal
Uptime Kuma could not be opened on a network without `.lan` DNS: behind the Authentik gate it answered only on `uptime-kuma.lan`, and `uptime-kuma.local`, the name Homestead shows (S524), redirected there. Found on shangrila 2026-12-22. ADR-055 section 2 is amended.

## Changes
- `internal/appsso`: `canonicalRoute` uses `Route.DisplayHost` for a host-served app that is not published, so the gate, the Authentik proxy provider's external host and the sign-in address are on `.local`; `.lan` redirects to it.
- `internal/docker`: `HealGates` moves a gate whose name is gone (unpublished) to `.local` too.
- Path-served gated apps are unchanged: their name is computed at every render, so moving it would leave the shared provider behind without an approved plan.
- Uptime Kuma stays `publish: never` (ADR-061): its own login is off behind the gate.
- No API, CLI or dashboard changes; PARITY.md is unchanged.

## Existing installs
A gate already on `.lan` is kept. Plan and apply the app's sign-in once (`homesteadctl apps sign-in plan uptime-kuma`, then `apply`): the plan shows the address moving.

## Tests
- `internal/appsso/forwardauth_test.go`: the name for Navidrome on its own name and Uptime Kuma, the apply order, and the move from an applied `.lan` gate.
- `internal/server/forwardauth_test.go`: the plan route and healing.

## Live checklist
- After the re-plan, `https://uptime-kuma.local/` goes to Authentik and back to `uptime-kuma.local`; signed out, `/metrics` and `/dashboard` do not answer.
