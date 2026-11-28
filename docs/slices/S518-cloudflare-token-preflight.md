# S518 — Cloudflare token preflight names missing permissions and accepts account tokens

## Goal

Seen live on 2026-11-27: two `tunnel.setup` operations failed at apply with only `router: tunnel API 10000: Authentication error`, after the plan was approved. The owner's token was account-owned.

## Dependencies

S294, S312, ADR-037.

## Design

- `router.TunnelClient.TokenPreflight` (`internal/router/preflight.go`) reports each capability as ok, missing or unknown, with the exact Cloudflare permission, using read calls only: token verify (`/user/tokens/verify`, then `/accounts/{id}/tokens/verify` once the zone gives the account id; type user or account), zone (`/zones?name=`), DNS (`dns_records?per_page=1`, Edit confirmed at apply), tunnel (`cfd_tunnel?per_page=1`), SSL (optional, `ssl/certificate_packs?per_page=1`).
- Homestead never called `/user/tokens/verify` before this slice, so account tokens were not rejected by it. The preflight now tries the user endpoint first and falls back to the account one, so the token type is reported and an account token is never treated as invalid.
- Unknown (network, odd answers) never blocks. Missing optional SSL is only a warning.
- Shown through existing responses, no new route or command: `POST /api/v1/tls/issuance/credentials` (token save) returns `preflight` and a `warning` listing missing permissions, which the CLI and the Domain step already print; `POST /api/v1/tunnel/plan` refuses with 422 naming the permission when a required check is missing, and otherwise carries `preflight` (outside the digest).
- Apply: `TunnelError` gains `Status` and `Hint`. A 10000, 403 or 401 refusal now reads, for example, `tunnel API 10000: Authentication error (tunnel: check the token has Account → Cloudflare Tunnel → Edit and is scoped to this account)`, with DNS, zone, SSL and account variants chosen from the request path.

## Results

Go tests: `internal/router/preflight_test.go` (user token, account token with user verify 401, missing tunnel permission, SSL 403 as warning only, zone denied, apply error wrapping), `internal/server/tunnel_test.go` (plan carries preflight; plan refused naming the tunnel permission). No new route or CLI command, so `docs/PARITY.md` and the dashboard are unchanged. Not checked against live Cloudflare.
