# S552: flag and re-plan an open app sign-in

## Goal
Close threat-model gap G-1 (owner decision 2026-12-17). An app whose Authentik sign-in was set up before S314 has no access groups, so every Authentik user can sign in. Homestead flags it and offers a re-plan; nothing changes until the owner approves. There is no automatic re-plan.

## Detection signal
The stored record: `appsso.Record.Access == nil` for an installed app (the same signal as `open_to_all` in the sign-in status). No live Authentik call, so an unreachable Authentik cannot read as "open".

## Changes
- `internal/server/doctorlive.go`: the `app-access:<app>` check (warning) now says "<App> sign-in is open to everyone with an Authentik account. Re-plan its sign-in to limit it to the people you choose." and carries a fix with the app page link and `homesteadctl apps sign-in plan <app>`. `signInOpen` is the shared signal.
- `internal/server/catalog.go`: the catalog list adds `sign_in_open` for an installed app with an open sign-in.
- Dashboard: the app card on the admin Apps page shows the warning and a "Re-plan sign-in" link to the app page with `?replan=sign-in`. The app's sign-in panel opens the existing plan on arrival; its button reads "Re-plan sign-in". The plan still goes through the preview and Approve step.
- CLI: unchanged; `homesteadctl doctor` lists the check and `apps sign-in plan` and `apply` are the re-plan.
- No new route, so docs/PARITY.md is unchanged.

## Gitea
Gitea's per-person `none` not being enforced while local passwords work is not fixed and Doctor does not flag it; recorded in docs/DEFERRED.md.

## Tests
Go: legacy binding-less record flagged with its fix, closed app not flagged, app without sign-in not open. Dashboard: card warning and link, and the panel starting the plan on arrival.
