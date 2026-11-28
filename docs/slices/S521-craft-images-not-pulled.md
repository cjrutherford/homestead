# S521: craft images are not pulled from a registry

## Problem

S515 made the image pull its own install step: `docker compose pull --quiet
--ignore-buildable`. `--ignore-buildable` only skips services that have a
compose `build:` section. Craft apps (PhotoCraft, WordCraft, PDFCraft...) run
an image the signed craft operation builds on the appliance
(`homestead/craft-<app>:<version>`, ADR-028), and their stacks have no
`build:` section. So the pull step asked Docker Hub for
`homestead/craft-photocraft`, got "pull access denied", and the install
failed, even though the image was already on the host (seen live on
Shangri-La, 2026-11-28).

Before S515, `docker compose up` pulled only missing images (its default
pull policy is `missing`), so this never came up.

## Change

- The pull step runs `docker compose pull --quiet --policy missing
  --ignore-buildable`. Images that are already on the host are never pulled
  again. This is the same behaviour `up` had, so pinned registry images that
  are already present are not re-downloaded either.
- If a craft image really is missing, the error names it and says to build
  the craft app first, instead of giving registry advice. The error is not
  retried, because "pull access denied" is not transient.

## Tests

- `TestPullRetriesThenSucceeds` and `TestPullArgsSkipBuiltImages` assert
  that `--policy missing` is passed.
- `TestPullMissingCraftImageExplains`: a missing craft image fails once,
  with the build guidance.

## Results

`go build ./...`, `go vet ./...` and `go test ./...` are green. Docker Compose
supports `--policy` since v2.22, and the local v5.0.0 lists it.
