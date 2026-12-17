# S535 — Fuzz the untrusted parsers

Phase B of the 2026-12 scorecard plan (safety net).

## Goal

The parsers that read network input, uploaded files or imported material
get native Go fuzz targets, so malformed input is shown never to panic, hang
or yield an invalid accepted value.

## Targets

| Package | Function | Property |
|---|---|---|
| `sso` | `parseJWKS` | no panic; accepted EC keys are on the curve |
| `everything` | `parseJWK` | same |
| `craft` | `scanArchive` (tar.gz and zip) | no panic or hang, bounded input |
| `docker` | `Hostname.Validate` | accepted names are lowercase, no `*`, no `..`, no edge dot, at most 253 bytes |
| `docker` | `ValidateCertPair` | an accepted pair always has a leaf |
| `desired` | `ParseExport` | accepted exports have a version |
| `router` | `ParseConnectorConfig` | accepted hostnames are lowercase and trimmed |
| `cert` | `parseRetryAfter` | the delay is within [0, MaxRetryAfter] |

The seeds run with `go test ./...`. `make fuzz FUZZTIME=30s` fuzzes each
target in turn. CI runs `make fuzz FUZZTIME=60s` as a separate nightly-only
job.

## Finding fixed

`parseRetryAfter` multiplied the delay in seconds into a `time.Duration`. A
value of 10000000000 or more overflowed to a negative delay, and renewal
ignored it, when it should have capped it at `MaxRetryAfter`. The parser
now caps both the seconds and the HTTP-date forms at `MaxRetryAfter`.
`TestParseRetryAfter` has the overflow cases.

## Out of scope

See `docs/DEFERRED.md` (S535): the DNS provider and ACME problem JSON
decoders are inline in HTTP methods, and the catalog loaders take
directories.
