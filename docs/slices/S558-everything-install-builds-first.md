# S558: the install wizard builds Everything apps before installing

## Problem
Found on shangrila (0.0.10-1, 2026-12-19): Sudoku and Solitaire, both in the
Games category, failed to install with a "not built" error. Neither had ever
been built: the daemon had no build verdict for either app, and no
`homestead/everything-*` image existed.

## Cause
The wizard decided whether an app needs a build with `isCraft()`, which only
matched `homestead/craft-` images. Everything apps (ADR-057) use
`homestead/everything-<app>:<version>`, so the wizard skipped Verify and build,
went straight to install, and the server's image gate refused the install.
The server was not at fault. `/api/v1/craft/plan` and `/build` route
Everything apps to the bridge pipeline (`IsBridgeApp`). On shangrila,
`homesteadctl craft plan sudoku` verified, and a hand `docker build` of the
shipped context succeeded. Every Everything app had the same gap, not only
the two games.

## Change
- `wizard-model.ts`: `isEverything()` and `isBuiltLocally()` (craft or
  Everything). `isCraft()` is unchanged, so the craft-only default port and
  the craft file proxy route still apply only to craft apps.
- `install-wizard.ts`/`.html`: the build gate uses `isBuiltLocally()`. For
  Everything apps the copy says the app is built from the source shipped with
  Homestead and checked against its pinned checksum, not "a signed download".
  A failed build tells the owner to open the build operation, not to check
  craft signing keys.

## Tests
- `wizard-model.spec.ts`: an Everything image is built locally but not craft;
  a pulled image is neither.
- `install-wizard.spec.ts` "Everything app verify and build (S558)":
  - review offers Verify and build, not Install;
  - the build posts `{app: 'sudoku'}` to `/api/v1/craft/build`, then offers
    install;
  - a failed build shows no craft signing-key advice.

## Not changed
- The CLI already worked (`homesteadctl craft build <app>` then install).
- API routes, CLI commands and pages are unchanged, so PARITY is unchanged.
- The operation label still reads "Build craft app" for both kinds; see
  DEFERRED.

## Live check (shangrila)
Install Sudoku from the catalog. Review should offer "Verify and build
Sudoku". After the build it offers Install, and the app starts.
