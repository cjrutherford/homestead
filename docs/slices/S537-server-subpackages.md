# S537 - Begin splitting internal/server into subpackages

Phase C of the 2026-12 scorecard plan (structure). Pure refactor: same routes,
JSON bytes, status codes, audit records and logs.

## Goal

`internal/server` was one package of 73 source files. This slice sets the
pattern for moving handler groups into subpackages and moves two of them.

## The pattern

1. `internal/server/httpx` holds the shared seams: `Mux` (just `HandleFunc`,
   which the server's `recordingMux` already satisfies, so every route is still
   recorded), `JSON`, `DecodeBody`/`MaxJSONBody`, and the `ErrorCodeHeader` /
   `ErrorCodeOlderRelease` strings. The server's `writeJSON`, `decodeBody`
   and error-code constants now delegate to or alias httpx.
2. A group lives in `internal/server/<group>` and exposes
   `Mount(mux httpx.Mux, d Deps)`. `Deps` names only what the group needs
   (logger, store, secrets, paths, and an `Owner` callback). A subpackage never
   imports `internal/server`.
3. Session access stays in the server: the group receives
   `Owner func(w, r) (name string, ok bool)`, which the adapter implements with
   `requireOperator`, so the unexported context key never leaves the server.
4. `(s *Server) MountX(...)` stays as a thin adapter with the same signature
   (`mount_recipients.go`, `mount_platform.go`), so callers are untouched.
5. Tests move with the group and drive its handlers or a plain mux. Tests that
   need the server rig (the enforced-boundary CSRF test, the doctor wiring) stay
   in package `server`; `mount_s537_test.go` proves the adapters register the
   routes and answer through `s.Handler()`.

## What moved

| From | To | Mount deps |
|---|---|---|
| `backuprecipients.go` (+ test) | `internal/server/recipients` | Log, Store, Secrets, YAML, Owner |
| `backupenc.go` doctor checks | `recipients.EncryptionDoctorCheck`, `RewrapDoctorCheck` | (the server keeps one-line wrappers) |
| `platform.go` (+ 2 tests) | `internal/server/platform` | Log, Store, TrustYAML, Addr, SocketPath, Owner |

`keyStatus` is exported as `platform.KeyStatus`; craft's `keyBody` is a
four-line copy kept in the server.

## Skipped, and why

- `readlinks.go`: needs `dockerExec`, `stackDirFor` (a test-swapped var used in
  28 files), `loadEdgeRoutes`, `reconcileEdgeSet`, `decodeResolverRequest`,
  `writePlanError`, `refusePlan`, `errPlanChanged`, `auditOperation` (uses
  Server goroutine state) and `operatorActor`. That is a dozen-function seam;
  it should follow the edge and plan-error helpers, not precede them.
- `migrations.go`: needs `assignedMountpoints`, `stackDirFor`,
  `discoverStorage`, `verifyMounts`, `loadPackage`, `backupKeyStore`; its
  `migrationContainers` var is shared with `doctorlive.go` and `catalog.go`, its
  handlers are built a second time by `migrationDoctorChecks`, and
  `backupenc_test.go` uses its test rig.
- `platform.go` was taken instead: it needed only the helpers above.

## Measured

Non-test code in `internal/server` (package directory only): 23129 lines
before, 21868 after (-1261; the subpackages hold the moved code plus
about 100 lines of new seams). Coverage: `internal/server` 77.3% (floor 75,
unchanged), `httpx` 100%, `platform` 72.2%, `recipients` 75.8%. Top-level tests
moved: 38 before; 19 + 17 in the subpackages and 2 left in `server`.

## Follow-ups

See `docs/DEFERRED.md` (S537) for the remaining groups in suggested order.
