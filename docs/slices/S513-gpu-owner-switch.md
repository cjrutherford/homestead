# S513 — Explicit GPU switch at install (CLI and dashboard)

## Goal

The owner chooses explicitly whether an app gets the host GPU, with the
same switch in `homesteadctl` and the dashboard install wizard (ADR-064
point 6).

## Dependencies

- S512.
- ADR-064.

## Scope

- **API:** the install/plan body (`installBody` in
  `internal/server/catalog.go`) gains `gpu`, with values `"auto"`
  (default when absent), `"on"`, and `"off"`.
  - It flows into `catalog.InstallRequest` as a field the planner
    honours.
  - `off` grants nothing, even when a GPU is usable.
  - `on` requires a usable GPU and a service that declares `gpu`;
    otherwise planning fails with a clear 422 error that names the reason
    (no usable stack, plus the NVIDIA toolkit note when that is the cause,
    or "this app cannot use a GPU").
  - `auto` keeps S512 behaviour.
  - Every API entry point that builds an install request carries it, so
    the plan digest covers it: plan, install, and the install-access path
    in `internal/server/installaccess.go`.
- **Plan:** the plan reports the GPU decision whenever the package has a
  `gpu` service. Add a `GPU` summary: `{Available kind, Choice
  auto|on|off, Granted bool, Note}`. A turned-off GPU is then visible
  ("GPU available (nvenc), turned off by owner").
  - Packages with no `gpu` service report nothing.
- **CLI:** `homesteadctl apps plan` and `apps install` (and any other
  command that calls `PlanInstall`, see `cmd/homesteadctl/apps.go`) take
  `--gpu auto|on|off`, which is validated.
  - Plan output prints a `gpu:` line with the choice and the outcome
    (granted or not, and why).
  - Update help text and CLI tests.
- **Dashboard:** the install wizard shows a "Use the host GPU for
  hardware video" control when the plan reports a GPU summary.
  - The control shows the detected kind and is on by default when
    available.
  - It is disabled with the reason shown when unavailable.
  - Toggling it re-plans with `gpu: "on"|"off"`, so the preview and
    digest match what is installed.
  - Follow existing wizard patterns and add or extend specs.
- **Changing it after install** is not in scope. Updates and moves edit
  the existing `compose.yaml` rather than re-planning, so the
  install-time choice persists.
  - Correct ADR-064 point 4, which wrongly says regeneration re-detects:
    state that the decision is made at install and kept by later
    updates and moves.
  - Add a `docs/DEFERRED.md` entry for changing the GPU choice on an
    installed app.
  - Remove the S513 deferred entry.
- **Docs:** `docs/PARITY.md` if the parity test requires the new
  flag/control to be listed, the CLI reference/guide where `apps
  install` flags are documented, and `docs/INSTALL.md` GPU note.

## Verification

- Go tests:
  - Planner `auto`/`on`/`off` × usable/unusable/no-gpu-service.
  - Server body parsing and digest change.
  - CLI flag validation and output.
- Dashboard specs: the control state and re-plan with the chosen value.
- `go build ./...`, `go vet ./...`, and `go test ./...`.
- In `dashboard/`, run
  `PATH=$HOME/.nvm/versions/node/v24.21.0/bin:$PATH npx -y pnpm@10 exec ng test --watch=false`
  and `npx -y pnpm@10 run build`.
