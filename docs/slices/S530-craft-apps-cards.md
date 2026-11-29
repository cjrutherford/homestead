# S530: the Craft apps page uses the app-store cards

Finishes the app-store visual language from S525-S529.

## What changed
- `/admin/craft-apps` lists apps in the catalog card grid (`.catalog-grid` / `article.catalog-card`): icon, title heading that stretches a link to `/admin/catalog/<name>`, version, one-line purpose, address, status pill and one primary action (Open, or Add an address linking to Edge when no route serves the app).
- The explanatory paragraph under the title is gone; the masthead line is the single intro. Errors and empty states are unchanged.
- The old `.catalog-list`, `.catalog-item`, `.catalog-text` and `.catalog-actions` rules were dead afterwards and are removed from `dashboard/src/catalog.css`.
- No API, CLI or route change, so PARITY is unchanged.

## Scan
`rg -l 'catalog-item|catalog-list' dashboard/src` found only this page. Craft files and the apps dashboard do not list catalog apps in the old style; nothing else converted.

## Results
Dashboard tests and build pass; screenshots s530-* (before, light, dark, 390px) from the mock API. scripts/review and scripts/everything have no selectors for this page.
