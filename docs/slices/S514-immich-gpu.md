# S514 — Immich on the GPU (transcoding and machine learning)

## Goal

When the owner's GPU switch (S513) grants a GPU, Immich uses it in two
places:
- The server's video transcoding (NVENC, VAAPI, or QSV).
- Machine learning (CUDA, ROCm, or OpenVINO image variants).

## Dependencies

- S512 and S513.
- ADR-064, which this slice extends with a `compute` use. Amend the ADR
  in this slice: add the `gpu: compute` value, image variants, and
  `/dev/kfd`.

## Scope

- **Manifest:** `gpu` gains the value `compute`.
  - A `compute` service may declare `gpuimages`, a map from vendor
    (`nvidia`, `amd`, `intel`) to a full pinned image.
  - When a GPU is granted, the service runs the image for the host's
    vendor. Map nvenc to nvidia, vaapi to amd, and qsv to intel.
  - A vendor without an entry grants nothing to that service (CPU image
    kept) and adds a plan note.
  - Validation:
    - `gpuimages` is only allowed with `gpu: compute`.
    - Vendor keys must be known.
    - Images must use the same repository as `image`, with a tag that
      starts with `image`'s tag plus `-`, so a variant stays pinned to
      the same release.
- **Detection (`internal/accel`):** for AMD, also record `/dev/kfd` and
  its owning GID when it exists.
  - `compute` services on AMD get `/dev/kfd` plus render nodes, and
    `group_add` covers both nodes' GIDs.
  - `video` services get render nodes only, as in S512.
  - Intel `compute` uses render nodes only.
  - NVIDIA `compute` uses the same deploy reservation as `video`.
- **Immich package (`catalog/immich.yaml`):**
  - `server` gets `gpu: video`.
  - `machine-learning` gets `gpu: compute`, with `gpuimages` pinned to
    the same version: `ghcr.io/immich-app/immich-machine-learning:v3.3.0-cuda`,
    `-rocm`, and `-openvino`.
- **Immich transcoding setting:** after install, while Immich is
  configured, merge `{"ffmpeg": {"accel": "<nvenc|vaapi|qsv>",
  "accelDecode": true}}` into Immich's `system_metadata` `system-config`
  row. Use the same `psql` mechanism and merge semantics as the sign-in
  adapter in `internal/appsso/adapters.go` (immich), keeping the oauth
  keys intact.
  - It runs only when the server service was granted a GPU.
  - Learn the granted kind through existing data flow, for example the
    first-run routine for immich or the post-install step. Choose the
    path that already has the manifest and stack. Do not re-detect at
    that point: use what the approved plan granted, as recorded at
    install time.
  - If no recorded grant exists (older installs), do nothing.
  - Restart or reload as the sign-in adapter does so Immich reads the
    change.
- **Updates:** confirm how app updates rewrite image tags. A service
  running a GPU variant must update to the new release's variant, not the
  CPU image and not a stale variant. Add a test.
- **Plan:** `PlannedGPU` entries show the use (video or compute), plus
  the variant image for compute. CLI and dashboard lines include it
  without new controls. The S513 switch covers every GPU service in the
  package.
- **Docs:**
  - `docs/INSTALL.md` GPU note: Immich ML variants, and that ROCm needs
    `/dev/kfd` and an officially supported GPU or an override.
  - `docs/DEFERRED.md`: remove the Immich GPU entry and add anything
    discovered.

## Verification

- Unit tests:
  - Manifest validation of `compute` and `gpuimages`.
  - Image variant selection per vendor, and a missing vendor.
  - AMD compute devices include `/dev/kfd` and GIDs.
  - Golden compose output for Immich on NVIDIA and AMD.
  - The `system-config` merge SQL keeps oauth.
  - The system-config step is skipped when nothing was granted.
  - Updates keep the variant.
- `go build ./...`, `go vet ./...`, and `go test ./...`, plus the
  dashboard tests and build if they change.
- Live checks, each with the generated stack and torn down afterwards:
  - **AMD (owner workstation):** run the Immich stack. In ML,
    `onnxruntime.get_available_providers()` includes ROCm. In server,
    an `h264_vaapi` encode works.
  - **NVIDIA (shangrila):** the same checks with CUDA and `h264_nvenc`.

## Results (2026-11-27)

- **AMD plan, owner workstation:** the planner chose `vaapi`. The
  generated stack gave machine learning the `-rocm` image with
  renderD128, renderD129 and `/dev/kfd`, and gave the server the render
  nodes only, with `group_add` 991 for both.
- **AMD live run:** skipped by the owner, because the ROCm image pull
  was rate-limited by ghcr.io.
- **NVIDIA:** verified by the Shangri-La demo install.
