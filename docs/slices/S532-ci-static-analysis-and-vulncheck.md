# S532: CI runs nightly, staticcheck and govulncheck gate it, Go 1.26.12

Second slice of the 2026-12-16 scorecard Phase A (keep main green). Depends on S506 (CI tool tests) and S531.

## Problem
- CI ran only on push and pull request. S531's date-dependent failures sat on main for days because nothing ran without a commit.
- Lint was gofmt and `go vet` only. `govulncheck` showed the code reaching 18 Go standard library advisories (net/http, crypto/tls, crypto/x509, html/template, mime/multipart, os; fixed in go1.26.9 to go1.26.12). It also flagged 7 golang.org/x/net advisories in imported packages that the code does not reach (fixed in v0.60.0 and v0.64.0). Local and Everything image builds used go1.26.8 and go1.26.10. CI and release used `go-version: "1.26"`, which floats.
- staticcheck reported 159 findings. These included two test comparisons of an expression with itself (SA4000), deprecated raw ECDSA coordinate use in the OIDC JWK checks (SA1019) and dead code (U1000).

## Fix
- `go.mod`: `toolchain go1.26.12`; golang.org/x/net v0.64.0 (crypto, sys and text moved with it). CI and release `setup-go` use `go-version-file: go.mod`, so the release build uses the pinned toolchain.
- `images/everything/Dockerfile` builder: `golang:1.26.12-alpine@sha256:d343892…` (was 1.26.10); `docs/THIRD_PARTY.md` updated. `images/everything/` was re-synced with `scripts/everything/sync-context.sh`.
- `make staticcheck` (staticcheck 2026.1, pinned and run with `go run`) is now part of `make lint`. `staticcheck.conf` keeps the defaults minus ST1005 (owner-facing error sentences), ST1013 (numeric status codes) and S1016 (explicit wire-to-domain mapping), with the reasons in the file.
- `make vulncheck` (govulncheck v1.1.4) runs in the CI go job and the release workflow.
- CI: a nightly `schedule` at 06:17 UTC, plus `workflow_dispatch`.
- Findings fixed in code:
  - OIDC JWK EC keys (`internal/sso`, `internal/everything`) are built with `ecdsa.ParseUncompressedPublicKey`. It still rejects off-curve points and now also rejects coordinates of p or more.
  - `cert.publicKeyEqual` uses `ecdsa.PublicKey.Equal`.
  - The craft tar check spells TypeRegA as `'\x00'`.
  - The two SA4000 tests now compare two separate results.
  - Unused test values became assertions where one was meant: the `listShared` status and the renewal operations succeeding.
  - Dead code was removed after checking the repository, tests and docs for references.
  - The remaining findings were mechanical (append, EqualFold, String, an escape for U+202E, and return order in a test helper).

## Not changed
No API, CLI or dashboard surface; PARITY unchanged. No new Go module dependency (the tools run through `go run`).

## Results
- `make lint` (staticcheck, gofmt, vet): clean.
- `make vulncheck`: "No vulnerabilities found."
- `go test ./...`: all packages ok.
- `make test-py`: 1192 OK.
- Everything bridge: `go build ./cmd/everything-bridge` from the synced context inside the new golang:1.26.12-alpine digest succeeds. The full image was not rebuilt; see DEFERRED.
- The CI workflow changes are unverified on GitHub Actions until a push.
