# S527 - installing an app is one short step

## Goal

The install wizard was six text-heavy steps. `/admin/catalog/:name/install` now opens on a short "Get <App>" step like an app store, with the full review one click away. Nothing that was reachable is lost, and what is planned and applied is unchanged.

## Dependencies

S525, S526, S285, S324, ADR-043.

## Design

- Same component and route (`InstallWizard`). `quick()` is true when the page opens on the first step of a not-installed app that has no install or build under way, not embedded, and no `?steps=full`. An installed app, a resumed install or a Continue from setup lands where it did before.
- Short step: hero (icon, title, blurb); Where to keep its files (only for storage classes with no default mount); Who can use it (managed people roles, from the plan's access block); Signing in (the Authentik toggle, when offered); On the internet (only with a tunnel and a publishable app, with the public name and certificate lamp); a one-line summary ("Installs 1 service, 2 GB memory, reachable at mealie.local"); Cancel (back to `/admin/catalog/:name`), Advanced options, Install.
- "Review everything that will change" is a disclosure holding the existing review (install permit, sign-in plan, files link, public address permit, mounts, GPU, notes, raw plan), rendered from the same template as the Review step. It opens by itself when publishing is on or the plan is refused. The people block and the sign-in toggle show once, in the short step.
- Install runs `startInstall` or `startBuild` as the Review step does: plan (digest) then `POST install` with that digest and the reviewed public and sign-in digests in `setup`. The button disables on the same conditions as the Review step plus the preflight, storage and address checks.
- Advanced options opens the old steps (About first) with every field. Focus goes to the h1 on load; the disclosure is a native details element.
- Tests drive the old flow through `?steps=full`.

## Not done

See `docs/DEFERRED.md` (S527): owner 2026-11-29: no side sheet; advanced fields only in the full steps.

## Results

Dashboard unit tests and build pass; screenshots taken with a mock API; not checked live.
