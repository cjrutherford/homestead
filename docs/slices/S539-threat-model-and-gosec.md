# S539 — Threat model and gosec

Phase D of the 2026-12 scorecard plan.

## Goal

Write down what Homestead defends and against whom, and add a security
linter to the lint gate so the obvious classes of bug fail CI.

## What changed

- `docs/THREAT_MODEL.md`: scope, assets, actors, 13 trust boundaries with
  STRIDE notes that cite code, and a residual-risk table. Six gaps were new
  (G-2, G-4, G-6, G-7, G-8, G-10); they are in `docs/DEFERRED.md` and in the
  new "security" group of `docs/BACKLOG.md`. G-6 (Dockge) is latent: no
  product code deploys the stack.
- `make gosec` (gosec v2.30.0, pinned through `go run`) is part of
  `make lint`, so CI runs it. 372 findings went to 0:
  - rule-wide exclusions, each with its reason in the Makefile: G101, G104,
    G115, G204, G304, G703;
  - `.gosec.json` allows 0755 directories and 0644 files (secrets stay 0600);
  - every other accepted finding has a `// #nosec Gxxx -- reason` on its line.
- Real fixes:
  - `internal/backup/encrypt.go` opens files with `O_NOFOLLOW`. Before, a
    process with write access to a backed-up tree (a compromised app
    container) could swap a listed file for a symlink and have the root
    daemon archive a host file such as `/etc/shadow`.
  - `internal/mdns/mdns.go` clamps DNS labels to 63 bytes; a longer name
    overflowed the length byte and produced corrupt packets (test added).

## Not done

- The G-gaps above; G-4 (step-up on trust, recipients, tunnel, firewall,
  platform apply) and G-2 (audit recovery resets) are the first candidates.
- The G304/G703/G115 exclusions are rule-wide, so a new handler that joins
  request input into a path, or a new narrowing bug, is not caught by gosec.
- Restore extraction has no per-file size cap (G110 accepted).

## Verification

`make lint` (staticcheck, gosec, gofmt, vet), `go test ./...`,
`make coverage-floor`, `make test-py`.
