# S523 - a published craft install plans its gate with the publish

## Goal

Seen live on 2026-11-28: a craft app installed with public publishing approved finished with setup "done" (steps address, publish), but answered 404 on the tunnel. `renderPathHandles` skips a published craft route without its gate (ADR-062 section 6, fail closed), and the gate could only be planned once the route was published, so the install never included a sign-in step.

## Dependencies

S481, S522, ADR-048, ADR-062.

## Design

- `appSignIn.preview` no longer returns nothing for a craft app when a public name is reviewed with the install. It plans the gate against the stand-in route the install stores, marked published (the same stand-in the publish plan uses, S522), so forward-auth's "not published" refusal does not fire. The install plan returns it as `sign_in`, which the dashboard and `homesteadctl apps plan/install` already render and approve (`--approve-sign-in`); no route, flag or screen changes.
- The setup runs sign-in after publish (address, publish, sign-in). At run time the step re-plans from the stored, now published route; a changed digest stops with the existing plan-changed review (ADR-048).
- A published craft install with no sign-in approval, or with approval but no kept Authentik token, records the sign-in step as skipped with a reason: the app answers 404 on the internet until sign-in is on, its local address stays open, and the fix (Manage on the catalog page, or `homesteadctl apps sign-in plan/apply <app>`).
- ADR-062 section 6 carries an amendment note.

## Results

Tests (`internal/server/craftgate_install_test.go`): preview offers the gate only with a public name; the reviewed gate digest equals the live plan's after the route is published; steps are address, publish, sign-in; skipped sign-in (no approval, no token) carries the 404 reason; an unpublished craft install has no sign-in step. `docs/PARITY.md` unchanged. Not checked live.
