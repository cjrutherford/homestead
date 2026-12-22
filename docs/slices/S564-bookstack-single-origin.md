# S564: BookStack's local names redirect to its public name

## Goal
A published BookStack opened at `https://bookstack.local` could not sign anyone in: its login form posts to `APP_URL` (the public name), where the session started on the local name does not exist, and BookStack answers 419. Found on shangrila 2026-12-22.

## Changes
- `catalog/bookstack.yaml`: `single_origin_sign_in: true` and `publish_reason: single_origin` (ADR-060). While published, `bookstack.local` and `bookstack.lan` redirect (307) to the public name; unpublished, nothing changes. An installed BookStack picks this up at daemon start (`MigrateSingleOrigin`).
- No API, CLI or dashboard changes; PARITY.md is unchanged.

## Tests
- `internal/catalog/publish_test.go`: the publish facts.
- `internal/server/singleorigin_test.go`: the catalog stamps BookStack's route.

## Live checklist
- `https://bookstack.local/` answers 307 to the public name, and sign-in from there reaches Authentik with the public callback.
