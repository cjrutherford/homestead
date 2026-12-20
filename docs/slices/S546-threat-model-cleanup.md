# S546: threat model cleanup and the Authentik bootstrap window

## Goal
Bring `docs/THREAT_MODEL.md` §5 up to date after S542–S545, and record the owner's decision on the Authentik bootstrap window.

## Changes
- Rows P1-2, P1-3 and P1-4 are marked closed by S544, S542 and S543.
- New row G-14 (accepted, owner 2026-12-17). Until the Authentik admin exists, anyone who can reach Authentik on the LAN can finish its initial setup. Authentik is configured during setup, before the tunnel opens, so this window is LAN-only. Public exposure needs a planned and approved tunnel (ADR-037).

## Owner decisions for the remaining gaps (2026-12-17)
- G-4: all listed routes become step-up routes (S547).
- G-7: no-new-privileges with an opt-out per app.
- G-1: Doctor flag plus a one-click re-plan.
- Do now: G-8, G-10, G-6 (delete Dockge), G-5 (digest pins).

## Tests
Docs only. The doc tests in `make test-py` cover the file.
