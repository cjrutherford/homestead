# S525 - the catalog browses like an app store

## Goal

The admin catalog was a wall of text: an intro paragraph, a verbose bundle list and one wide row per app. The owner approved a store-style mockup. This slice is the browse view only; the detail page (S526) and the install sheet follow as their own slices.

## Dependencies

S285, S344, S324.

## Design

- Header: `Catalog`, a short fact (`n of N apps installed.`), a search field (`Search N apps`, matches title and blurb, case-insensitive, with a visually hidden label) and an All / Installed segmented filter (buttons with `aria-pressed`).
- Category chips (single select, `catalog/categories.ts`): the display map folds manifest categories into shelves (`craft` is Craft office, `identity` and `monitoring` System, `recipes` Home, `music` and `audio` Media, `notes`, `bookmarks`, `feeds` and `books` Notes and reading). Only groups holding an app get a chip; an unknown category gets its own capitalised chip.
- Collections shelf (only with no filter, category or search): one compact card per catalog bundle with stacked member icons, the title and one fact line (`4 apps · fits this appliance · 2.0 GiB`, using the existing `size()` formatter). The bundle detail is the card tooltip. Clicking a collection filters the grid to its members; a note with Clear collection undoes it.
- App cards (`article`, title as `h3`, blurb clamped to two lines, status badge, one action): Get (install wizard link), Manage (opens the panel), or Continue for an install still being set up. Setup status, errors, the empty state and the loading skeleton are unchanged. A polite live region announces the result count.
- The Manage panel is unchanged in content, renders full width below the grid and scrolls into view. Uninstall moved into the panel's header.
- Manifest categories fixed: `solitaire` and `sudoku` are `games`, the 13 craft apps are `craft`, `audiobookshelf` is `media`. No schema allow-list exists, so nothing else changed.

## Not done

The Updates segment and the Update ready badge: `GET /api/v1/updates` plans every package against registries and fails the whole list on one error, so the catalog page cannot read it cheaply. See `docs/DEFERRED.md`.

## Results

Dashboard unit tests: search, category chips, Installed filter, collection filter, Get link, Manage panel open and close, uninstall in the panel, chip map. `go test ./internal/catalog/... ./internal/server/...` and `pytest tests` pass. No routes, commands or screens were added, so `docs/PARITY.md` is unchanged. Not checked live in a browser.
