# S548: recovery socket reset is audited

## Goal
Close threat-model gap G-2: a password reset through the root-only recovery socket left no audit entry.

## Changes
- `MountRecovery` takes the audit service.
- `handleRecover` records `admin.recover` with actor `root (recovery socket)`. Outcome `ok` on success, `error` with the reason on failure (unknown administrator, weak password). The password is never recorded.
- A malformed body names no administrator, so it is not audited.
- Recovery is break-glass, so a failed audit write is logged and the reset still goes through.

## Tests
`internal/server/recover_audit_test.go`: success, unknown administrator, and a malformed body.
