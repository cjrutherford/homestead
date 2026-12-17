# S531: certificate placement judges expiry by the caller's clock

First slice of the 2026-12-16 scorecard Phase A (keep main green).

## Problem
`go test ./...` failed on main from mid-December 2026: 42 tests in `internal/cert` (renewal, issuance, account recovery) reported `issue-and-place: cert: issued but delivery failed: certs: the certificate is already expired`. The renewal rig pins its clock to 2026-10-14 and the test ACME server issues short-lived leaves against that clock, but `docker.PlaceCert` and `docker.ReadPlacedChain` checked expiry against `time.Now()`. Once the wall clock passed the leaves' NotAfter, every delivery failed. Production was unaffected (the issuing clock is the wall clock there), but CI on main went red with no code change.

## Fix
- `docker.PlaceCertAt(stackDir, cert, chain, key, now)` makes the expiry check at `now`; `PlaceCert` keeps its signature and calls it with `time.Now()`.
- `docker.ReadPlacedChain` takes `now`.
- `cert.Issuing` passes `i.now()` to both, and `cert.LocalTLS` passes the `now` it already issues with, so issuance, placement and reuse all use one clock.
- `TestPlaceCertAtJudgesExpiryByGivenClock` (`internal/docker/certs_test.go`) checks that placement and reading both refuse a leaf expired at the given clock and accept it at the present.

## Sweep
`rg` over Go tests for fixed `time.Date(2025..2027)` clocks and fixed `NotAfter`/expiry dates found no other fixture judged against the wall clock. S532's nightly CI run will catch any that are missed.

## Not changed
No API, CLI or dashboard surface; PARITY unchanged.

## Results
`make lint` and `go test ./...` pass (previously 42 failures in `internal/cert`).
