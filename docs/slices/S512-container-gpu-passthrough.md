# S512 — Container GPU passthrough (NVIDIA, AMD, Intel) for Jellyfin

## Goal

Let a catalog service use the host GPU through generated Compose, per
ADR-064, and turn it on for Jellyfin transcoding.

## Dependencies

- S162 GPU stack detection.
- S153 compose generation.
- ADR-064.

## Scope

- Move detection from `internal/jellyfin/accel.go` to `internal/accel`
  (update callers and tests; no behaviour kept only in jellyfin).
  - Pass render nodes only, filtered to the chosen vendor via
    `/sys/class/drm/renderD*/device/vendor`. Record each node's owning
    GID (stat).
  - NVIDIA requires Docker to report an `nvidia` runtime. Read it through
    the existing Docker client/info path; failure reads as absent. When
    NVIDIA nodes exist without the runtime, fall through and return a
    note: "install nvidia-container-toolkit and run
    `nvidia-ctk runtime configure --runtime=docker`".
  - Tests use fake sysfs/dev roots (existing pattern in
    `internal/discover/hardware.go`).
- `HostFacts` gains the detected acceleration; `hostFacts` in
  `internal/server/catalog.go` fills it.
- Manifest `Service` gains `gpu` (`video` only; validation refuses other
  values). `catalog/jellyfin.yaml` declares `gpu: video`.
- `ServiceGeneration` gains GPU wiring. `Generate` renders:
  - NVIDIA: `deploy.resources.reservations.devices` with
    `driver: nvidia`, `count: all`, and
    `capabilities: [gpu, video, compute, utility]`.
  - VAAPI/QSV: `devices: ["/dev/dri/renderDN:/dev/dri/renderDN"]` and
    `group_add: ["<gid>"]`, deduplicated and sorted.
  - Nothing for services without `gpu`, or with no usable stack.
- The install planner attaches GPU wiring to services that declare
  `gpu`. The plan gains a `GPUs` list (service, kind, devices) and a
  note. The CLI plan output and the dashboard install preview show it.
  Keep the API route set unchanged.
- Jellyfin seeds `/config/config/encoding.xml`, only when acceleration
  is not `none`:
  - `HardwareAccelerationType`: `nvenc`, `vaapi`, or `qsv`.
  - `VaapiDevice`: the first chosen render node, for VAAPI/QSV.
  - `EnableHardwareEncoding`: true.
  - A conservative `HardwareDecodingCodecs` list (h264, hevc, vp9).
  - The seed must not be written when the kind is `none`. Add the
    minimal seed condition/token mechanism needed; keep the existing seed
    "never touch an existing file" rule.
- Docs:
  - `docs/INSTALL.md`: host prerequisites. NVIDIA needs the driver,
    nvidia-container-toolkit, and `nvidia-ctk runtime configure`. AMD
    and Intel need the kernel driver and render nodes.
  - The user guide's Jellyfin page, if one exists.
  - Remove the resolved `docs/DEFERRED.md` entry. Add deferred Immich
    ML/transcoding GPU support and the S513 opt-out if they are not done.
  - Add the ADR-064 row to `docs/adr/README.md`.

## Out of scope

- Installing drivers or the toolkit.
- Immich and other apps.
- An owner opt-out toggle (S513).
- CDI.
- ARM SoCs.

## Verification

- Unit tests:
  - Detection: NVIDIA with and without the runtime, AMD, Intel, mixed,
    and none.
  - Render-node vendor filtering and GID capture.
  - Manifest validation of `gpu`.
  - Golden compose output for NVIDIA, VAAPI, and none.
  - The planner attaches wiring only to `gpu` services.
  - The Jellyfin seed is present or absent by kind.
- `go build ./...`, `go test ./...`, and `go vet ./...`.
- Run the dashboard tests if its preview changes.
- Live checks:
  - AMD on the owner workstation (RX 6600): a generated Jellyfin stack
    runs `vainfo` / a VAAPI ffmpeg encode inside the container, then is
    torn down.
  - NVIDIA on shangrila: the Jellyfin stack sees the GPU (`nvidia-smi`)
    and NVENC encodes.

## Results (2026-11-27)

The planner ran with live host facts. Each generated Jellyfin stack
started with `docker compose` alone and was torn down afterwards.

- **AMD, owner workstation (RX 6600 XT, radeonsi):**
  - Detected `vaapi` on renderD128 and renderD129, with `group_add` 991
    (the host's `render` group).
  - `vainfo` inside the container listed the H.264 encode entrypoints.
  - A 1080p `h264_vaapi` encode succeeded.
  - Jellyfin kept `HardwareAccelerationType=vaapi`.
- **NVIDIA, shangrila (RTX 5060, driver 595.99, nvidia runtime):**
  - Detected `nvenc`, which rendered the `deploy` GPU reservation.
  - `nvidia-smi -L` worked inside the container.
  - `h264_nvenc` and `hevc_nvenc` encodes succeeded.
  - Jellyfin kept `nvenc`.
- **Tests:** `go test ./...` passes, and the dashboard tests pass (85
  files, 1201 tests).
