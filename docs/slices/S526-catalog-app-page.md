# S526 - each catalog app has its own page

## Goal

The Manage panel sat below the catalog grid. Each app now has a page at `/admin/catalog/:name` (the `/install` route still works) with a hero, a facts row, a description and tabs.

## Dependencies

S525, S324, S344.

## Design

- Hero: icon, title, blurb, category and status badges. Actions by state: Get (not installed), Continue (setup unfinished), Open plus Uninstall (installed; Open only with a known local name).
- Facts, only from real data: Version; Needs (memory and storage from the manifest); Sign-in (Authentik or the app's own, omitted when unknown); Access or Reach it at (local name, overlay, public or your network).
- About: first paragraph or about 220 characters, with a More disclosure for the rest.
- ARIA tabs (roving tabindex, arrows, Home, End), shown for installed apps:
  - Overview: Works with, Local names, What is installed.
  - Access: read links, Public address, Sign-in with Authentik.
  - Settings: move storage, Backed up paths.
  - Secrets: reveal, register, adopt, rotate.
  - Advanced: raw config variables and Apply configuration.
- Catalog cards link to the page; the inline panel is removed. The Re-plan sign-in link (`issuer-moves`) now goes to `/admin/catalog/<app>` instead of a `#manage-<app>` fragment.

## Not done

See `docs/DEFERRED.md` (S526): Update ready, public fact, install sheet, toggles.

## Results

Dashboard unit tests (87 files, 1231 tests) and the build pass; lamplight spec covers the new page. Screenshots taken with a mock API; not checked live.
