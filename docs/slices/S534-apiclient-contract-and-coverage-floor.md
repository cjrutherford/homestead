# S534: the API client is checked against PARITY, and coverage has floors

Second slice of the 2026-12-16 scorecard Phase B. Depends on S533.

## Problem
`internal/apiclient` was at 24.7% statement coverage, yet every `homesteadctl` command goes through it. A client method could call a path or method that the API does not document, and no test would notice. Coverage could also fall anywhere without failing a build.

## Fix
- `internal/apiclient/contract_test.go`:
  - Parses `docs/PARITY.md` and registers every row on a Go `http.ServeMux` (same `{name}` patterns). The `GET /` and `HEAD /` catch-all rows are left out, so they can't absorb undocumented routes.
  - Calls every exported `*Client` method (176, plus variants) against that mux with canned statuses and bodies. `StreamOperation` gets a real SSE body.
  - A request that matches no registered pattern fails the test.
  - Every PARITY row with a CLI command must be hit by at least one client call, and a stale exemption also fails. The single exemption is `GET /api/v1/backups/schedules/{package}`, which only the dashboard uses.
  - A self-check fails if an exported client method has no contract call.
  - A non-2xx JSON error must map to `StatusError` with the server message.
- `scripts/coverage-floor.sh` and `coverage-floors.txt`:
  - The script runs `go test -cover ./...` (or reads its output) and fails on a test failure, on any package below its floor, or on a floored package that reports no coverage.
  - Floors are each package's coverage on 2026-12-17 minus 2 points, because tool-dependent skips vary by environment. apiclient's floor is 70.
  - It is a ratchet: raise a floor when coverage improves, never lower one.
- `make coverage-floor`. The CI go job runs `make test-py` and `make coverage-floor` in place of `make test`, so the Go tests run once. `lint-scripts` checks the new script.

## Findings
The client uses no undocumented route and no wrong method. One documented CLI-less row has no client method (see DEFERRED).

## Not changed
No product code, API, CLI or dashboard surface; PARITY unchanged.

## Results
- apiclient coverage is 78.4% (was 24.7%).
- `make coverage-floor`: 55 packages at or above their floors. A faked 60% apiclient result made it fail as expected.
- `make staticcheck`, `gofmt` and `go vet` are clean.
- `make lint-scripts` passes.
- `make test-py`: 655 tests OK.
