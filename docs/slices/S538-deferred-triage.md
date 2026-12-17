# S538 — Triage the deferred ledger

Phase C of the 2026-12 scorecard plan.

## Goal

`docs/DEFERRED.md` had grown to 741 entries (190 KB) with no priority and
many entries long since done. Make it say what is actually open, and rank it.

## What changed

- Every entry was classified as closed, v1 non-goal or open. An entry counted
  as closed only with evidence: its own "closed in SNNN" text, a later ledger
  entry or slice doc, or the code. Unsure entries stayed open.
- 89 closed entries were removed (741 bullets down to 660). Eight stale
  craft-signature entries that Python tests quote stay. Sections left empty
  were dropped.
- New `docs/BACKLOG.md` ranks the 628 open items: 4 P1, 151 P2 listed by
  area, 474 P3 counted by area, plus the 23 v1 non-goals. The P1 items are
  written out with the fix each needs.
- `tests/test_s470_shared_origin_hardening.py` no longer requires an S470
  ledger entry; S470's items were done in S471.

## P1 found

1. The SSO link URL is a 10-minute bearer credential (S286).
2. Disabling a person leaves live sessions (S317); Homestead sessions may
   already be revoked, so verify the Authentik side.
3. A failed app move can leave the app stopped without saying so (S401).
4. Everything backups copy live SQLite files without a snapshot (S368).

These go to S539 (threat model) and the slices after it.

## Limits

The P2/P3 split is a judgment from each entry's text; owners may re-rank.
Some long multi-item entries (S294–S312 public exposure, S290) mix closed and
open items and were kept whole as open.
